package main

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ChristophBe/knowcelium/platform/go/config"
)

func TestDefaultConfigIsValid(t *testing.T) {
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GRPCPort != 9002 || cfg.MetricsPort != 9102 {
		t.Errorf("ports = %d, %d; want the module.yaml ports", cfg.GRPCPort, cfg.MetricsPort)
	}
}

func TestNATSClusterURLsAreValid(t *testing.T) {
	t.Setenv("KNOWCEL_NATS_URL", "nats://a:4222, tls://b:4222")
	if _, err := loadConfig(); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidConfigListsEveryProblem(t *testing.T) {
	t.Setenv("KNOWCEL_DATABASE_URL", "kb")
	t.Setenv("KNOWCEL_NATS_URL", "http://nats:4222")
	t.Setenv("KNOWCEL_DOCUMENT_ADDR", "document-service")
	t.Setenv("KNOWCEL_METRICS_PORT", "9002")
	_, err := loadConfig()
	var cfgErr *config.Error
	if !errors.As(err, &cfgErr) {
		t.Fatalf("err = %v, want *config.Error", err)
	}
	want := []string{
		"KNOWCEL_METRICS_PORT: must differ from KNOWCEL_GRPC_PORT (both 9002)",
		`KNOWCEL_DATABASE_URL: must be a URL with a host and scheme postgres or postgresql, got "kb"`,
		`KNOWCEL_NATS_URL: must be a URL with a host and scheme nats or tls or ws or wss, got "http://nats:4222"`,
		`KNOWCEL_DOCUMENT_ADDR: must be host:port, got "document-service"`,
	}
	if !slices.Equal(cfgErr.Problems, want) {
		t.Errorf("problems = %q\nwant %q", cfgErr.Problems, want)
	}
}

func TestConnectorSearchSettingsAreChecked(t *testing.T) {
	t.Setenv("KNOWCEL_IAM_ADDR", "iam-service")
	t.Setenv("KNOWCEL_CONNECTOR_SEARCH_TIMEOUT", "0s")
	_, err := loadConfig()
	var cfgErr *config.Error
	if !errors.As(err, &cfgErr) {
		t.Fatalf("err = %v, want *config.Error", err)
	}
	for _, want := range []string{
		"KNOWCEL_IAM_ADDR: must be host:port, got \"iam-service\"",
		"KNOWCEL_CONNECTOR_SEARCH_TIMEOUT: must be positive, got 0s",
	} {
		if !slices.Contains(cfgErr.Problems, want) {
			t.Errorf("problems %v lack %q", cfgErr.Problems, want)
		}
	}
}

func TestSecretsKeyAndHTTPPortAreChecked(t *testing.T) {
	cfg, err := loadConfig()
	if err != nil || cfg.HTTPPort != 9202 || cfg.SecretsKey != "" {
		t.Fatalf("defaults: %+v, %v", cfg, err)
	}
	t.Setenv("KNOWCEL_SECRETS_KEY", "tooshort")
	t.Setenv("KNOWCEL_HTTP_PORT", "9002")
	_, err = loadConfig()
	var cfgErr *config.Error
	if !errors.As(err, &cfgErr) {
		t.Fatalf("err = %v, want *config.Error", err)
	}
	for _, setting := range []string{"KNOWCEL_SECRETS_KEY: ", "KNOWCEL_HTTP_PORT: "} {
		if !slices.ContainsFunc(cfgErr.Problems, func(p string) bool { return strings.HasPrefix(p, setting) }) {
			t.Errorf("problems %v lack %s", cfgErr.Problems, setting)
		}
	}
	t.Setenv("KNOWCEL_SECRETS_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	t.Setenv("KNOWCEL_HTTP_PORT", "9202")
	if _, err := loadConfig(); err != nil {
		t.Errorf("a valid key: %v", err)
	}
}
