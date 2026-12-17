// Command ingestion-service runs the ingestion module's gRPC service and its
// processing-event consumer.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/sync/errgroup"

	documentv1 "github.com/ChristophBe/knowcelium/modules/document/api/go/documentv1"
	iamv1 "github.com/ChristophBe/knowcelium/modules/iam/api/go/iamv1"
	ingestionv1 "github.com/ChristophBe/knowcelium/modules/ingestion/api/go/ingestionv1"
	"github.com/ChristophBe/knowcelium/modules/ingestion/migrations"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/app"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/connectors"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/documents"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/events"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/iamclient"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/registry"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/registryhttp"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/secrets"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/server"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/store"
	"github.com/ChristophBe/knowcelium/platform/go/config"
	"github.com/ChristophBe/knowcelium/platform/go/grpcserver"
	"github.com/ChristophBe/knowcelium/platform/go/logging"
	"github.com/ChristophBe/knowcelium/platform/go/metrics"
	"github.com/ChristophBe/knowcelium/platform/go/natsx"
	"github.com/ChristophBe/knowcelium/platform/go/postgres"
	"github.com/ChristophBe/knowcelium/platform/go/telemetry"
)

type Config struct {
	config.Base
	// DatabaseURL is the Postgres database holding the ingestion schema.
	DatabaseURL string `env:"DATABASE_URL" envDefault:"postgres://kb:kb@localhost:5432/kb?sslmode=disable"`
	// NATSURL is the NATS server with JetStream that carries the
	// knowcel.ingestion.* events (comma-separated for a cluster).
	NATSURL string `env:"NATS_URL" envDefault:"nats://localhost:4222"`
	// DocumentAddr is the document module (host:port), where uploads are
	// created and their status is set.
	DocumentAddr string `env:"DOCUMENT_ADDR" envDefault:"localhost:9001"`
	// IAMAddr is the iam module (host:port), which tells whether a caller is a
	// platform admin, who alone can read the connectors' status, and the teams
	// of a caller, so that a live search asks only the connectors they may
	// read. While it is down, only public connectors are searched.
	IAMAddr string `env:"IAM_ADDR" envDefault:"localhost:9006"`
	// ConnectorSearchTimeout bounds a live connector search; a connector that
	// has not answered by then is reported as unavailable.
	ConnectorSearchTimeout time.Duration `env:"CONNECTOR_SEARCH_TIMEOUT" envDefault:"5s"`
	// HTTPPort serves the connector registration API (POST /v1/register and
	// /v1/heartbeat) that connector services call; like KNOWCEL_GRPC_PORT it
	// has the port of module.yaml (http_port) as its default. It is not routed through the gateway.
	HTTPPort int `env:"HTTP_PORT" envDefault:"9202"`
	// SecretsKey encrypts the secrets of connector services and instances
	// before they are stored: 32 random bytes as base64, for example from
	// `openssl rand -base64 32`. Keep it safe: without it stored secrets cannot
	// be read, and changing it makes them unreadable. While it is empty, the
	// registry stores no secrets, so a service that needs one or an instance with
	// a secret setting is refused.
	SecretsKey string `env:"SECRETS_KEY"`
}

func (c Config) Validate(p *config.Problems) {
	c.Base.Validate(p)
	p.URL("KNOWCEL_DATABASE_URL", c.DatabaseURL, "postgres", "postgresql")
	// A comma-separated list names several servers of one cluster.
	for _, server := range strings.Split(c.NATSURL, ",") {
		p.URL("KNOWCEL_NATS_URL", strings.TrimSpace(server), "nats", "tls", "ws", "wss")
	}
	p.Addr("KNOWCEL_DOCUMENT_ADDR", c.DocumentAddr)
	p.Addr("KNOWCEL_IAM_ADDR", c.IAMAddr)
	if c.HTTPPort <= 0 || c.HTTPPort > 65535 || c.HTTPPort == c.GRPCPort || c.HTTPPort == c.MetricsPort {
		p.Addf("KNOWCEL_HTTP_PORT", "must be a port from 1 to 65535 other than the gRPC and metrics ports, got %d", c.HTTPPort)
	}
	if c.SecretsKey != "" {
		if _, err := secrets.ParseKey(c.SecretsKey); err != nil {
			p.Addf("KNOWCEL_SECRETS_KEY", "%v", err)
		}
	}
	if c.ConnectorSearchTimeout <= 0 {
		p.Addf("KNOWCEL_CONNECTOR_SEARCH_TIMEOUT", "must be positive, got %s", c.ConnectorSearchTimeout)
	}
}

// loadConfig reads the configuration with the ports of module.yaml as defaults.
func loadConfig() (Config, error) {
	return config.Load(func(c *Config) { c.DefaultPorts(9002, 9102) })
}

func main() {
	cfg, err := loadConfig()
	if err != nil {
		// Before logging is set up: one plain message listing every problem.
		fmt.Fprintln(os.Stderr, "ingestion-service:", err)
		os.Exit(1)
	}
	if err := run(cfg); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run(cfg Config) error {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		return grpcserver.Probe(cfg.GRPCPort)
	}
	log := logging.Setup(cfg.LogLevel, cfg.LogFormat, "ingestion-service")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	shutdown, err := telemetry.Setup(ctx, cfg.OTelEndpoint, "ingestion-service")
	if err != nil {
		return err
	}
	defer shutdown()
	if err := metrics.Start(ctx, cfg.MetricsPort, log); err != nil {
		return err
	}

	pool, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool, "ingestion", migrations.FS, log); err != nil {
		return err
	}

	nc, js, err := natsx.Connect(cfg.NATSURL, "ingestion-service")
	if err != nil {
		return err
	}
	defer nc.Close()
	if err := events.EnsureStream(ctx, js); err != nil {
		return err
	}

	conn, err := grpcserver.Dial(cfg.DocumentAddr)
	if err != nil {
		return err
	}
	defer conn.Close()

	// Resolves who is a platform admin and the teams of each caller, cached briefly; lazy like document's.
	iamConn, err := grpcserver.Dial(cfg.IAMAddr)
	if err != nil {
		return err
	}
	defer iamConn.Close()
	callers := grpcserver.NewResolver(iamclient.Resolve(iamv1.NewIamServiceClient(iamConn)), grpcserver.DefaultPrincipalTTL, log)

	queries := store.New(pool)
	prometheus.MustRegister(store.NewJobsCollector(queries))
	service := app.New(
		store.NewJobs(queries),
		documents.New(documentv1.NewDocumentServiceClient(conn)),
		events.NewPublisher(events.NewJetStream(js)),
	)
	status := connectors.New(store.NewConnectors(queries))
	var box *secrets.Box
	if cfg.SecretsKey != "" {
		key, err := secrets.ParseKey(cfg.SecretsKey) // checked by Validate
		if err != nil {
			return err
		}
		if box, err = secrets.New(key); err != nil {
			return err
		}
	} else {
		log.Warn("KNOWCEL_SECRETS_KEY is not set: connector services and instances with secrets are refused until it is")
	}
	callServices := registry.NewHTTPClient()
	services := registry.New(store.NewRegistry(queries), box, callServices, net.DefaultResolver,
		events.NewPublisher(events.NewJetStream(js)), log)
	srv := grpcserver.New(log)
	ingestionv1.RegisterIngestionServiceServer(srv, server.New(service, log).
		WithConnectors(status, callers).
		WithRegistry(services, callers).
		WithConnectorSearch(connectors.NewSearcher(services, callServices, cfg.ConnectorSearchTimeout, log)))

	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return events.Consume(ctx, js, service, log) })
	g.Go(func() error { return events.ConsumeConnectors(ctx, js, status, log) })
	g.Go(func() error { return events.ConsumeReindex(ctx, js, service, log) })
	g.Go(func() error { return srv.Run(ctx, cfg.GRPCPort) })
	g.Go(func() error { return registryhttp.Run(ctx, cfg.HTTPPort, registryhttp.Handler(services, log), log) })
	return g.Wait()
}
