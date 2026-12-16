package registry

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/ChristophBe/knowcelium/modules/ingestion/service/internal/secrets"
)

const (
	defaultTokenTTL = 24 * time.Hour
	minTokenTTL     = time.Minute
	maxTokenTTL     = 30 * 24 * time.Hour
	defaultInterval = 3600
	minInterval     = 60
	maxNameLength   = 64
	tokenPrefix     = "kct_"
)

// Violation is one thing wrong with a request, by field.
type Violation struct{ Field, Description string }

// InvalidError is a request that cannot be carried out as given.
type InvalidError struct{ Violations []Violation }

func (e *InvalidError) Error() string {
	parts := make([]string, 0, len(e.Violations))
	for _, v := range e.Violations {
		parts = append(parts, v.Field+": "+v.Description)
	}
	return strings.Join(parts, "; ")
}

func invalid(field, format string, args ...any) *InvalidError {
	return &InvalidError{Violations: []Violation{{Field: field, Description: fmt.Sprintf(format, args...)}}}
}

// Notifier tells the connector runtime that services or instances changed. It
// carries ids only, never settings.
type Notifier interface {
	ConnectorsChanged(ctx context.Context, serviceIDs, instanceIDs []string) error
}

// Registry is the registry's use cases.
type Registry struct {
	repo     Repository
	box      *secrets.Box // nil while KNOWCEL_SECRETS_KEY is not set
	client   Client
	resolver Resolver
	notify   Notifier
	log      *slog.Logger
	now      func() time.Time
}

// New returns the registry. box may be nil, then nothing secret is stored;
// notify may be nil.
func New(repo Repository, box *secrets.Box, client Client, resolver Resolver, notify Notifier, log *slog.Logger) *Registry {
	return &Registry{repo: repo, box: box, client: client, resolver: resolver, notify: notify, log: log, now: time.Now}
}

// WithClock replaces the clock, for tests.
func (s *Registry) WithClock(now func() time.Time) *Registry { s.now = now; return s }

func (s *Registry) changed(ctx context.Context, serviceIDs, instanceIDs []string) {
	if s.notify == nil {
		return
	}
	if err := s.notify.ConnectorsChanged(ctx, serviceIDs, instanceIDs); err != nil {
		s.log.WarnContext(ctx, "publish connectors_changed", "error", err)
	}
}

// randomToken returns prefix and 32 random bytes as base64url.
func randomToken(prefix string) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(raw string) []byte {
	h := sha256.Sum256([]byte(raw))
	return h[:]
}

// CreateToken issues a registration token. The token is returned once.
func (s *Registry) CreateToken(ctx context.Context, admin, label string, ttl time.Duration) (Token, string, error) {
	if ttl == 0 {
		ttl = defaultTokenTTL
	}
	if ttl < minTokenTTL || ttl > maxTokenTTL {
		return Token{}, "", invalid("ttl_seconds", "Must be between 60 seconds and 30 days")
	}
	if len(label) > 100 {
		return Token{}, "", invalid("label", "At most 100 characters")
	}
	raw, err := randomToken(tokenPrefix)
	if err != nil {
		return Token{}, "", err
	}
	now := s.now()
	t := Token{ID: uuid.New(), Label: label, Hash: hashToken(raw), CreatedBy: admin, CreatedAt: now, ExpiresAt: now.Add(ttl)}
	if err := s.repo.CreateToken(ctx, t); err != nil {
		return Token{}, "", err
	}
	return t, raw, nil
}

func (s *Registry) RevokeToken(ctx context.Context, id uuid.UUID) error {
	return s.repo.RevokeToken(ctx, id)
}

// RegisterRequest is what a service sends to register.
type RegisterRequest struct {
	URL              string
	ContractVersions []string
	Info             Info
}

// RegisterResult is what a service gets back: its id and its status.
type RegisterResult struct {
	ServiceID uuid.UUID
	Status    Status
}

// Register adds a service that presents a valid registration token. It stays
// pending until an administrator approves it. The service describes itself in
// the request; nothing is fetched from it before it is approved, so an
// unauthenticated caller cannot make Knowcelium call an address.
func (s *Registry) Register(ctx context.Context, token string, req RegisterRequest) (RegisterResult, error) {
	url, err := ParseServiceURL(req.URL, true)
	if err != nil {
		return RegisterResult{}, invalid("url", "%s", err.Error())
	}
	if err := ValidateInfo(req.ContractVersions, req.Info); err != nil {
		return RegisterResult{}, invalid("info", "%s", err.Error())
	}
	if err := s.repo.ConsumeToken(ctx, hashToken(token)); err != nil {
		return RegisterResult{}, err
	}
	svc := newService(url, req.Info)
	// The registration token, used up for registering, stays the service's
	// credential for heartbeats.
	svc.Status, svc.Registered, svc.TokenHash = StatusPending, true, hashToken(token)
	svc, err = s.repo.CreateService(ctx, svc)
	if err != nil {
		return RegisterResult{}, err
	}
	s.log.InfoContext(ctx, "connector service registered", "service", svc.ID, "kind", svc.Kind, "url", svc.URL)
	return RegisterResult{ServiceID: svc.ID, Status: svc.Status}, nil
}

func newService(url string, info Info) Service {
	return Service{
		ID: uuid.New(), URL: url, Title: info.Title, Kind: info.Kind, Description: info.Description,
		Version: info.Version, Capabilities: info.Capabilities, Complete: info.Complete,
		SettingsSchema: orEmpty(info.Schema),
	}
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// HeartbeatRequest is what a registered service sends periodically.
type HeartbeatRequest struct {
	// Info and ContractVersions refresh what Knowcelium knows; both optional.
	Info             *Info
	ContractVersions []string
}

// HeartbeatResult is the answer to a heartbeat.
type HeartbeatResult struct {
	Status Status
	// Secret is the bearer secret for Knowcelium's calls, present while the
	// service is approved, so that a restarted service gets it again.
	Secret string
}

// Heartbeat records that a registered service is alive and tells it where it
// stands. token is the registration token the service registered with; the
// token cannot register again, but still identifies the service. A service
// that was removed is ErrBadCredentials.
func (s *Registry) Heartbeat(ctx context.Context, token string, req HeartbeatRequest) (HeartbeatResult, error) {
	svc, err := s.repo.GetServiceByToken(ctx, hashToken(token))
	if errors.Is(err, ErrNotFound) {
		return HeartbeatResult{}, ErrBadCredentials
	}
	if err != nil {
		return HeartbeatResult{}, err
	}
	if req.Info != nil && svc.Status != StatusRejected {
		if err := ValidateInfo(req.ContractVersions, *req.Info); err != nil {
			return HeartbeatResult{}, invalid("info", "%s", err.Error())
		}
		if svc, err = s.repo.RecordInfo(ctx, svc.ID, *req.Info); err != nil {
			return HeartbeatResult{}, err
		}
	}
	res := HeartbeatResult{Status: svc.Status}
	if svc.Status != StatusApproved || len(svc.SecretEnc) == 0 {
		return res, nil
	}
	secret, err := s.serviceSecret(svc)
	if err != nil {
		return HeartbeatResult{}, err
	}
	res.Secret = secret
	return res, nil
}

func serviceContext(id uuid.UUID) []byte  { return []byte("connector_service:" + id.String()) }
func instanceContext(id uuid.UUID) []byte { return []byte("connector_instance:" + id.String()) }

func (s *Registry) serviceSecret(svc Service) (string, error) {
	if len(svc.SecretEnc) == 0 {
		return "", nil
	}
	if s.box == nil {
		return "", ErrNoSecretsKey
	}
	plain, err := s.box.Decrypt(svc.SecretEnc, serviceContext(svc.ID))
	return string(plain), err
}

func (s *Registry) encryptServiceSecret(id uuid.UUID, secret string) ([]byte, error) {
	if secret == "" {
		return nil, nil
	}
	if s.box == nil {
		return nil, ErrNoSecretsKey
	}
	return s.box.Encrypt([]byte(secret), serviceContext(id))
}

func (s *Registry) ListServices(ctx context.Context) ([]Service, error) {
	return s.repo.ListServices(ctx)
}

// Add adds a service by its URL: it fetches /v1/info (with secret, when
// given) and approves the service at once.
func (s *Registry) Add(ctx context.Context, admin, rawURL, secret string, allowHTTP bool) (Service, error) {
	url, err := ParseServiceURL(rawURL, allowHTTP)
	if err != nil {
		return Service{}, invalid("url", "%s", err.Error())
	}
	if err := CheckResolved(ctx, s.resolver, url); err != nil {
		return Service{}, invalid("url", "%s", err.Error())
	}
	info, err := s.client.Info(ctx, url, secret)
	if err != nil {
		var se *ServiceError
		if errors.As(err, &se) {
			return Service{}, invalid("url", "%s", se.Message)
		}
		return Service{}, invalid("url", "%s", err.Error())
	}
	svc := newService(url, info)
	svc.Status, svc.AllowHTTP, svc.CreatedBy = StatusApproved, allowHTTP, admin
	if svc.SecretEnc, err = s.encryptServiceSecret(svc.ID, secret); err != nil {
		return Service{}, err
	}
	svc, err = s.repo.CreateService(ctx, svc)
	if err != nil {
		return Service{}, err
	}
	s.changed(ctx, []string{svc.ID.String()}, nil)
	return svc, nil
}

// Approve accepts a pending (or rejected) service and issues the secret for
// calls to it, which the service receives with its next heartbeat.
func (s *Registry) Approve(ctx context.Context, id uuid.UUID, allowHTTP bool) (Service, error) {
	svc, err := s.repo.GetService(ctx, id)
	if err != nil {
		return Service{}, err
	}
	if svc.Status == StatusApproved {
		return Service{}, ErrNotPending
	}
	if _, err := ParseServiceURL(svc.URL, allowHTTP); err != nil {
		return Service{}, invalid("allow_http", "The service URL %s", err.Error())
	}
	if err := CheckResolved(ctx, s.resolver, svc.URL); err != nil {
		return Service{}, invalid("id", "The service URL %s", err.Error())
	}
	if s.box == nil {
		return Service{}, ErrNoSecretsKey
	}
	secret, err := randomToken("kcx_")
	if err != nil {
		return Service{}, err
	}
	enc, err := s.encryptServiceSecret(svc.ID, secret)
	if err != nil {
		return Service{}, err
	}
	svc, err = s.repo.SetStatus(ctx, id, StatusApproved, allowHTTP, enc)
	if err != nil {
		return Service{}, err
	}
	s.changed(ctx, []string{id.String()}, nil)
	return svc, nil
}

// Reject refuses a pending service.
func (s *Registry) Reject(ctx context.Context, id uuid.UUID) (Service, error) {
	svc, err := s.repo.GetService(ctx, id)
	if err != nil {
		return Service{}, err
	}
	if svc.Status != StatusPending {
		return Service{}, ErrNotPending
	}
	return s.repo.SetStatus(ctx, id, StatusRejected, svc.AllowHTTP, nil)
}

// Remove forgets a service and, with it, its instances.
func (s *Registry) Remove(ctx context.Context, id uuid.UUID) error {
	instances, err := s.repo.ListInstances(ctx)
	if err != nil {
		return err
	}
	var gone []string
	for _, i := range instances {
		if i.ServiceID == id {
			gone = append(gone, i.ID.String())
		}
	}
	if err := s.repo.DeleteService(ctx, id); err != nil {
		return err
	}
	s.changed(ctx, []string{id.String()}, gone)
	return nil
}

// InstanceSpec is what an administrator sets on an instance.
type InstanceSpec struct {
	Name       string
	Public     bool
	TeamIDs    []uuid.UUID
	Sync       bool
	LiveSearch bool
	Interval   int32
	// Settings are all settings, secrets included.
	Settings map[string]any
}

func (s *Registry) approvedService(ctx context.Context, id uuid.UUID) (Service, schema, error) {
	svc, err := s.repo.GetService(ctx, id)
	if err != nil {
		return Service{}, schema{}, err
	}
	if svc.Status != StatusApproved {
		return Service{}, schema{}, ErrNotApproved
	}
	sch, err := parseSchema(svc.SettingsSchema)
	return svc, sch, err
}

// checkSpec returns the violations of spec against what svc can do and its schema.
func checkSpec(spec *InstanceSpec, svc Service, sch schema) []Violation {
	var vs []Violation
	spec.Name = strings.TrimSpace(spec.Name)
	if spec.Name == "" || len(spec.Name) > maxNameLength {
		vs = append(vs, Violation{"spec.name", "Give a name of 1 to 64 characters"})
	}
	if spec.Public && len(spec.TeamIDs) > 0 {
		vs = append(vs, Violation{"spec.team_ids", "A public connector is shared with everyone, not with teams"})
	}
	if !spec.Sync && !spec.LiveSearch {
		vs = append(vs, Violation{"spec.sync", "Turn on sync or live search"})
	}
	if spec.Sync && !slices.Contains(svc.Capabilities, "sync") {
		vs = append(vs, Violation{"spec.sync", "This service cannot sync"})
	}
	if spec.LiveSearch && !slices.Contains(svc.Capabilities, "search") {
		vs = append(vs, Violation{"spec.live_search", "This service cannot search live"})
	}
	if spec.Interval == 0 {
		spec.Interval = defaultInterval
	}
	if spec.Sync && spec.Interval < minInterval {
		vs = append(vs, Violation{"spec.interval_seconds", "At least 60 seconds"})
	}
	for _, p := range sch.check(spec.Settings) {
		field := "spec.settings"
		if p.Setting != "" {
			field += "." + p.Setting
		}
		vs = append(vs, Violation{field, p.Message})
	}
	return vs
}

// seal splits settings and encrypts the secrets.
func (s *Registry) seal(id uuid.UUID, sch schema, settings map[string]any) (public map[string]any, enc []byte, keys []string, err error) {
	public, secret := sch.split(settings)
	for name, v := range secret {
		if isEmpty(v) {
			delete(secret, name)
		}
	}
	if len(secret) == 0 {
		return public, nil, []string{}, nil
	}
	if s.box == nil {
		return nil, nil, nil, ErrNoSecretsKey
	}
	raw, err := json.Marshal(secret)
	if err != nil {
		return nil, nil, nil, err
	}
	if enc, err = s.box.Encrypt(raw, instanceContext(id)); err != nil {
		return nil, nil, nil, err
	}
	for name := range secret {
		keys = append(keys, name)
	}
	slices.Sort(keys)
	return public, enc, keys, nil
}

func (s *Registry) openSecrets(i Instance) (map[string]any, error) {
	if len(i.SecretsEnc) == 0 {
		return map[string]any{}, nil
	}
	if s.box == nil {
		return nil, ErrNoSecretsKey
	}
	raw, err := s.box.Decrypt(i.SecretsEnc, instanceContext(i.ID))
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateInstance configures an instance of an approved service.
func (s *Registry) CreateInstance(ctx context.Context, admin string, serviceID uuid.UUID, spec InstanceSpec) (Instance, error) {
	svc, sch, err := s.approvedService(ctx, serviceID)
	if err != nil {
		return Instance{}, err
	}
	if vs := checkSpec(&spec, svc, sch); len(vs) > 0 {
		return Instance{}, &InvalidError{Violations: vs}
	}
	i := Instance{
		ID: uuid.New(), ServiceID: serviceID, Name: spec.Name, OwnerID: admin, Public: spec.Public,
		TeamIDs: orNoTeams(spec.TeamIDs), Sync: spec.Sync, LiveSearch: spec.LiveSearch, Interval: spec.Interval,
	}
	if i.Settings, i.SecretsEnc, i.SecretKeys, err = s.seal(i.ID, sch, spec.Settings); err != nil {
		return Instance{}, err
	}
	i, err = s.repo.CreateInstance(ctx, i)
	if err != nil {
		return Instance{}, nameTaken(err)
	}
	s.changed(ctx, nil, []string{i.ID.String()})
	return i, nil
}

func nameTaken(err error) error {
	if errors.Is(err, ErrNameTaken) {
		return invalid("spec.name", "An instance with this name already exists")
	}
	return err
}

func orNoTeams(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

// UpdateInstance changes an instance. A secret setting that is empty or
// missing keeps its stored value.
func (s *Registry) UpdateInstance(ctx context.Context, id uuid.UUID, spec InstanceSpec) (Instance, error) {
	cur, err := s.repo.GetInstance(ctx, id)
	if err != nil {
		return Instance{}, err
	}
	svc, sch, err := s.approvedService(ctx, cur.ServiceID)
	if err != nil {
		return Instance{}, err
	}
	if spec.Settings, err = s.withStoredSecrets(cur, sch, spec.Settings); err != nil {
		return Instance{}, err
	}
	if vs := checkSpec(&spec, svc, sch); len(vs) > 0 {
		return Instance{}, &InvalidError{Violations: vs}
	}
	cur.Name, cur.Public, cur.TeamIDs, cur.Sync, cur.LiveSearch, cur.Interval =
		spec.Name, spec.Public, orNoTeams(spec.TeamIDs), spec.Sync, spec.LiveSearch, spec.Interval
	if cur.Settings, cur.SecretsEnc, cur.SecretKeys, err = s.seal(cur.ID, sch, spec.Settings); err != nil {
		return Instance{}, err
	}
	cur, err = s.repo.UpdateInstance(ctx, cur)
	if err != nil {
		return Instance{}, nameTaken(err)
	}
	s.changed(ctx, nil, []string{cur.ID.String()})
	return cur, nil
}

// withStoredSecrets fills the secret settings left out or empty in settings
// with the ones stored in cur.
func (s *Registry) withStoredSecrets(cur Instance, sch schema, settings map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(settings))
	for k, v := range settings {
		out[k] = v
	}
	if len(cur.SecretKeys) == 0 {
		return out, nil
	}
	stored, err := s.openSecrets(cur)
	if err != nil {
		return nil, err
	}
	for _, name := range sch.secretNames() {
		if isEmpty(out[name]) {
			if v, ok := stored[name]; ok {
				out[name] = v
			}
		}
	}
	return out, nil
}

func (s *Registry) DeleteInstance(ctx context.Context, id uuid.UUID) error {
	if err := s.repo.DeleteInstance(ctx, id); err != nil {
		return err
	}
	s.changed(ctx, nil, []string{id.String()})
	return nil
}

func (s *Registry) ListInstances(ctx context.Context) ([]Instance, error) {
	return s.repo.ListInstances(ctx)
}

// Test asks the service whether settings are good, storing nothing. With
// instanceID, secrets left out are taken from that instance. A refusal comes
// back as problems naming what to fix; the error is only for failures of
// Knowcelium itself.
func (s *Registry) Test(ctx context.Context, serviceID, instanceID uuid.UUID, settings map[string]any) ([]Problem, error) {
	var cur Instance
	if instanceID != uuid.Nil {
		var err error
		if cur, err = s.repo.GetInstance(ctx, instanceID); err != nil {
			return nil, err
		}
		serviceID = cur.ServiceID
	}
	svc, sch, err := s.approvedService(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	if instanceID != uuid.Nil {
		if settings, err = s.withStoredSecrets(cur, sch, settings); err != nil {
			return nil, err
		}
	}
	if problems := sch.check(settings); len(problems) > 0 {
		return problems, nil
	}
	if _, err := ParseServiceURL(svc.URL, svc.AllowHTTP); err != nil {
		return []Problem{{Message: "The service URL " + err.Error() + "."}}, nil
	}
	secret, err := s.serviceSecret(svc)
	if err != nil {
		return nil, err
	}
	problems, err := s.client.Validate(ctx, svc.URL, secret, settings)
	if err != nil {
		var se *ServiceError
		if errors.As(err, &se) {
			return []Problem{{Message: se.Message + ". Check that the service is running and that its secret is the one it was approved with."}}, nil
		}
		return nil, err
	}
	return problems, nil
}

// Managed is an instance with what the connector runtime needs to call it.
type Managed struct {
	Instance      Instance
	Service       Service
	ServiceSecret string
	// Settings include the secrets.
	Settings map[string]any
}

// Managed returns the instances of approved services with decrypted secrets.
// Only the internal ListManagedConnectors calls it.
func (s *Registry) Managed(ctx context.Context) ([]Managed, error) {
	instances, err := s.repo.ListApprovedInstances(ctx)
	if err != nil {
		return nil, err
	}
	services, err := s.repo.ListServices(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[uuid.UUID]Service{}
	for _, svc := range services {
		byID[svc.ID] = svc
	}
	out := make([]Managed, 0, len(instances))
	for _, i := range instances {
		svc := byID[i.ServiceID]
		secret, err := s.serviceSecret(svc)
		if err != nil {
			return nil, err
		}
		stored, err := s.openSecrets(i)
		if err != nil {
			return nil, err
		}
		settings := make(map[string]any, len(i.Settings)+len(stored))
		for k, v := range i.Settings {
			settings[k] = v
		}
		for k, v := range stored {
			settings[k] = v
		}
		out = append(out, Managed{Instance: i, Service: svc, ServiceSecret: secret, Settings: settings})
	}
	return out, nil
}
