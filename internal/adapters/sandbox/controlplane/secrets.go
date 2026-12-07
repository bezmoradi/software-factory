package controlplane

import "sync"

const EgressSecret = "egress"

type Secrets interface {
	Put(key, secret string)
	Get(key string) (string, bool)
	Drop(key string)
}

func SessionSecret(box string) string { return "session/" + box }

func ReviewerSecret(run string) string { return "reviewer/" + run }

type MemorySecrets struct {
	mu   sync.Mutex
	held map[string]string
}

var _ Secrets = (*MemorySecrets)(nil)

func NewMemorySecrets() *MemorySecrets {
	return &MemorySecrets{held: map[string]string{}}
}

func (m *MemorySecrets) Put(key, secret string) {
	m.mu.Lock()
	m.held[key] = secret
	m.mu.Unlock()
}

func (m *MemorySecrets) Get(key string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.held[key]
	return s, ok
}

func (m *MemorySecrets) Drop(key string) {
	m.mu.Lock()
	delete(m.held, key)
	m.mu.Unlock()
}
