package iptv

import (
	"fmt"
	"sync"
	"time"
)

// Manager owns the relays for one configuration and swaps them atomically on
// reload. Reloading stops every relay, which drops viewers; that is deliberate
// — silently keeping a relay from the old config would leave a stream serving
// an address nobody can see in the UI any more.
type Manager struct {
	mu     sync.RWMutex
	cfg    Config
	relays map[string]*Relay
}

// NewManager builds an empty manager. Call Reload to apply a configuration.
func NewManager() *Manager {
	return &Manager{relays: make(map[string]*Relay)}
}

// Reload validates and applies cfg, replacing all relays.
func (m *Manager) Reload(cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	idle := time.Duration(cfg.IdleTimeoutSec) * time.Second
	if cfg.IdleTimeoutSec == 0 {
		idle = DefaultIdleTimeoutSec * time.Second
	}

	next := make(map[string]*Relay, len(cfg.Channels))
	for _, ch := range cfg.Channels {
		next[ch.Name] = NewRelay(ch, idle)
	}

	m.mu.Lock()
	old := m.relays
	m.relays = next
	m.cfg = cfg
	m.mu.Unlock()

	for _, r := range old {
		r.Stop()
	}
	return nil
}

// Relay returns the relay for a channel name.
func (m *Manager) Relay(name string) (*Relay, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.relays[name]
	return r, ok
}

// Config returns the active configuration.
func (m *Manager) Config() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg
}

// Stats lists every relay, including ones with no viewer.
func (m *Manager) Stats() []Stats {
	m.mu.RLock()
	relays := make([]*Relay, 0, len(m.relays))
	for _, r := range m.relays {
		relays = append(relays, r)
	}
	m.mu.RUnlock()

	out := make([]Stats, 0, len(relays))
	for _, r := range relays {
		out = append(out, r.Stats())
	}
	return out
}

// Stop tears down every relay.
func (m *Manager) Stop() {
	m.mu.Lock()
	relays := m.relays
	m.relays = make(map[string]*Relay)
	m.mu.Unlock()
	for _, r := range relays {
		r.Stop()
	}
}

// StreamPath is the URL path a player should open for a channel.
func StreamPath(name string) string {
	return "/api/v1/iptv/stream/" + name
}

// ErrUnknownChannel is returned for a name that is not in the configuration.
func ErrUnknownChannel(name string) error {
	return fmt.Errorf("unknown iptv channel %q", name)
}
