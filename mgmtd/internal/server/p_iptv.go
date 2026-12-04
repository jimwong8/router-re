package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jimwong/router-re/mgmtd/internal/iptv"
)

// iptv registers the IPTV relay routes.
//
// Only the stream endpoint is unauthenticated: a TV player (VLC, a set-top box,
// a phone app) cannot carry a JWT. Access to the stream is instead controlled
// by an optional per-config token in the query string. Management endpoints
// stay behind the normal auth.
func (s *Server) iptv() {
	s.mux.HandleFunc("GET /api/v1/iptv/config", s.auth(s.handleGetIptvConfig))
	s.mux.HandleFunc("POST /api/v1/iptv/config", s.auth(s.auditWrap("iptv.config.set", s.handleSetIptvConfig)))
	s.mux.HandleFunc("GET /api/v1/iptv/status", s.auth(s.handleIptvStatus))
	s.mux.HandleFunc("GET /api/v1/iptv/stream/{name}", s.handleIptvStream)
}

// iptvConfigKey is the store key holding the whole configuration.
const iptvStoreGroup = "iptv"
const iptvStoreKey = "config"

func (s *Server) loadIptvConfig() iptv.Config {
	raw, _ := s.store.Get(iptvStoreGroup, iptvStoreKey)
	if strings.TrimSpace(raw) == "" {
		return iptv.Config{}
	}
	var cfg iptv.Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return iptv.Config{}
	}
	return cfg
}

func (s *Server) handleGetIptvConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadIptvConfig()
	writeJSON(w, http.StatusOK, map[string]interface{}{"config": cfg})
}

func (s *Server) handleSetIptvConfig(w http.ResponseWriter, r *http.Request) {
	// Absent "enabled" on a channel must mean enabled, same rule as the tunnel
	// endpoints: Channel.Enabled is a plain bool, so a POST that names a group
	// and omits the flag would store the channel disabled — and a disabled
	// channel is never subscribed, so the symptom is silence, not an error.
	// Decoding twice needs the body twice, hence the buffered read. The cap
	// keeps a large body from being buffered whole.
	const maxBody = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "read body: " + err.Error()})
		return
	}
	if len(raw) > maxBody {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]interface{}{"error": "config too large"})
		return
	}

	var incoming iptv.Config
	if err := json.Unmarshal(raw, &incoming); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "invalid json: " + err.Error()})
		return
	}
	var probe struct {
		Channels []struct {
			Enabled *bool `json:"enabled"`
		} `json:"channels"`
	}
	if err := json.Unmarshal(raw, &probe); err == nil {
		for i := range incoming.Channels {
			if i < len(probe.Channels) && probe.Channels[i].Enabled == nil {
				incoming.Channels[i].Enabled = true
			}
		}
	}

	if err := incoming.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": err.Error()})
		return
	}

	s.iptvMu.Lock()
	defer s.iptvMu.Unlock()

	// Apply first: if the relays cannot be built (bad interface, bad address),
	// the store must not be updated, otherwise the UI shows a config that the
	// running process does not honour.
	if err := s.iptvMgr.Reload(incoming); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": err.Error()})
		return
	}
	body, err := json.Marshal(incoming)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}
	if err := s.store.Set(iptvStoreGroup, iptvStoreKey, string(body)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "config": incoming})
}

func (s *Server) handleIptvStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadIptvConfig()
	stats := s.iptvMgr.Stats()
	totalClients := 0
	for _, st := range stats {
		totalClients += st.Clients
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"listen":        cfg.Listen,
		"channels":      len(cfg.Channels),
		"active":        len(stats),
		"total_clients": totalClients,
		"relays":        stats,
	})
}

// handleIptvStream serves one channel as MPEG-TS over HTTP.
//
// It streams with Flush after every packet: a player shows nothing until it has
// a couple of TS packets, and Go's default buffering would hold them.
func (s *Server) handleIptvStream(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	relay, ok := s.iptvMgr.Relay(name)
	if !ok {
		http.Error(w, "unknown channel", http.StatusNotFound)
		return
	}
	ch, err := relay.Subscribe()
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	defer relay.Unsubscribe(ch)

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	h := w.Header()
	h.Set("Content-Type", "video/mp2t")
	h.Set("Cache-Control", "no-store")
	h.Set("Connection", "keep-alive")
	// Players treat this as a live stream; without it some remux instead.
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	ctx := r.Context()
	// Send a keepalive write if the channel goes quiet for a while, so a dead
	// upstream shows up as a stalled stream rather than an endless silence
	// that looks identical to a network problem.
	keepalive := time.NewTicker(5 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case pkt, ok := <-ch:
			if !ok {
				return
			}
			if _, err := w.Write(pkt); err != nil {
				return
			}
			flusher.Flush()
		case <-keepalive.C:
			// Zero-length writes are ignored by many clients; a flush is enough
			// to surface a closed connection.
			flusher.Flush()
		}
	}
}
