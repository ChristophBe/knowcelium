package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	ingestionv1 "github.com/ChristophBe/knowcelium/modules/ingestion/api/go/ingestionv1"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/registry"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/secrets"
	"github.com/ChristophBe/knowcelium/platform/go/grpcserver"
)

const apiSecret = "very-secret-api-token"

// fakeRegistryRepo implements the parts of registry.Repository the tests use.
type fakeRegistryRepo struct {
	registry.Repository
	services  map[uuid.UUID]registry.Service
	instances map[uuid.UUID]registry.Instance
}

func (f *fakeRegistryRepo) CreateToken(context.Context, registry.Token) error { return nil }
func (f *fakeRegistryRepo) ListServices(context.Context) ([]registry.Service, error) {
	var out []registry.Service
	for _, s := range f.services {
		out = append(out, s)
	}
	return out, nil
}
func (f *fakeRegistryRepo) GetService(_ context.Context, id uuid.UUID) (registry.Service, error) {
	s, ok := f.services[id]
	if !ok {
		return registry.Service{}, registry.ErrNotFound
	}
	return s, nil
}
func (f *fakeRegistryRepo) CreateInstance(_ context.Context, i registry.Instance) (registry.Instance, error) {
	f.instances[i.ID] = i
	return i, nil
}
func (f *fakeRegistryRepo) GetInstance(_ context.Context, id uuid.UUID) (registry.Instance, error) {
	i, ok := f.instances[id]
	if !ok {
		return registry.Instance{}, registry.ErrNotFound
	}
	return i, nil
}
func (f *fakeRegistryRepo) UpdateInstance(_ context.Context, i registry.Instance) (registry.Instance, error) {
	f.instances[i.ID] = i
	return i, nil
}
func (f *fakeRegistryRepo) RevokeToken(context.Context, uuid.UUID) error { return registry.ErrNotFound }
func (f *fakeRegistryRepo) DeleteInstance(context.Context, uuid.UUID) error {
	return registry.ErrNotFound
}
func (f *fakeRegistryRepo) DeleteService(context.Context, uuid.UUID) error {
	return registry.ErrNotFound
}
func (f *fakeRegistryRepo) ListInstances(context.Context) ([]registry.Instance, error) {
	var out []registry.Instance
	for _, i := range f.instances {
		out = append(out, i)
	}
	return out, nil
}
func (f *fakeRegistryRepo) ListApprovedInstances(ctx context.Context) ([]registry.Instance, error) {
	return f.ListInstances(ctx)
}

type fakeServiceClient struct{}

func (fakeServiceClient) Info(context.Context, string, string) (registry.Info, error) {
	return registry.Info{}, errors.New("no network in tests")
}

func (fakeServiceClient) Validate(_ context.Context, _, _ string, settings map[string]any) ([]registry.Problem, error) {
	if settings["token"] != apiSecret {
		return []registry.Problem{{Setting: "token", Message: "The wiki refused the token."}}, nil
	}
	return nil, nil
}

type nilResolver struct{}

func (nilResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return nil, errors.New("no such host")
}

type registryHarness struct {
	srv    *Server
	repo   *fakeRegistryRepo
	logs   *bytes.Buffer
	svc    registry.Service
	events []string
}

func (h *registryHarness) ConnectorsChanged(_ context.Context, s, i []string) error {
	h.events = append(h.events, strings.Join(s, ",")+"|"+strings.Join(i, ","))
	return nil
}

func newRegistryHarness(t *testing.T) *registryHarness {
	t.Helper()
	h := &registryHarness{logs: &bytes.Buffer{}}
	log := slog.New(slog.NewJSONHandler(h.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	box, err := secrets.New(bytes.Repeat([]byte{3}, secrets.KeySize))
	if err != nil {
		t.Fatal(err)
	}
	h.svc = registry.Service{
		ID: uuid.New(), URL: "https://wiki-connector.example.com", Title: "Wiki", Kind: "wiki", Status: registry.StatusApproved,
		Capabilities: []string{"sync", "search"}, CreatedAt: time.Now(),
		SettingsSchema: map[string]any{
			"required": []any{"base_url", "token"},
			"properties": map[string]any{
				"base_url": map[string]any{"type": "string"},
				"token":    map[string]any{"type": "string", "writeOnly": true},
			},
		},
	}
	h.repo = &fakeRegistryRepo{services: map[uuid.UUID]registry.Service{h.svc.ID: h.svc}, instances: map[uuid.UUID]registry.Instance{}}
	reg := registry.New(h.repo, box, fakeServiceClient{}, nilResolver{}, h, log)
	callers := grpcserver.NewResolver(func(_ context.Context, user string) (grpcserver.Principal, error) {
		switch user {
		case "down":
			return grpcserver.Principal{}, errors.New("iam is down")
		case "teamadmin":
			return grpcserver.Principal{Teams: []grpcserver.Team{{ID: "t", Admin: true}}}, nil
		}
		return grpcserver.Principal{PlatformAdmin: user == "admin"}, nil
	}, time.Minute, log)
	h.srv = New(nil, log).WithRegistry(reg, callers)
	return h
}

func settings(t *testing.T, m map[string]any) *structpb.Struct {
	t.Helper()
	s, err := structpb.NewStruct(m)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (h *registryHarness) spec(t *testing.T, name, token string) *ingestionv1.ConnectorInstanceSpec {
	return &ingestionv1.ConnectorInstanceSpec{
		Name: name, Public: true, Sync: true,
		Settings: settings(t, map[string]any{"base_url": "https://wiki.example.com", "token": token}),
	}
}

func TestRegistryRPCsAreForPlatformAdminsOnly(t *testing.T) {
	h := newRegistryHarness(t)
	id := uuid.NewString()
	calls := map[string]func(ctx context.Context) error{
		"CreateRegistrationToken": func(ctx context.Context) error {
			_, err := h.srv.CreateRegistrationToken(ctx, &ingestionv1.CreateRegistrationTokenRequest{})
			return err
		},
		"RevokeRegistrationToken": func(ctx context.Context) error {
			_, err := h.srv.RevokeRegistrationToken(ctx, &ingestionv1.RevokeRegistrationTokenRequest{Id: id})
			return err
		},
		"ListConnectorServices": func(ctx context.Context) error {
			_, err := h.srv.ListConnectorServices(ctx, &ingestionv1.ListConnectorServicesRequest{})
			return err
		},
		"ApproveConnectorService": func(ctx context.Context) error {
			_, err := h.srv.ApproveConnectorService(ctx, &ingestionv1.ApproveConnectorServiceRequest{Id: id})
			return err
		},
		"RejectConnectorService": func(ctx context.Context) error {
			_, err := h.srv.RejectConnectorService(ctx, &ingestionv1.RejectConnectorServiceRequest{Id: id})
			return err
		},
		"RemoveConnectorService": func(ctx context.Context) error {
			_, err := h.srv.RemoveConnectorService(ctx, &ingestionv1.RemoveConnectorServiceRequest{Id: id})
			return err
		},
		"AddConnectorService": func(ctx context.Context) error {
			_, err := h.srv.AddConnectorService(ctx, &ingestionv1.AddConnectorServiceRequest{Url: "https://x.example.com"})
			return err
		},
		"ListConnectorInstances": func(ctx context.Context) error {
			_, err := h.srv.ListConnectorInstances(ctx, &ingestionv1.ListConnectorInstancesRequest{})
			return err
		},
		"CreateConnectorInstance": func(ctx context.Context) error {
			_, err := h.srv.CreateConnectorInstance(ctx, &ingestionv1.CreateConnectorInstanceRequest{ServiceId: id, Spec: h.spec(t, "a", "b")})
			return err
		},
		"UpdateConnectorInstance": func(ctx context.Context) error {
			_, err := h.srv.UpdateConnectorInstance(ctx, &ingestionv1.UpdateConnectorInstanceRequest{Id: id, Spec: h.spec(t, "a", "b")})
			return err
		},
		"DeleteConnectorInstance": func(ctx context.Context) error {
			_, err := h.srv.DeleteConnectorInstance(ctx, &ingestionv1.DeleteConnectorInstanceRequest{Id: id})
			return err
		},
		"TestConnectorInstance": func(ctx context.Context) error {
			_, err := h.srv.TestConnectorInstance(ctx, &ingestionv1.TestConnectorInstanceRequest{ServiceId: id})
			return err
		},
	}
	tests := []struct {
		name  string
		ctx   context.Context
		allow bool
		want  codes.Code
	}{
		{"a member", as(t, alice), false, codes.PermissionDenied},
		{"a team admin", as(t, "teamadmin"), false, codes.PermissionDenied},
		{"no user", t.Context(), false, codes.Unauthenticated},
		{"iam down", as(t, "down"), false, codes.Unavailable},
		{"a platform admin", as(t, "admin"), true, codes.OK},
	}
	for name, call := range calls {
		for _, tt := range tests {
			t.Run(name+"/"+tt.name, func(t *testing.T) {
				err := call(tt.ctx)
				got := status.Code(err)
				if tt.allow {
					// Past the check: whatever the call then says, it is not a refusal.
					if got == codes.PermissionDenied || got == codes.Unauthenticated || got == codes.Unavailable || got == codes.Unimplemented {
						t.Errorf("a platform admin got %v (%v)", got, err)
					}
					return
				}
				if got != tt.want {
					t.Errorf("code = %v, want %v (%v)", got, tt.want, err)
				}
			})
		}
	}
	if len(h.repo.instances) != 0 || len(h.events) != 0 {
		t.Errorf("a refused call changed something: %d instances, events %v", len(h.repo.instances), h.events)
	}
}

func TestRegistryIsUnimplementedWithoutIt(t *testing.T) {
	srv := New(nil, slog.New(slog.DiscardHandler))
	_, err := srv.ListConnectorServices(as(t, "admin"), &ingestionv1.ListConnectorServicesRequest{})
	if status.Code(err) != codes.Unimplemented {
		t.Errorf("code = %v", status.Code(err))
	}
}

func TestSecretsAppearInNoResponseLogOrEvent(t *testing.T) {
	h := newRegistryHarness(t)
	ctx := as(t, "admin")

	var responses []proto.Message
	created, err := h.srv.CreateConnectorInstance(ctx, &ingestionv1.CreateConnectorInstanceRequest{ServiceId: h.svc.ID.String(), Spec: h.spec(t, "wiki", apiSecret)})
	if err != nil {
		t.Fatal(err)
	}
	responses = append(responses, created)
	instanceID := created.GetInstance().GetId()
	if got := created.GetInstance().GetSecretKeys(); len(got) != 1 || got[0] != "token" {
		t.Errorf("secret_keys = %v", got)
	}

	updated, err := h.srv.UpdateConnectorInstance(ctx, &ingestionv1.UpdateConnectorInstanceRequest{Id: instanceID, Spec: h.spec(t, "wiki", "")})
	if err != nil {
		t.Fatal(err)
	}
	responses = append(responses, updated)
	listed, err := h.srv.ListConnectorInstances(ctx, &ingestionv1.ListConnectorInstancesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	responses = append(responses, listed)
	services, err := h.srv.ListConnectorServices(ctx, &ingestionv1.ListConnectorServicesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	responses = append(responses, services)
	tested, err := h.srv.TestConnectorInstance(ctx, &ingestionv1.TestConnectorInstanceRequest{InstanceId: instanceID, Settings: settings(t, map[string]any{"base_url": "https://x.example.com"})})
	if err != nil || !tested.GetOk() {
		t.Fatalf("test = %v, %v", tested, err)
	}
	responses = append(responses, tested)
	// A refused request does not repeat the secret either.
	_, badErr := h.srv.CreateConnectorInstance(ctx, &ingestionv1.CreateConnectorInstanceRequest{ServiceId: h.svc.ID.String(), Spec: &ingestionv1.ConnectorInstanceSpec{
		Name: "", Sync: true, Settings: settings(t, map[string]any{"token": apiSecret, "extra": apiSecret}),
	}})
	if status.Code(badErr) != codes.InvalidArgument {
		t.Fatalf("bad request: %v", badErr)
	}

	for _, r := range responses {
		if raw, _ := protojson.Marshal(r); strings.Contains(string(raw), apiSecret) {
			t.Errorf("%T contains the secret: %s", r, raw)
		}
	}
	if strings.Contains(badErr.Error(), apiSecret) {
		t.Error("an error message contains the secret")
	}
	if strings.Contains(h.logs.String(), apiSecret) {
		t.Errorf("a log line contains the secret: %s", h.logs)
	}
	for _, e := range h.events {
		if strings.Contains(e, apiSecret) {
			t.Error("an event contains the secret")
		}
	}
	if len(h.events) == 0 {
		t.Error("no connectors_changed was published")
	}
	stored := h.repo.instances[uuid.MustParse(instanceID)]
	if bytes.Contains(stored.SecretsEnc, []byte(apiSecret)) || strings.Contains(string(mustJSON(stored.Settings)), apiSecret) {
		t.Error("the secret is stored in plain text")
	}

	// The internal call is the one that carries it.
	managed, err := h.srv.ListManagedConnectors(t.Context(), &ingestionv1.ListManagedConnectorsRequest{})
	if err != nil || len(managed.GetConnectors()) != 1 {
		t.Fatalf("managed = %v, %v", managed, err)
	}
	if m := managed.GetConnectors()[0]; m.GetServiceKind() != h.svc.Kind || m.GetComplete() != h.svc.Complete {
		t.Errorf("managed service kind %q complete %v, want %q %v", m.GetServiceKind(), m.GetComplete(), h.svc.Kind, h.svc.Complete)
	}
	if got := managed.GetConnectors()[0].GetSettings().AsMap()["token"]; got != apiSecret {
		t.Errorf("managed token = %v, want the stored secret", got)
	}
}

func mustJSON(m map[string]any) []byte {
	raw, _ := structpb.NewStruct(m)
	b, _ := protojson.Marshal(raw)
	return b
}

func TestTestConnectorInstanceWithWrongSettingsNamesWhatToFixAndStoresNothing(t *testing.T) {
	h := newRegistryHarness(t)
	ctx := as(t, "admin")
	resp, err := h.srv.TestConnectorInstance(ctx, &ingestionv1.TestConnectorInstanceRequest{
		ServiceId: h.svc.ID.String(), Settings: settings(t, map[string]any{"base_url": "https://wiki.example.com", "token": "wrong"}),
	})
	if err != nil || resp.GetOk() || len(resp.GetProblems()) != 1 || resp.GetProblems()[0].GetSetting() != "token" ||
		!strings.Contains(resp.GetProblems()[0].GetMessage(), "refused") {
		t.Errorf("resp = %v, %v", resp, err)
	}
	// A missing setting is named without bothering the service.
	resp, _ = h.srv.TestConnectorInstance(ctx, &ingestionv1.TestConnectorInstanceRequest{
		ServiceId: h.svc.ID.String(), Settings: settings(t, map[string]any{"token": apiSecret}),
	})
	if resp.GetOk() || resp.GetProblems()[0].GetSetting() != "base_url" {
		t.Errorf("resp = %v", resp)
	}
	if len(h.repo.instances) != 0 || len(h.events) != 0 {
		t.Errorf("testing stored something: %d instances, events %v", len(h.repo.instances), h.events)
	}
	if _, err := h.srv.TestConnectorInstance(ctx, &ingestionv1.TestConnectorInstanceRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("no target: %v", err)
	}
}

func TestAddConnectorServiceRefusesMetadataAddresses(t *testing.T) {
	h := newRegistryHarness(t)
	for _, url := range []string{"http://169.254.169.254/latest/meta-data", "https://169.254.169.254", "https://[fe80::1]", "http://metadata.google.internal"} {
		for _, allowHTTP := range []bool{false, true} {
			_, err := h.srv.AddConnectorService(as(t, "admin"), &ingestionv1.AddConnectorServiceRequest{Url: url, AllowHttp: allowHTTP})
			if status.Code(err) != codes.InvalidArgument {
				t.Errorf("Add(%q, allow_http=%v) = %v, want INVALID_ARGUMENT", url, allowHTTP, err)
			}
		}
	}
}

func TestInvalidIDsAndValidation(t *testing.T) {
	h := newRegistryHarness(t)
	ctx := as(t, "admin")
	if _, err := h.srv.ApproveConnectorService(ctx, &ingestionv1.ApproveConnectorServiceRequest{Id: "nope"}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("bad id: %v", err)
	}
	if _, err := h.srv.RemoveConnectorService(ctx, &ingestionv1.RemoveConnectorServiceRequest{Id: uuid.NewString()}); status.Code(err) != codes.NotFound {
		t.Errorf("unknown service: %v", err)
	}
	if _, err := h.srv.CreateConnectorInstance(ctx, &ingestionv1.CreateConnectorInstanceRequest{
		ServiceId: h.svc.ID.String(), Spec: &ingestionv1.ConnectorInstanceSpec{Name: "x", Sync: true, TeamIds: []string{"not-a-team"}},
	}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("bad team: %v", err)
	}
	if _, err := h.srv.CreateRegistrationToken(ctx, &ingestionv1.CreateRegistrationTokenRequest{TtlSeconds: 5}); status.Code(err) != codes.InvalidArgument {
		t.Errorf("short ttl: %v", err)
	}
	tok, err := h.srv.CreateRegistrationToken(ctx, &ingestionv1.CreateRegistrationTokenRequest{Label: "wiki"})
	if err != nil || !strings.HasPrefix(tok.GetToken(), "kct_") || tok.GetExpireTime() == nil {
		t.Errorf("token = %v, %v", tok, err)
	}
}
