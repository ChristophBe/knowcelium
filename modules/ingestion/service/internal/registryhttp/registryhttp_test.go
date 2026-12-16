package registryhttp

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/registry"
)

type fakeRegistrar struct {
	registerErr, heartbeatErr error
	gotToken                  string
	gotRegister               registry.RegisterRequest
	gotHeartbeat              registry.HeartbeatRequest
}

func (f *fakeRegistrar) Register(_ context.Context, token string, req registry.RegisterRequest) (registry.RegisterResult, error) {
	f.gotToken, f.gotRegister = token, req
	return registry.RegisterResult{ServiceID: uuid.MustParse("11111111-1111-1111-1111-111111111111"), Status: registry.StatusPending}, f.registerErr
}

func (f *fakeRegistrar) Heartbeat(_ context.Context, token string, req registry.HeartbeatRequest) (registry.HeartbeatResult, error) {
	f.gotToken, f.gotHeartbeat = token, req
	return registry.HeartbeatResult{Status: registry.StatusApproved, Secret: "kcx_secret"}, f.heartbeatErr
}

func do(t *testing.T, f *fakeRegistrar, method, path, auth, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	Handler(f, slog.New(slog.DiscardHandler)).ServeHTTP(rec, req)
	return rec
}

const registerBody = `{"url":"https://c.example.com","info":{"kind":"wiki","title":"Wiki","contract_versions":["v1"],"capabilities":["sync"],"complete":false,"settings_schema":{}}}`

func TestRegister(t *testing.T) {
	f := &fakeRegistrar{}
	rec := do(t, f, "POST", "/v1/register", "Bearer kct_token", registerBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("code = %d: %s", rec.Code, rec.Body)
	}
	var got registerResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Status != "pending" || got.ServiceID == "" {
		t.Errorf("response = %+v, %v", got, err)
	}
	if f.gotToken != "kct_token" || f.gotRegister.URL != "https://c.example.com" || f.gotRegister.Info.Kind != "wiki" ||
		f.gotRegister.ContractVersions[0] != "v1" || f.gotRegister.Info.Capabilities[0] != "sync" {
		t.Errorf("registrar got token %q, %+v", f.gotToken, f.gotRegister)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("the response may be cached")
	}
}

func TestRegisterErrors(t *testing.T) {
	tests := []struct {
		name   string
		auth   string
		body   string
		err    error
		want   int
		reason string
	}{
		{"no token", "", registerBody, nil, 401, "unauthorized"},
		{"basic auth", "Basic abc", registerBody, nil, 401, "unauthorized"},
		{"refused token", "Bearer x", registerBody, registry.ErrTokenRefused, 401, "invalid_token"},
		{"url taken", "Bearer x", registerBody, registry.ErrURLTaken, 409, "already_registered"},
		{"bad request", "Bearer x", registerBody, &registry.InvalidError{Violations: []registry.Violation{{Field: "url", Description: "no"}}}, 400, "invalid_request"},
		{"not json", "Bearer x", "nope", nil, 400, "invalid_request"},
		{"no key", "Bearer x", registerBody, registry.ErrNoSecretsKey, 503, "unavailable"},
		{"internal", "Bearer x", registerBody, context.DeadlineExceeded, 500, "internal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, &fakeRegistrar{registerErr: tt.err}, "POST", "/v1/register", tt.auth, tt.body)
			var e struct{ Code, Message string }
			_ = json.Unmarshal(rec.Body.Bytes(), &e)
			if rec.Code != tt.want || e.Code != tt.reason || e.Message == "" {
				t.Errorf("got %d %+v, want %d %s", rec.Code, e, tt.want, tt.reason)
			}
		})
	}
}

func TestHeartbeat(t *testing.T) {
	f := &fakeRegistrar{}
	rec := do(t, f, "POST", "/v1/heartbeat", "bearer kct_abc", `{"url":"https://c.example.com","info":{"kind":"wiki","title":"W","contract_versions":["v1"],"capabilities":[],"complete":false,"settings_schema":{}}}`)
	if rec.Code != 200 {
		t.Fatalf("code = %d: %s", rec.Code, rec.Body)
	}
	var got heartbeatResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if got.Status != "approved" || got.Secret != "kcx_secret" {
		t.Errorf("response = %+v", got)
	}
	if f.gotToken != "kct_abc" || f.gotHeartbeat.Info == nil || f.gotHeartbeat.Info.Title != "W" {
		t.Errorf("registrar got %q %+v", f.gotToken, f.gotHeartbeat)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("a response with a secret may be cached")
	}

	// An unknown service is a 404, on which a service registers again.
	rec = do(t, &fakeRegistrar{heartbeatErr: registry.ErrBadCredentials}, "POST", "/v1/heartbeat", "Bearer nope", `{}`)
	if rec.Code != 404 {
		t.Errorf("unknown service: %d", rec.Code)
	}
	if rec = do(t, &fakeRegistrar{}, "POST", "/v1/heartbeat", "", `{}`); rec.Code != 401 {
		t.Errorf("no credentials: %d", rec.Code)
	}
}

func TestOnlyTheTwoEndpointsExist(t *testing.T) {
	for _, tt := range [][2]string{{"GET", "/v1/register"}, {"POST", "/v1/info"}, {"POST", "/"}, {"GET", "/metrics"}} {
		if rec := do(t, &fakeRegistrar{}, tt[0], tt[1], "Bearer x", ""); rec.Code != 404 && rec.Code != 405 {
			t.Errorf("%s %s = %d", tt[0], tt[1], rec.Code)
		}
	}
}

func TestErrorsDoNotEchoCredentials(t *testing.T) {
	rec := do(t, &fakeRegistrar{registerErr: registry.ErrTokenRefused}, "POST", "/v1/register", "Bearer kct_supersecret", registerBody)
	if strings.Contains(rec.Body.String(), "supersecret") {
		t.Error("the token is echoed")
	}
}
