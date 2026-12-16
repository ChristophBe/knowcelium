package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/secrets"
)

const (
	adminID    = "admin"
	secretText = "s3cr3t-api-token-value"
)

type fakeClient struct {
	info       Info
	infoErr    error
	problems   []Problem
	validateIn []map[string]any
	validated  int
	secretSeen []string
}

func (f *fakeClient) Info(_ context.Context, _, secret string) (Info, error) {
	f.secretSeen = append(f.secretSeen, secret)
	return f.info, f.infoErr
}

func (f *fakeClient) Validate(_ context.Context, _, secret string, settings map[string]any) ([]Problem, error) {
	f.validated++
	f.secretSeen = append(f.secretSeen, secret)
	f.validateIn = append(f.validateIn, settings)
	return f.problems, nil
}

type fakeResolver map[string][]netip.Addr

func (r fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if a, ok := r[host]; ok {
		return a, nil
	}
	return nil, errors.New("no such host")
}

type fakeNotifier struct {
	mu     sync.Mutex
	events [][2][]string
}

func (n *fakeNotifier) ConnectorsChanged(_ context.Context, s, i []string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.events = append(n.events, [2][]string{s, i})
	return nil
}

var testSchema = map[string]any{
	"type":     "object",
	"required": []any{"base_url", "token"},
	"properties": map[string]any{
		"base_url": map[string]any{"type": "string"},
		"token":    map[string]any{"type": "string", "writeOnly": true},
		"limit":    map[string]any{"type": "integer"},
	},
}

type env struct {
	reg      *Registry
	repo     *memRepo
	client   *fakeClient
	notifier *fakeNotifier
	logs     *bytes.Buffer
	clock    *time.Time
}

func newEnv(t *testing.T, withKey bool) *env {
	t.Helper()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	e := &env{clock: &now, client: &fakeClient{info: testInfo()}, notifier: &fakeNotifier{}, logs: &bytes.Buffer{}}
	clock := func() time.Time { return *e.clock }
	e.repo = newMemRepo(clock)
	var box *secrets.Box
	if withKey {
		var err error
		if box, err = secrets.New(bytes.Repeat([]byte{9}, secrets.KeySize)); err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.NewJSONHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.reg = New(e.repo, box, e.client, fakeResolver{
		"connector.example.com": {netip.MustParseAddr("203.0.113.5")},
		"rebind.example.com":    {netip.MustParseAddr("169.254.169.254")},
	}, e.notifier, log).WithClock(clock)
	return e
}

func testInfo() Info {
	return Info{Title: "Wiki", Kind: "wiki", Capabilities: []string{"sync", "search"}, Schema: testSchema}
}

// registered is a RegisterResult with the registration token that was used.
type registered struct {
	RegisterResult
	token string
}

func (e *env) register(t *testing.T, url string) registered {
	t.Helper()
	_, token, err := e.reg.CreateToken(t.Context(), adminID, "wiki", 0)
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.reg.Register(t.Context(), token, RegisterRequest{URL: url, ContractVersions: []string{"v1"}, Info: testInfo()})
	if err != nil {
		t.Fatal(err)
	}
	return registered{res, token}
}

func (e *env) approvedService(t *testing.T) Service {
	t.Helper()
	res := e.register(t, "https://connector.example.com")
	svc, err := e.reg.Approve(t.Context(), res.ServiceID, false)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func spec(name string) InstanceSpec {
	return InstanceSpec{Name: name, Public: true, Sync: true, LiveSearch: true,
		Settings: map[string]any{"base_url": "https://wiki.example.com", "token": secretText}}
}

func TestRegisteredServiceStaysPendingUntilApproved(t *testing.T) {
	e := newEnv(t, true)
	res := e.register(t, "https://connector.example.com/")
	if res.Status != StatusPending {
		t.Fatalf("status = %s", res.Status)
	}
	hb, err := e.reg.Heartbeat(t.Context(), res.token, HeartbeatRequest{})
	if err != nil || hb.Status != StatusPending || hb.Secret != "" {
		t.Fatalf("heartbeat while pending = %+v, %v", hb, err)
	}
	if _, err := e.reg.CreateInstance(t.Context(), adminID, res.ServiceID, spec("a")); !errors.Is(err, ErrNotApproved) {
		t.Errorf("instance on a pending service: %v, want ErrNotApproved", err)
	}
	if _, err := e.reg.Test(t.Context(), res.ServiceID, uuid.Nil, spec("a").Settings); !errors.Is(err, ErrNotApproved) {
		t.Errorf("test on a pending service: %v, want ErrNotApproved", err)
	}

	svc, err := e.reg.Approve(t.Context(), res.ServiceID, false)
	if err != nil || svc.Status != StatusApproved {
		t.Fatalf("Approve = %+v, %v", svc, err)
	}
	if svc.URL != "https://connector.example.com" {
		t.Errorf("url = %q, want the trailing slash trimmed", svc.URL)
	}
	hb, err = e.reg.Heartbeat(t.Context(), res.token, HeartbeatRequest{})
	if err != nil || hb.Status != StatusApproved || !strings.HasPrefix(hb.Secret, "kcx_") {
		t.Fatalf("heartbeat after approval = %+v, %v", hb, err)
	}
	// A restarted service gets the secret again.
	if again, _ := e.reg.Heartbeat(t.Context(), res.token, HeartbeatRequest{}); again.Secret != hb.Secret {
		t.Error("the secret was not repeated")
	}
	if len(e.notifier.events) == 0 {
		t.Error("approving published no connectors_changed")
	}
}

func TestApproveAndRejectOnlyOnce(t *testing.T) {
	e := newEnv(t, true)
	res := e.register(t, "https://connector.example.com")
	if _, err := e.reg.Reject(t.Context(), res.ServiceID); err != nil {
		t.Fatal(err)
	}
	if hb, _ := e.reg.Heartbeat(t.Context(), res.token, HeartbeatRequest{}); hb.Status != StatusRejected || hb.Secret != "" {
		t.Errorf("rejected service heartbeat = %+v", hb)
	}
	if _, err := e.reg.Reject(t.Context(), res.ServiceID); !errors.Is(err, ErrNotPending) {
		t.Errorf("second reject: %v", err)
	}
	if _, err := e.reg.Approve(t.Context(), res.ServiceID, false); err != nil {
		t.Errorf("a rejected service can still be approved: %v", err)
	}
	if _, err := e.reg.Approve(t.Context(), res.ServiceID, false); !errors.Is(err, ErrNotPending) {
		t.Errorf("second approve: %v", err)
	}
}

func TestRegistrationTokens(t *testing.T) {
	req := func(url string) RegisterRequest {
		return RegisterRequest{URL: url, ContractVersions: []string{"v1"}, Info: testInfo()}
	}
	t.Run("a reused token is refused", func(t *testing.T) {
		e := newEnv(t, true)
		_, token, _ := e.reg.CreateToken(t.Context(), adminID, "", 0)
		if _, err := e.reg.Register(t.Context(), token, req("https://a.example.com")); err != nil {
			t.Fatal(err)
		}
		if _, err := e.reg.Register(t.Context(), token, req("https://b.example.com")); !errors.Is(err, ErrTokenRefused) {
			t.Errorf("second use: %v, want ErrTokenRefused", err)
		}
	})
	t.Run("an expired token is refused", func(t *testing.T) {
		e := newEnv(t, true)
		_, token, _ := e.reg.CreateToken(t.Context(), adminID, "", time.Hour)
		*e.clock = e.clock.Add(time.Hour + time.Second)
		if _, err := e.reg.Register(t.Context(), token, req("https://a.example.com")); !errors.Is(err, ErrTokenRefused) {
			t.Errorf("expired: %v, want ErrTokenRefused", err)
		}
	})
	t.Run("a revoked token is refused", func(t *testing.T) {
		e := newEnv(t, true)
		tok, token, _ := e.reg.CreateToken(t.Context(), adminID, "", 0)
		if err := e.reg.RevokeToken(t.Context(), tok.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := e.reg.Register(t.Context(), token, req("https://a.example.com")); !errors.Is(err, ErrTokenRefused) {
			t.Errorf("revoked: %v, want ErrTokenRefused", err)
		}
	})
	t.Run("an unknown token is refused", func(t *testing.T) {
		e := newEnv(t, true)
		if _, err := e.reg.Register(t.Context(), "kct_nope", req("https://a.example.com")); !errors.Is(err, ErrTokenRefused) {
			t.Errorf("unknown: %v", err)
		}
	})
	t.Run("a bad request does not use up the token", func(t *testing.T) {
		e := newEnv(t, true)
		_, token, _ := e.reg.CreateToken(t.Context(), adminID, "", 0)
		var inv *InvalidError
		if _, err := e.reg.Register(t.Context(), token, req("ftp://a.example.com")); !errors.As(err, &inv) {
			t.Fatalf("bad url: %v", err)
		}
		if _, err := e.reg.Register(t.Context(), token, req("https://a.example.com")); err != nil {
			t.Errorf("token was used up by a bad request: %v", err)
		}
	})
	t.Run("a used token cannot be revoked", func(t *testing.T) {
		e := newEnv(t, true)
		tok, token, _ := e.reg.CreateToken(t.Context(), adminID, "", 0)
		_, _ = e.reg.Register(t.Context(), token, req("https://a.example.com"))
		if err := e.reg.RevokeToken(t.Context(), tok.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("revoke used: %v", err)
		}
	})
	t.Run("the ttl is bounded", func(t *testing.T) {
		e := newEnv(t, true)
		for _, ttl := range []time.Duration{time.Second, 31 * 24 * time.Hour} {
			if _, _, err := e.reg.CreateToken(t.Context(), adminID, "", ttl); err == nil {
				t.Errorf("ttl %s accepted", ttl)
			}
		}
	})
	t.Run("only a hash is stored", func(t *testing.T) {
		e := newEnv(t, true)
		_, token, _ := e.reg.CreateToken(t.Context(), adminID, "", 0)
		for _, mt := range e.repo.tokens {
			if bytes.Contains(mt.Hash, []byte(token)) || len(mt.Hash) != 32 {
				t.Error("the token is stored, not its hash")
			}
		}
	})
}

func TestRegisterRefusesBadAddressesAndInfo(t *testing.T) {
	e := newEnv(t, true)
	_, token, _ := e.reg.CreateToken(t.Context(), adminID, "", 0)
	for _, url := range []string{"http://169.254.169.254/latest", "https://169.254.169.254", "https://[fe80::1]", "https://metadata.google.internal", "not a url", "https://user:pw@a.example.com"} {
		_, err := e.reg.Register(t.Context(), token, RegisterRequest{URL: url, ContractVersions: []string{"v1"}, Info: testInfo()})
		var inv *InvalidError
		if !errors.As(err, &inv) {
			t.Errorf("Register(%q) = %v, want InvalidError", url, err)
		}
	}
	bad := testInfo()
	bad.Kind = "Not Valid"
	if _, err := e.reg.Register(t.Context(), token, RegisterRequest{URL: "https://a.example.com", ContractVersions: []string{"v1"}, Info: bad}); err == nil {
		t.Error("an invalid kind was accepted")
	}
	if _, err := e.reg.Register(t.Context(), token, RegisterRequest{URL: "https://a.example.com", ContractVersions: []string{"v2"}, Info: testInfo()}); err == nil {
		t.Error("a service without v1 was accepted")
	}
	weird := testInfo()
	weird.Schema = map[string]any{"properties": map[string]any{"x": map[string]any{"type": "array"}}}
	if _, err := e.reg.Register(t.Context(), token, RegisterRequest{URL: "https://a.example.com", ContractVersions: []string{"v1"}, Info: weird}); err == nil {
		t.Error("an unsupported schema was accepted")
	}
}

func TestMetadataAddressesAreAlwaysRefused(t *testing.T) {
	e := newEnv(t, true)
	// By add, also with allow_http: the refusal does not depend on it.
	for _, url := range []string{"http://169.254.169.254", "https://169.254.169.254/x", "http://[fd00:ec2::254]", "http://100.100.100.200", "https://[::ffff:169.254.169.254]", "http://metadata.google.internal"} {
		for _, allowHTTP := range []bool{false, true} {
			var inv *InvalidError
			if _, err := e.reg.Add(t.Context(), adminID, url, "", allowHTTP); !errors.As(err, &inv) {
				t.Errorf("Add(%q, allowHTTP=%v) = %v, want InvalidError", url, allowHTTP, err)
			}
		}
	}
	if e.client.secretSeen != nil {
		t.Error("a refused address was contacted")
	}
	// A name that resolves to the metadata address.
	var inv *InvalidError
	if _, err := e.reg.Add(t.Context(), adminID, "https://rebind.example.com", "", false); !errors.As(err, &inv) {
		t.Errorf("rebind name: %v", err)
	}
	// Approving a registered service re-checks the address.
	res := e.register(t, "https://rebind.example.com")
	if _, err := e.reg.Approve(t.Context(), res.ServiceID, false); !errors.As(err, &inv) {
		t.Errorf("approve rebind name: %v", err)
	}
}

func TestAddByURL(t *testing.T) {
	e := newEnv(t, true)
	svc, err := e.reg.Add(t.Context(), adminID, "https://connector.example.com", "bearer-given-by-admin", false)
	if err != nil {
		t.Fatal(err)
	}
	if svc.Status != StatusApproved || svc.Registered || svc.Kind != "wiki" {
		t.Errorf("service = %+v", svc)
	}
	if e.client.secretSeen[0] != "bearer-given-by-admin" {
		t.Error("info was fetched without the secret")
	}
	if bytes.Contains(svc.SecretEnc, []byte("bearer-given-by-admin")) || len(svc.SecretEnc) == 0 {
		t.Error("the service secret is not stored encrypted")
	}
	if _, err := e.reg.Add(t.Context(), adminID, "https://connector.example.com", "", false); !errors.Is(err, ErrURLTaken) {
		t.Errorf("same url twice: %v", err)
	}
	var inv *InvalidError
	if _, err := e.reg.Add(t.Context(), adminID, "http://connector.example.com", "", false); !errors.As(err, &inv) {
		t.Errorf("http without allow_http: %v", err)
	}
	e.client.infoErr = &ServiceError{Message: "the service cannot be reached: connection refused"}
	if _, err := e.reg.Add(t.Context(), adminID, "https://other.example.com", "", false); !errors.As(err, &inv) || !strings.Contains(inv.Error(), "cannot be reached") {
		t.Errorf("unreachable service: %v", err)
	}
	if got, _ := e.repo.ListServices(t.Context()); len(got) != 1 {
		t.Errorf("a failed add stored a service: %d", len(got))
	}
}

func TestSecretsNeedAKey(t *testing.T) {
	e := newEnv(t, false)
	if _, err := e.reg.Add(t.Context(), adminID, "https://connector.example.com", "x", false); !errors.Is(err, ErrNoSecretsKey) {
		t.Errorf("add with a secret and no key: %v", err)
	}
	res := e.register(t, "https://connector.example.com")
	if _, err := e.reg.Approve(t.Context(), res.ServiceID, false); !errors.Is(err, ErrNoSecretsKey) {
		t.Errorf("approve with no key: %v", err)
	}
	// Without secrets nothing needs the key.
	svc, err := e.reg.Add(t.Context(), adminID, "https://other.example.com", "", false)
	if err != nil {
		t.Fatal(err)
	}
	s := spec("a")
	s.Settings = map[string]any{"base_url": "https://wiki.example.com"}
	s.Settings["token"] = ""
	if _, err := e.reg.CreateInstance(t.Context(), adminID, svc.ID, s); err == nil {
		t.Error("an instance missing a required secret was accepted")
	}
	if _, err := e.reg.CreateInstance(t.Context(), adminID, svc.ID, spec("a")); !errors.Is(err, ErrNoSecretsKey) {
		t.Errorf("secret setting with no key: %v", err)
	}
}

func TestInstanceSecretsAreEncryptedAndNeverLeak(t *testing.T) {
	e := newEnv(t, true)
	svc := e.approvedService(t)
	i, err := e.reg.CreateInstance(t.Context(), adminID, svc.ID, spec("wiki"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(i.SecretsEnc, []byte(secretText)) || len(i.SecretsEnc) == 0 {
		t.Error("the secret is stored in plain text")
	}
	if _, ok := i.Settings["token"]; ok {
		t.Error("the secret is among the stored settings")
	}
	if i.Settings["base_url"] != "https://wiki.example.com" || fmt.Sprint(i.SecretKeys) != "[token]" {
		t.Errorf("instance = %+v", i)
	}
	stored, _ := json.Marshal(e.repo.instances[i.ID].Settings)
	if bytes.Contains(stored, []byte(secretText)) {
		t.Error("the settings column contains the secret")
	}
	if strings.Contains(e.logs.String(), secretText) {
		t.Error("a log line contains the secret")
	}
	for _, ev := range e.notifier.events {
		if strings.Contains(fmt.Sprint(ev), secretText) {
			t.Error("an event contains the secret")
		}
	}

	m, err := e.reg.Managed(t.Context())
	if err != nil || len(m) != 1 {
		t.Fatalf("Managed = %v, %v", m, err)
	}
	if m[0].Settings["token"] != secretText || m[0].Settings["base_url"] != "https://wiki.example.com" {
		t.Errorf("managed settings = %v", m[0].Settings)
	}
	if m[0].ServiceSecret == "" {
		t.Error("managed has no service secret")
	}

	// Another row's blob does not decrypt: the id is bound into it.
	other, _ := e.reg.CreateInstance(t.Context(), adminID, svc.ID, spec("other"))
	o := e.repo.instances[other.ID]
	o.SecretsEnc = i.SecretsEnc
	e.repo.instances[other.ID] = o
	if _, err := e.reg.Managed(t.Context()); !errors.Is(err, secrets.ErrDecrypt) {
		t.Errorf("a blob moved to another instance decrypted: %v", err)
	}
}

func TestUpdateKeepsSecretsLeftOut(t *testing.T) {
	e := newEnv(t, true)
	svc := e.approvedService(t)
	i, _ := e.reg.CreateInstance(t.Context(), adminID, svc.ID, spec("wiki"))

	s := spec("wiki-renamed")
	s.Settings = map[string]any{"base_url": "https://new.example.com", "token": ""}
	updated, err := e.reg.UpdateInstance(t.Context(), i.ID, s)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "wiki-renamed" || updated.Settings["base_url"] != "https://new.example.com" {
		t.Errorf("updated = %+v", updated)
	}
	m, _ := e.reg.Managed(t.Context())
	if m[0].Settings["token"] != secretText {
		t.Errorf("the secret was lost: %v", m[0].Settings["token"])
	}

	s.Settings["token"] = "rotated"
	if _, err := e.reg.UpdateInstance(t.Context(), i.ID, s); err != nil {
		t.Fatal(err)
	}
	m, _ = e.reg.Managed(t.Context())
	if m[0].Settings["token"] != "rotated" {
		t.Errorf("the secret was not replaced: %v", m[0].Settings["token"])
	}
}

func TestInstanceValidation(t *testing.T) {
	e := newEnv(t, true)
	svc := e.approvedService(t)
	tests := map[string]struct {
		mod   func(*InstanceSpec)
		field string
	}{
		"no name":            {func(s *InstanceSpec) { s.Name = " " }, "spec.name"},
		"nothing enabled":    {func(s *InstanceSpec) { s.Sync, s.LiveSearch = false, false }, "spec.sync"},
		"short interval":     {func(s *InstanceSpec) { s.Interval = 5 }, "spec.interval_seconds"},
		"public with teams":  {func(s *InstanceSpec) { s.TeamIDs = []uuid.UUID{uuid.New()} }, "spec.team_ids"},
		"unknown setting":    {func(s *InstanceSpec) { s.Settings["nope"] = "x" }, "spec.settings.nope"},
		"missing required":   {func(s *InstanceSpec) { delete(s.Settings, "base_url") }, "spec.settings.base_url"},
		"wrong type":         {func(s *InstanceSpec) { s.Settings["limit"] = "ten" }, "spec.settings.limit"},
		"fractional integer": {func(s *InstanceSpec) { s.Settings["limit"] = 1.5 }, "spec.settings.limit"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := spec("x-" + strings.ReplaceAll(name, " ", "-"))
			tt.mod(&s)
			_, err := e.reg.CreateInstance(t.Context(), adminID, svc.ID, s)
			var inv *InvalidError
			if !errors.As(err, &inv) || inv.Violations[0].Field != tt.field {
				t.Errorf("err = %v, want a violation of %s", err, tt.field)
			}
			if strings.Contains(fmt.Sprint(err), secretText) {
				t.Error("the error repeats the secret")
			}
		})
	}
	if _, err := e.reg.CreateInstance(t.Context(), adminID, svc.ID, spec("dup")); err != nil {
		t.Fatal(err)
	}
	var inv *InvalidError
	if _, err := e.reg.CreateInstance(t.Context(), adminID, svc.ID, spec("dup")); !errors.As(err, &inv) {
		t.Errorf("duplicate name: %v", err)
	}
	// A service that cannot search refuses live search.
	svc2, _ := e.reg.repo.GetService(t.Context(), svc.ID)
	svc2.Capabilities = []string{"sync"}
	e.repo.services[svc.ID] = svc2
	if _, err := e.reg.CreateInstance(t.Context(), adminID, svc.ID, spec("live")); !errors.As(err, &inv) {
		t.Errorf("live search on a sync-only service: %v", err)
	}
}

func TestTestInstanceNamesWhatToFixAndStoresNothing(t *testing.T) {
	e := newEnv(t, true)
	svc := e.approvedService(t)

	t.Run("a setting the schema rejects never reaches the service", func(t *testing.T) {
		before := e.client.validated
		problems, err := e.reg.Test(t.Context(), svc.ID, uuid.Nil, map[string]any{"token": secretText})
		if err != nil {
			t.Fatal(err)
		}
		if len(problems) != 1 || problems[0].Setting != "base_url" || !strings.Contains(problems[0].Message, "required") {
			t.Errorf("problems = %+v", problems)
		}
		if e.client.validated != before {
			t.Error("the service was asked about settings that fail the schema")
		}
	})
	t.Run("the service's reason comes back", func(t *testing.T) {
		e.client.problems = []Problem{{Setting: "token", Message: "The token was refused by the wiki (401); create a new one."}}
		problems, err := e.reg.Test(t.Context(), svc.ID, uuid.Nil, spec("x").Settings)
		if err != nil || len(problems) != 1 || problems[0].Setting != "token" {
			t.Errorf("problems = %+v, %v", problems, err)
		}
		if got := e.client.validateIn[len(e.client.validateIn)-1]; got["token"] != secretText {
			t.Error("the settings were sent without the secret")
		}
	})
	t.Run("an instance's stored secret fills what is left out", func(t *testing.T) {
		e.client.problems = nil
		i, _ := e.reg.CreateInstance(t.Context(), adminID, svc.ID, spec("kept"))
		problems, err := e.reg.Test(t.Context(), uuid.Nil, i.ID, map[string]any{"base_url": "https://other.example.com"})
		if err != nil || len(problems) != 0 {
			t.Fatalf("problems = %+v, %v", problems, err)
		}
		if got := e.client.validateIn[len(e.client.validateIn)-1]; got["token"] != secretText {
			t.Error("the stored secret was not used")
		}
		stored, _ := e.repo.GetInstance(t.Context(), i.ID)
		if stored.Settings["base_url"] != "https://wiki.example.com" {
			t.Error("testing changed the stored instance")
		}
	})
	t.Run("nothing is stored", func(t *testing.T) {
		n := len(e.repo.instances)
		_, _ = e.reg.Test(t.Context(), svc.ID, uuid.Nil, map[string]any{})
		_, _ = e.reg.Test(t.Context(), svc.ID, uuid.Nil, spec("x").Settings)
		if len(e.repo.instances) != n {
			t.Error("a test stored an instance")
		}
	})
	t.Run("an unreachable service is reported as a problem", func(t *testing.T) {
		unreachable := &unreachableClient{}
		e.reg.client = unreachable
		problems, err := e.reg.Test(t.Context(), svc.ID, uuid.Nil, spec("x").Settings)
		if err != nil || len(problems) != 1 || !strings.Contains(problems[0].Message, "cannot be reached") {
			t.Errorf("problems = %+v, %v", problems, err)
		}
	})
}

type unreachableClient struct{ fakeClient }

func (*unreachableClient) Validate(context.Context, string, string, map[string]any) ([]Problem, error) {
	return nil, &ServiceError{Message: "the service cannot be reached: connection refused"}
}

func TestSettingsAreNotSentOverHTTPUnlessAllowed(t *testing.T) {
	e := newEnv(t, true)
	svc, err := e.reg.Add(t.Context(), adminID, "http://connector.example.com", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if problems, err := e.reg.Test(t.Context(), svc.ID, uuid.Nil, spec("x").Settings); err != nil || len(problems) != 0 {
		t.Errorf("allowed http: %+v, %v", problems, err)
	}
	// An administrator who withdraws the permission stops settings being sent.
	cur := e.repo.services[svc.ID]
	cur.AllowHTTP = false
	e.repo.services[svc.ID] = cur
	before := e.client.validated
	problems, _ := e.reg.Test(t.Context(), svc.ID, uuid.Nil, spec("x").Settings)
	if len(problems) != 1 || e.client.validated != before {
		t.Errorf("settings sent over http without permission: %+v", problems)
	}
}

func TestRemovingAServiceDeletesItsInstances(t *testing.T) {
	e := newEnv(t, true)
	svc := e.approvedService(t)
	i, _ := e.reg.CreateInstance(t.Context(), adminID, svc.ID, spec("wiki"))
	if err := e.reg.Remove(t.Context(), svc.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.repo.GetInstance(t.Context(), i.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("instance survived: %v", err)
	}
	last := e.notifier.events[len(e.notifier.events)-1]
	if fmt.Sprint(last[1]) != fmt.Sprint([]string{i.ID.String()}) {
		t.Errorf("event = %v", last)
	}
	if err := e.reg.Remove(t.Context(), svc.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second remove: %v", err)
	}
}

func TestHeartbeatRefreshesInfoAndRefusesStrangers(t *testing.T) {
	e := newEnv(t, true)
	res := e.register(t, "https://connector.example.com")
	if _, err := e.reg.Heartbeat(t.Context(), "kct_unknown", HeartbeatRequest{}); !errors.Is(err, ErrBadCredentials) {
		t.Errorf("unknown token: %v", err)
	}
	// A token nobody registered with is not a credential.
	_, reg, _ := e.reg.CreateToken(t.Context(), adminID, "", 0)
	if _, err := e.reg.Heartbeat(t.Context(), reg, HeartbeatRequest{}); !errors.Is(err, ErrBadCredentials) {
		t.Errorf("unused registration token: %v", err)
	}
	// The token that registered keeps working after it can no longer register.
	if _, err := e.reg.Register(t.Context(), res.token, RegisterRequest{URL: "https://z.example.com", ContractVersions: []string{"v1"}, Info: testInfo()}); !errors.Is(err, ErrTokenRefused) {
		t.Errorf("registering again: %v", err)
	}
	// Removing the service ends it: the service is told it is unknown.
	defer func() {
		_ = e.reg.Remove(t.Context(), res.ServiceID)
		if _, err := e.reg.Heartbeat(t.Context(), res.token, HeartbeatRequest{}); !errors.Is(err, ErrBadCredentials) {
			t.Errorf("heartbeat of a removed service: %v", err)
		}
	}()
	info := testInfo()
	info.Version = "2.0"
	if _, err := e.reg.Heartbeat(t.Context(), res.token, HeartbeatRequest{Info: &info, ContractVersions: []string{"v1"}}); err != nil {
		t.Fatal(err)
	}
	if e.repo.services[res.ServiceID].Version != "2.0" {
		t.Error("heartbeat did not refresh the info")
	}
	if _, err := e.reg.Heartbeat(t.Context(), res.token, HeartbeatRequest{Info: &info, ContractVersions: []string{"v9"}}); err == nil {
		t.Error("an invalid info was accepted")
	}
}
