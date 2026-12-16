// Package registry keeps the connector services Knowcelium knows (registered
// by themselves or added by an administrator), the registration tokens that
// let them register, and the instances administrators configure on them. The
// secrets of services and instances are stored encrypted (package secrets) and
// leave the package only through Managed.
package registry

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Status is where a service is in its registration.
type Status string

const (
	StatusPending  Status = "pending"
	StatusApproved Status = "approved"
	StatusRejected Status = "rejected"
)

var (
	ErrNotFound = errors.New("not found")
	// ErrTokenRefused means a registration token is unknown, expired, revoked
	// or used. It does not say which, so a guess learns nothing.
	ErrTokenRefused = errors.New("the registration token is invalid, expired, revoked or already used")
	// ErrBadCredentials means a service's heartbeat token is unknown.
	ErrBadCredentials = errors.New("unknown service token")
	ErrURLTaken       = errors.New("a service with this URL is already known")
	ErrNameTaken      = errors.New("an instance with this name already exists")
	// ErrNotPending means the service was already approved or rejected.
	ErrNotPending = errors.New("the service is not pending")
	// ErrNotApproved means the service must be approved before it is used.
	ErrNotApproved = errors.New("the service is not approved")
	// ErrNoSecretsKey means a secret has to be stored while KNOWCEL_SECRETS_KEY is not set.
	ErrNoSecretsKey = errors.New("KNOWCEL_SECRETS_KEY is not set, so secrets cannot be stored")
)

// Token is a registration token; the secret itself is never stored.
type Token struct {
	ID        uuid.UUID
	Label     string
	Hash      []byte
	CreatedBy string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// Service is a connector service.
type Service struct {
	ID             uuid.UUID
	URL            string
	Title          string
	Kind           string
	Description    string
	Version        string
	Capabilities   []string
	Complete       bool
	SettingsSchema map[string]any
	Status         Status
	Registered     bool
	AllowHTTP      bool
	SecretEnc      []byte // for calls to the service; nil when it takes none
	TokenHash      []byte // of the registration token; registered services only
	CreatedBy      string
	CreatedAt      time.Time
	LastSeen       time.Time
}

// Info is what a service says about itself (the contract's /v1/info).
type Info struct {
	Title        string
	Kind         string
	Description  string
	Version      string
	Capabilities []string
	Complete     bool
	Schema       map[string]any
}

// Instance is a configured use of a service. Its secret settings are in
// SecretsEnc only.
type Instance struct {
	ID         uuid.UUID
	ServiceID  uuid.UUID
	Name       string
	OwnerID    string
	Public     bool
	TeamIDs    []uuid.UUID
	Sync       bool
	LiveSearch bool
	Interval   int32 // seconds
	Settings   map[string]any
	SecretsEnc []byte
	// SecretKeys name the secret settings that have a value.
	SecretKeys []string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Repository stores the registry.
type Repository interface {
	CreateToken(ctx context.Context, t Token) error
	// RevokeToken fails with ErrNotFound for an unknown or used token.
	RevokeToken(ctx context.Context, id uuid.UUID) error
	// ConsumeToken marks the token with this hash used if it is valid, else
	// fails with ErrTokenRefused. It is atomic: a token is consumed once.
	ConsumeToken(ctx context.Context, hash []byte) error

	// CreateService fails with ErrURLTaken.
	CreateService(ctx context.Context, s Service) (Service, error)
	GetService(ctx context.Context, id uuid.UUID) (Service, error)
	GetServiceByToken(ctx context.Context, hash []byte) (Service, error)
	ListServices(ctx context.Context) ([]Service, error)
	// SetStatus changes the status and allow_http; a non-nil secretEnc replaces
	// the secret.
	SetStatus(ctx context.Context, id uuid.UUID, status Status, allowHTTP bool, secretEnc []byte) (Service, error)
	RecordInfo(ctx context.Context, id uuid.UUID, info Info) (Service, error)
	DeleteService(ctx context.Context, id uuid.UUID) error

	// CreateInstance fails with ErrNameTaken.
	CreateInstance(ctx context.Context, i Instance) (Instance, error)
	GetInstance(ctx context.Context, id uuid.UUID) (Instance, error)
	ListInstances(ctx context.Context) ([]Instance, error)
	// ListApprovedInstances are the instances of approved services.
	ListApprovedInstances(ctx context.Context) ([]Instance, error)
	// UpdateInstance fails with ErrNotFound or ErrNameTaken.
	UpdateInstance(ctx context.Context, i Instance) (Instance, error)
	DeleteInstance(ctx context.Context, id uuid.UUID) error
}
