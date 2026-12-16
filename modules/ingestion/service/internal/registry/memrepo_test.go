package registry

import (
	"bytes"
	"context"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

// memRepo is an in-memory Repository with the semantics of the SQL one.
type memRepo struct {
	mu        sync.Mutex
	now       func() time.Time
	tokens    map[string]*memToken // by hash
	tokenByID map[uuid.UUID]*memToken
	services  map[uuid.UUID]Service
	instances map[uuid.UUID]Instance
}

type memToken struct {
	Token
	revoked, used bool
}

func newMemRepo(now func() time.Time) *memRepo {
	return &memRepo{now: now, tokens: map[string]*memToken{}, tokenByID: map[uuid.UUID]*memToken{},
		services: map[uuid.UUID]Service{}, instances: map[uuid.UUID]Instance{}}
}

func (m *memRepo) CreateToken(_ context.Context, t Token) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	mt := &memToken{Token: t}
	m.tokens[string(t.Hash)], m.tokenByID[t.ID] = mt, mt
	return nil
}

func (m *memRepo) RevokeToken(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tokenByID[id]
	if !ok || t.used {
		return ErrNotFound
	}
	t.revoked = true
	return nil
}

func (m *memRepo) ConsumeToken(_ context.Context, hash []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tokens[string(hash)]
	if !ok || t.used || t.revoked || !t.ExpiresAt.After(m.now()) {
		return ErrTokenRefused
	}
	t.used = true
	return nil
}

func (m *memRepo) CreateService(_ context.Context, s Service) (Service, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, o := range m.services {
		if o.URL == s.URL {
			return Service{}, ErrURLTaken
		}
	}
	s.CreatedAt = m.now()
	m.services[s.ID] = s
	return s, nil
}

func (m *memRepo) GetService(_ context.Context, id uuid.UUID) (Service, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.services[id]
	if !ok {
		return Service{}, ErrNotFound
	}
	return s, nil
}

func (m *memRepo) GetServiceByToken(_ context.Context, hash []byte) (Service, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.services {
		if len(s.TokenHash) > 0 && bytes.Equal(s.TokenHash, hash) {
			return s, nil
		}
	}
	return Service{}, ErrNotFound
}

func (m *memRepo) ListServices(context.Context) ([]Service, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Service
	for _, s := range m.services {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b Service) int { return bytes.Compare(a.ID[:], b.ID[:]) })
	return out, nil
}

func (m *memRepo) SetStatus(_ context.Context, id uuid.UUID, status Status, allowHTTP bool, secretEnc []byte) (Service, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.services[id]
	if !ok {
		return Service{}, ErrNotFound
	}
	s.Status, s.AllowHTTP = status, allowHTTP
	if secretEnc != nil {
		s.SecretEnc = secretEnc
	}
	m.services[id] = s
	return s, nil
}

func (m *memRepo) RecordInfo(_ context.Context, id uuid.UUID, info Info) (Service, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.services[id]
	if !ok {
		return Service{}, ErrNotFound
	}
	s.Title, s.Kind, s.Description, s.Version, s.Capabilities, s.Complete, s.SettingsSchema =
		info.Title, info.Kind, info.Description, info.Version, info.Capabilities, info.Complete, info.Schema
	m.services[id] = s
	return s, nil
}

func (m *memRepo) DeleteService(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.services[id]; !ok {
		return ErrNotFound
	}
	delete(m.services, id)
	for iid, i := range m.instances {
		if i.ServiceID == id {
			delete(m.instances, iid)
		}
	}
	return nil
}

func (m *memRepo) nameTaken(name string, except uuid.UUID) bool {
	for _, i := range m.instances {
		if i.Name == name && i.ID != except {
			return true
		}
	}
	return false
}

func (m *memRepo) CreateInstance(_ context.Context, i Instance) (Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.nameTaken(i.Name, uuid.Nil) {
		return Instance{}, ErrNameTaken
	}
	m.instances[i.ID] = i
	return i, nil
}

func (m *memRepo) GetInstance(_ context.Context, id uuid.UUID) (Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.instances[id]
	if !ok {
		return Instance{}, ErrNotFound
	}
	return i, nil
}

func (m *memRepo) ListInstances(context.Context) ([]Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Instance
	for _, i := range m.instances {
		out = append(out, i)
	}
	slices.SortFunc(out, func(a, b Instance) int { return bytes.Compare([]byte(a.Name), []byte(b.Name)) })
	return out, nil
}

func (m *memRepo) ListApprovedInstances(ctx context.Context) ([]Instance, error) {
	all, _ := m.ListInstances(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Instance
	for _, i := range all {
		if m.services[i.ServiceID].Status == StatusApproved {
			out = append(out, i)
		}
	}
	return out, nil
}

func (m *memRepo) UpdateInstance(_ context.Context, i Instance) (Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.instances[i.ID]; !ok {
		return Instance{}, ErrNotFound
	}
	if m.nameTaken(i.Name, i.ID) {
		return Instance{}, ErrNameTaken
	}
	m.instances[i.ID] = i
	return i, nil
}

func (m *memRepo) DeleteInstance(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.instances[id]; !ok {
		return ErrNotFound
	}
	delete(m.instances, id)
	return nil
}
