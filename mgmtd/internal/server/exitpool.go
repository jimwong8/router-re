package server

import (
	"encoding/json"
	"net/http"

	"github.com/jimwong/router-re/mgmtd/internal/exitpool"
)

const exitPoolStoreSection = "exitpool"
const exitPoolStoreKey = "config"
const exitPoolExitsKey = "exits"

func (s *Server) loadExitPool() exitpool.Config {
	cfg := exitpool.Default()
	if raw, _ := s.store.Get(exitPoolStoreSection, exitPoolStoreKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	return cfg
}

func (s *Server) saveExitPool(cfg exitpool.Config) error {
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	return s.store.Set(exitPoolStoreSection, exitPoolStoreKey, string(b))
}

func (s *Server) loadExitPoolExits() []exitpool.Exit {
	cfg := s.loadExitPool()
	var exits []exitpool.Exit
	if raw, _ := s.store.Get(exitPoolStoreSection, exitPoolExitsKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &exits)
	}
	// 合并静态出口
	for _, e := range cfg.Exits {
		exits = append(exits, e)
	}
	return exits
}

func (s *Server) saveExitPoolExits(exits []exitpool.Exit) error {
	b, err := json.Marshal(exits)
	if err != nil {
		return err
	}
	return s.store.Set(exitPoolStoreSection, exitPoolExitsKey, string(b))
}

// handleGetExitPool 返回配置 + 缓存的出口列表 + 状态。
func (s *Server) handleGetExitPool(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadExitPool()
	exits := s.loadExitPoolExits()
	// 尝试刷新（非阻塞，缓存过期才拉）
	cache := exitpool.NewCache(cfg)
	_ = cache.Refresh()
	fresh, _, lastFetch, lastErr := cache.Snapshot()
	if len(fresh) > 0 {
		exits = fresh
		_ = s.saveExitPoolExits(fresh)
	}
	v4, v6 := exitpool.FamilyCount(exits)
	writeJSON(w, 200, map[string]interface{}{
		"config":     cfg,
		"exits":      exits,
		"count":      len(exits),
		"ipv4":       v4,
		"ipv6":       v6,
		"last_fetch": lastFetch,
		"last_error": lastErr,
	})
}

// handleSetExitPool 保存配置并触发一次刷新。
func (s *Server) handleSetExitPool(w http.ResponseWriter, r *http.Request) {
	var cfg exitpool.Config
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, 400, errBody(13020, "json decode fail", err.Error()))
		return
	}
	if err := cfg.Validate(); err != nil {
		writeJSON(w, 422, errBody(13021, "exitpool config invalid", err.Error()))
		return
	}
	if err := s.saveExitPool(cfg); err != nil {
		writeJSON(w, 500, errBody(13022, "save config failed", err.Error()))
		return
	}
	// 触发刷新
	cache := exitpool.NewCache(cfg)
	err := cache.Refresh()
	exits := s.loadExitPoolExits()
	fresh, _, lastFetch, lastErr := cache.Snapshot()
	if len(fresh) > 0 {
		exits = fresh
		_ = s.saveExitPoolExits(fresh)
	}
	if err != nil && lastErr == "" {
		lastErr = err.Error()
	}
	v4, v6 := exitpool.FamilyCount(exits)
	writeJSON(w, 200, map[string]interface{}{
		"config":     cfg,
		"exits":      exits,
		"count":      len(exits),
		"ipv4":       v4,
		"ipv6":       v6,
		"last_fetch": lastFetch,
		"last_error": lastErr,
		"applied":    err == nil,
	})
}

// handleRefreshExitPool 手动刷新出口列表。
func (s *Server) handleRefreshExitPool(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadExitPool()
	cache := exitpool.NewCache(cfg)
	err := cache.Refresh()
	exits := s.loadExitPoolExits()
	fresh, _, lastFetch, lastErr := cache.Snapshot()
	if len(fresh) > 0 {
		exits = fresh
		_ = s.saveExitPoolExits(fresh)
	}
	if err != nil && lastErr == "" {
		lastErr = err.Error()
	}
	v4, v6 := exitpool.FamilyCount(exits)
	writeJSON(w, 200, map[string]interface{}{
		"exits":      exits,
		"count":      len(exits),
		"ipv4":       v4,
		"ipv6":       v6,
		"last_fetch": lastFetch,
		"last_error": lastErr,
		"applied":    err == nil,
	})
}

// handleGetExitPoolExits 仅返回出口列表。
func (s *Server) handleGetExitPoolExits(w http.ResponseWriter, r *http.Request) {
	exits := s.loadExitPoolExits()
	v4, v6 := exitpool.FamilyCount(exits)
	writeJSON(w, 200, map[string]interface{}{
		"exits": exits,
		"count": len(exits),
		"ipv4":  v4,
		"ipv6":  v6,
	})
}

// handleGetExitPoolStatus 返回健康状态。
func (s *Server) handleGetExitPoolStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadExitPool()
	exits := s.loadExitPoolExits()
	v4, v6 := exitpool.FamilyCount(exits)
	writeJSON(w, 200, map[string]interface{}{
		"enabled":    cfg.Enabled,
		"source_url": cfg.SourceURL,
		"exit_count": len(exits),
		"ipv4":       v4,
		"ipv6":       v6,
	})
}
