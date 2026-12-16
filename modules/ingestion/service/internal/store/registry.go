package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/registry"
)

// Registry implements registry.Repository on top of the generated queries.
type Registry struct {
	q Querier
}

func NewRegistry(q Querier) *Registry { return &Registry{q: q} }

var _ registry.Repository = (*Registry)(nil)

const uniqueViolation = "23505"

// isUnique reports whether err is a unique violation of the named constraint.
func isUnique(err error, constraint string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == uniqueViolation && pg.ConstraintName == constraint
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return registry.ErrNotFound
	}
	return err
}

func (r *Registry) CreateToken(ctx context.Context, t registry.Token) error {
	_, err := r.q.CreateRegistrationToken(ctx, CreateRegistrationTokenParams{
		ID: t.ID, Label: t.Label, TokenHash: t.Hash, CreatedBy: t.CreatedBy, ExpiresAt: timestamptz(t.ExpiresAt),
	})
	return err
}

func (r *Registry) RevokeToken(ctx context.Context, id uuid.UUID) error {
	_, err := r.q.RevokeRegistrationToken(ctx, id)
	return notFound(err)
}

func (r *Registry) ConsumeToken(ctx context.Context, hash []byte) error {
	_, err := r.q.ConsumeRegistrationToken(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return registry.ErrTokenRefused
	}
	return err
}

func (r *Registry) CreateService(ctx context.Context, s registry.Service) (registry.Service, error) {
	schema, err := json.Marshal(s.SettingsSchema)
	if err != nil {
		return registry.Service{}, err
	}
	row, err := r.q.CreateConnectorService(ctx, CreateConnectorServiceParams{
		ID: s.ID, Url: s.URL, Title: s.Title, Kind: s.Kind, Description: s.Description, Version: s.Version,
		Capabilities: nonNil(s.Capabilities), Complete: s.Complete, SettingsSchema: schema,
		Status: string(s.Status), Registered: s.Registered, AllowHttp: s.AllowHTTP, SecretEnc: s.SecretEnc,
		TokenHash: s.TokenHash, CreatedBy: s.CreatedBy,
	})
	if isUnique(err, "connector_service_url_key") {
		return registry.Service{}, registry.ErrURLTaken
	}
	if err != nil {
		return registry.Service{}, err
	}
	return toService(row)
}

func (r *Registry) GetService(ctx context.Context, id uuid.UUID) (registry.Service, error) {
	row, err := r.q.GetConnectorService(ctx, id)
	if err != nil {
		return registry.Service{}, notFound(err)
	}
	return toService(row)
}

func (r *Registry) GetServiceByToken(ctx context.Context, hash []byte) (registry.Service, error) {
	row, err := r.q.GetConnectorServiceByToken(ctx, hash)
	if err != nil {
		return registry.Service{}, notFound(err)
	}
	return toService(row)
}

func (r *Registry) ListServices(ctx context.Context) ([]registry.Service, error) {
	rows, err := r.q.ListConnectorServices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]registry.Service, 0, len(rows))
	for _, row := range rows {
		s, err := toService(row)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (r *Registry) SetStatus(ctx context.Context, id uuid.UUID, status registry.Status, allowHTTP bool, secretEnc []byte) (registry.Service, error) {
	row, err := r.q.SetConnectorServiceStatus(ctx, SetConnectorServiceStatusParams{ID: id, Status: string(status), AllowHttp: allowHTTP, SecretEnc: secretEnc})
	if err != nil {
		return registry.Service{}, notFound(err)
	}
	return toService(row)
}

func (r *Registry) RecordInfo(ctx context.Context, id uuid.UUID, info registry.Info) (registry.Service, error) {
	schema, err := json.Marshal(orEmptyMap(info.Schema))
	if err != nil {
		return registry.Service{}, err
	}
	row, err := r.q.RecordConnectorServiceInfo(ctx, RecordConnectorServiceInfoParams{
		ID: id, Title: info.Title, Kind: info.Kind, Description: info.Description, Version: info.Version,
		Capabilities: nonNil(info.Capabilities), Complete: info.Complete, SettingsSchema: schema,
	})
	if err != nil {
		return registry.Service{}, notFound(err)
	}
	return toService(row)
}

func (r *Registry) DeleteService(ctx context.Context, id uuid.UUID) error {
	n, err := r.q.DeleteConnectorService(ctx, id)
	if err == nil && n == 0 {
		return registry.ErrNotFound
	}
	return err
}

func (r *Registry) CreateInstance(ctx context.Context, i registry.Instance) (registry.Instance, error) {
	settings, err := json.Marshal(orEmptyMap(i.Settings))
	if err != nil {
		return registry.Instance{}, err
	}
	row, err := r.q.CreateConnectorInstance(ctx, CreateConnectorInstanceParams{
		ID: i.ID, ServiceID: i.ServiceID, Name: i.Name, OwnerID: i.OwnerID, Public: i.Public,
		TeamIds: nonNil(i.TeamIDs), Sync: i.Sync, LiveSearch: i.LiveSearch, IntervalSeconds: i.Interval,
		Settings: settings, SecretsEnc: i.SecretsEnc, SecretKeys: nonNil(i.SecretKeys),
	})
	if isUnique(err, "connector_instance_name_key") {
		return registry.Instance{}, registry.ErrNameTaken
	}
	if err != nil {
		return registry.Instance{}, err
	}
	return toInstance(row)
}

func (r *Registry) GetInstance(ctx context.Context, id uuid.UUID) (registry.Instance, error) {
	row, err := r.q.GetConnectorInstance(ctx, id)
	if err != nil {
		return registry.Instance{}, notFound(err)
	}
	return toInstance(row)
}

func (r *Registry) ListInstances(ctx context.Context) ([]registry.Instance, error) {
	rows, err := r.q.ListConnectorInstances(ctx)
	return toInstances(rows, err)
}

func (r *Registry) ListApprovedInstances(ctx context.Context) ([]registry.Instance, error) {
	rows, err := r.q.ListInstancesOfApprovedServices(ctx)
	return toInstances(rows, err)
}

func (r *Registry) UpdateInstance(ctx context.Context, i registry.Instance) (registry.Instance, error) {
	settings, err := json.Marshal(orEmptyMap(i.Settings))
	if err != nil {
		return registry.Instance{}, err
	}
	row, err := r.q.UpdateConnectorInstance(ctx, UpdateConnectorInstanceParams{
		ID: i.ID, Name: i.Name, Public: i.Public, TeamIds: nonNil(i.TeamIDs), Sync: i.Sync, LiveSearch: i.LiveSearch,
		IntervalSeconds: i.Interval, Settings: settings, SecretsEnc: i.SecretsEnc, SecretKeys: nonNil(i.SecretKeys),
	})
	if isUnique(err, "connector_instance_name_key") {
		return registry.Instance{}, registry.ErrNameTaken
	}
	if err != nil {
		return registry.Instance{}, notFound(err)
	}
	return toInstance(row)
}

func (r *Registry) DeleteInstance(ctx context.Context, id uuid.UUID) error {
	n, err := r.q.DeleteConnectorInstance(ctx, id)
	if err == nil && n == 0 {
		return registry.ErrNotFound
	}
	return err
}

// nonNil keeps NOT NULL array columns from receiving NULL.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func orEmptyMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func toService(r IngestionConnectorService) (registry.Service, error) {
	var schema map[string]any
	if err := json.Unmarshal(r.SettingsSchema, &schema); err != nil {
		return registry.Service{}, err
	}
	return registry.Service{
		ID: r.ID, URL: r.Url, Title: r.Title, Kind: r.Kind, Description: r.Description, Version: r.Version,
		Capabilities: r.Capabilities, Complete: r.Complete, SettingsSchema: schema, Status: registry.Status(r.Status),
		Registered: r.Registered, AllowHTTP: r.AllowHttp, SecretEnc: r.SecretEnc,
		TokenHash: r.TokenHash, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt.Time, LastSeen: timeOrZero(r.LastSeenAt.Time, r.LastSeenAt.Valid),
	}, nil
}

func timeOrZero(t time.Time, valid bool) time.Time {
	if !valid {
		return time.Time{}
	}
	return t
}

func toInstance(r IngestionConnectorInstance) (registry.Instance, error) {
	var settings map[string]any
	if err := json.Unmarshal(r.Settings, &settings); err != nil {
		return registry.Instance{}, err
	}
	return registry.Instance{
		ID: r.ID, ServiceID: r.ServiceID, Name: r.Name, OwnerID: r.OwnerID, Public: r.Public, TeamIDs: r.TeamIds,
		Sync: r.Sync, LiveSearch: r.LiveSearch, Interval: r.IntervalSeconds, Settings: settings,
		SecretsEnc: r.SecretsEnc, SecretKeys: r.SecretKeys, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
	}, nil
}

func toInstances(rows []IngestionConnectorInstance, err error) ([]registry.Instance, error) {
	if err != nil {
		return nil, err
	}
	out := make([]registry.Instance, 0, len(rows))
	for _, row := range rows {
		i, err := toInstance(row)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, nil
}
