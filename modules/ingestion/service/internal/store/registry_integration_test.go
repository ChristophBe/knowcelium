//go:build integration

package store

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ChristophBe/knowcelium/modules/ingestion/migrations"
	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/registry"
	"github.com/ChristophBe/knowcelium/platform/go/postgres/pgtest"
)

func TestRegistryTokens(t *testing.T) {
	repo := NewRegistry(New(pgtest.Start(t, "ingestion", migrations.FS)))
	ctx := t.Context()
	token := func(hash string, ttl time.Duration) registry.Token {
		return registry.Token{ID: uuid.New(), Label: "x", Hash: []byte(hash), CreatedBy: "admin", ExpiresAt: time.Now().Add(ttl)}
	}
	valid, expired, revoked := token("valid", time.Hour), token("expired", -time.Minute), token("revoked", time.Hour)
	for _, tok := range []registry.Token{valid, expired, revoked} {
		if err := repo.CreateToken(ctx, tok); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.RevokeToken(ctx, revoked.ID); err != nil {
		t.Fatal(err)
	}

	if err := repo.ConsumeToken(ctx, valid.Hash); err != nil {
		t.Errorf("valid token: %v", err)
	}
	for name, hash := range map[string][]byte{"reused": valid.Hash, "expired": expired.Hash, "revoked": revoked.Hash, "unknown": []byte("unknown")} {
		if err := repo.ConsumeToken(ctx, hash); !errors.Is(err, registry.ErrTokenRefused) {
			t.Errorf("%s token: %v, want ErrTokenRefused", name, err)
		}
	}
	if err := repo.RevokeToken(ctx, valid.ID); !errors.Is(err, registry.ErrNotFound) {
		t.Errorf("revoking a used token: %v", err)
	}
	if err := repo.RevokeToken(ctx, uuid.New()); !errors.Is(err, registry.ErrNotFound) {
		t.Errorf("revoking an unknown token: %v", err)
	}
}

func TestRegistryTokenIsConsumedOnce(t *testing.T) {
	repo := NewRegistry(New(pgtest.Start(t, "ingestion", migrations.FS)))
	ctx := t.Context()
	if err := repo.CreateToken(ctx, registry.Token{ID: uuid.New(), Hash: []byte("h"), CreatedBy: "a", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 8)
	for range 8 {
		go func() { results <- repo.ConsumeToken(ctx, []byte("h")) }()
	}
	wins := 0
	for range 8 {
		if err := <-results; err == nil {
			wins++
		}
	}
	if wins != 1 {
		t.Errorf("%d concurrent registrations used one token", wins)
	}
}

func TestRegistryServicesAndInstances(t *testing.T) {
	repo := NewRegistry(New(pgtest.Start(t, "ingestion", migrations.FS)))
	ctx := t.Context()
	svc := registry.Service{
		ID: uuid.New(), URL: "https://c.example.com", Title: "Wiki", Kind: "wiki", Capabilities: []string{"sync"},
		SettingsSchema: map[string]any{"properties": map[string]any{}}, Status: registry.StatusPending, Registered: true,
		TokenHash: []byte("tok"), CreatedBy: "",
	}
	created, err := repo.CreateService(ctx, svc)
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != registry.StatusPending || created.Capabilities[0] != "sync" || created.LastSeen.IsZero() {
		t.Errorf("created = %+v", created)
	}
	dup := svc
	dup.ID, dup.TokenHash = uuid.New(), []byte("other")
	if _, err := repo.CreateService(ctx, dup); !errors.Is(err, registry.ErrURLTaken) {
		t.Errorf("same url: %v", err)
	}
	if got, err := repo.GetServiceByToken(ctx, []byte("tok")); err != nil || got.ID != svc.ID {
		t.Errorf("by token: %+v, %v", got, err)
	}
	if _, err := repo.GetServiceByToken(ctx, []byte("nope")); !errors.Is(err, registry.ErrNotFound) {
		t.Errorf("unknown token: %v", err)
	}
	approved, err := repo.SetStatus(ctx, svc.ID, registry.StatusApproved, true, []byte("enc"))
	if err != nil || approved.Status != registry.StatusApproved || !approved.AllowHTTP || string(approved.SecretEnc) != "enc" {
		t.Errorf("approved = %+v, %v", approved, err)
	}
	if _, err := repo.SetStatus(ctx, uuid.New(), registry.StatusApproved, false, nil); !errors.Is(err, registry.ErrNotFound) {
		t.Errorf("unknown service: %v", err)
	}
	// Leaving the secret out keeps it.
	if again, _ := repo.SetStatus(ctx, svc.ID, registry.StatusApproved, true, nil); string(again.SecretEnc) != "enc" {
		t.Error("a status change without a secret dropped the stored one")
	}

	inst := registry.Instance{
		ID: uuid.New(), ServiceID: svc.ID, Name: "wiki", OwnerID: "admin", Public: true, Sync: true, Interval: 3600,
		Settings: map[string]any{"base_url": "https://w"}, SecretsEnc: []byte("blob"), SecretKeys: []string{"token"},
	}
	got, err := repo.CreateInstance(ctx, inst)
	if err != nil {
		t.Fatal(err)
	}
	if got.Settings["base_url"] != "https://w" || string(got.SecretsEnc) != "blob" || got.SecretKeys[0] != "token" || len(got.TeamIDs) != 0 {
		t.Errorf("instance = %+v", got)
	}
	same := inst
	same.ID = uuid.New()
	if _, err := repo.CreateInstance(ctx, same); !errors.Is(err, registry.ErrNameTaken) {
		t.Errorf("same name: %v", err)
	}
	other := inst
	other.ID, other.Name, other.Settings, other.SecretsEnc, other.SecretKeys = uuid.New(), "other", nil, nil, nil
	if _, err := repo.CreateInstance(ctx, other); err != nil {
		t.Fatal(err)
	}
	other.Name = "wiki"
	if _, err := repo.UpdateInstance(ctx, other); !errors.Is(err, registry.ErrNameTaken) {
		t.Errorf("rename onto a taken name: %v", err)
	}
	inst.Name, inst.TeamIDs, inst.Public = "renamed", []uuid.UUID{uuid.New()}, false
	if updated, err := repo.UpdateInstance(ctx, inst); err != nil || updated.Name != "renamed" || len(updated.TeamIDs) != 1 {
		t.Errorf("updated = %+v, %v", updated, err)
	}
	if list, _ := repo.ListApprovedInstances(ctx); len(list) != 2 {
		t.Errorf("approved instances = %d", len(list))
	}
	if _, err := repo.SetStatus(ctx, svc.ID, registry.StatusRejected, false, nil); err != nil {
		t.Fatal(err)
	}
	if list, _ := repo.ListApprovedInstances(ctx); len(list) != 0 {
		t.Errorf("instances of a rejected service are listed: %d", len(list))
	}
	if err := repo.DeleteInstance(ctx, uuid.New()); !errors.Is(err, registry.ErrNotFound) {
		t.Errorf("delete unknown instance: %v", err)
	}

	// Removing the service removes its instances.
	if err := repo.DeleteService(ctx, svc.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := repo.ListInstances(ctx); len(list) != 0 {
		t.Errorf("instances survived their service: %d", len(list))
	}
	if err := repo.DeleteService(ctx, svc.ID); !errors.Is(err, registry.ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
}
