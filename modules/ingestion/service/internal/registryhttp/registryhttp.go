// Package registryhttp serves the HTTP API connector services use to register
// (POST /v1/register) and to say they are alive (POST /v1/heartbeat). It is
// not routed through the gateway: a service authenticates with a registration
// token, then with the token its registration returned. See
// docs/operations/connectors.md.
package registryhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ChristophBe/knowcelium/connector-api/go/connectorapi"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/registry"
)

const maxBody = 256 << 10

// Registrar is what the handler needs of the registry.
type Registrar interface {
	Register(ctx context.Context, token string, req registry.RegisterRequest) (registry.RegisterResult, error)
	Heartbeat(ctx context.Context, token string, req registry.HeartbeatRequest) (registry.HeartbeatResult, error)
}

// Handler returns the registration API.
func Handler(r Registrar, log *slog.Logger) http.Handler {
	h := &handler{r: r, log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/register", h.register)
	mux.HandleFunc("POST /v1/heartbeat", h.heartbeat)
	return mux
}

type handler struct {
	r   Registrar
	log *slog.Logger
}

// registerRequest is the body of POST /v1/register: where the service can be
// reached and what it says about itself (the contract's /v1/info).
type registerRequest struct {
	URL  string            `json:"url"`
	Info connectorapi.Info `json:"info"`
}

// registerResponse is the answer to a registration; a new service is pending.
type registerResponse struct {
	ServiceID string `json:"service_id"`
	Status    string `json:"status"`
}

// heartbeatRequest names the service's URL and may refresh its info.
type heartbeatRequest struct {
	URL  string             `json:"url"`
	Info *connectorapi.Info `json:"info,omitempty"`
}

type heartbeatResponse struct {
	// Status is pending, approved or rejected.
	Status string `json:"status"`
	// Secret is the bearer secret Knowcelium sends with its calls; present
	// once the service is approved.
	Secret string `json:"secret,omitempty"`
}

func (h *handler) register(w http.ResponseWriter, r *http.Request) {
	token, ok := bearer(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Send the registration token as Authorization: Bearer <token>.")
		return
	}
	var req registerRequest
	if !decode(w, r, &req) {
		return
	}
	res, err := h.r.Register(r.Context(), token, registry.RegisterRequest{
		URL: req.URL, ContractVersions: req.Info.ContractVersions, Info: toInfo(req.Info),
	})
	if err != nil {
		h.fail(w, "register", err)
		return
	}
	writeJSON(w, http.StatusCreated, registerResponse{ServiceID: res.ServiceID.String(), Status: string(res.Status)})
}

func (h *handler) heartbeat(w http.ResponseWriter, r *http.Request) {
	token, ok := bearer(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Send the registration token as Authorization: Bearer <token>.")
		return
	}
	var req heartbeatRequest
	if !decode(w, r, &req) {
		return
	}
	hb := registry.HeartbeatRequest{}
	if req.Info != nil {
		info := toInfo(*req.Info)
		hb.Info, hb.ContractVersions = &info, req.Info.ContractVersions
	}
	res, err := h.r.Heartbeat(r.Context(), token, hb)
	if err != nil {
		h.fail(w, "heartbeat", err)
		return
	}
	writeJSON(w, http.StatusOK, heartbeatResponse{Status: string(res.Status), Secret: res.Secret})
}

func (h *handler) fail(w http.ResponseWriter, op string, err error) {
	var inv *registry.InvalidError
	switch {
	case errors.Is(err, registry.ErrTokenRefused):
		writeError(w, http.StatusUnauthorized, "invalid_token", err.Error())
	case errors.Is(err, registry.ErrBadCredentials):
		// The service is unknown (removed): it should register again.
		writeError(w, http.StatusNotFound, "unknown_service", "No service is registered with this token; register again with a new registration token.")
	case errors.Is(err, registry.ErrURLTaken):
		writeError(w, http.StatusConflict, "already_registered", err.Error()+". Remove the old entry in Knowcelium or use another URL.")
	case errors.As(err, &inv):
		writeError(w, http.StatusBadRequest, "invalid_request", inv.Error())
	case errors.Is(err, registry.ErrNoSecretsKey):
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Knowcelium has no KNOWCEL_SECRETS_KEY yet; ask its administrator.")
	default:
		h.log.Error("connector registration: "+op, "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "Something went wrong; try again later.")
	}
}

func toInfo(i connectorapi.Info) registry.Info {
	out := registry.Info{Title: i.Title, Kind: i.Kind, Complete: i.Complete, Schema: i.SettingsSchema}
	if i.Description != nil {
		out.Description = *i.Description
	}
	if i.Version != nil {
		out.Version = *i.Version
	}
	for _, c := range i.Capabilities {
		if c.Valid() {
			out.Capabilities = append(out.Capabilities, string(c))
		}
	}
	return out
}

func bearer(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	token = strings.TrimSpace(token)
	return token, ok && strings.EqualFold(scheme, "Bearer") && token != ""
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	if err := dec.Decode(into); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "The body must be a JSON object as documented in docs/operations/connectors.md.")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, connectorapi.Error{Code: code, Message: message})
}

// Run serves the API on port until ctx ends.
func Run(ctx context.Context, port int, h http.Handler, log *slog.Logger) error {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return fmt.Errorf("listen for connector registration: %w", err)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.InfoContext(ctx, "serving connector registration", "port", port)
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
