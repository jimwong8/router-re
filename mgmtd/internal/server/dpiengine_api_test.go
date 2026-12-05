package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/florianl/go-nfqueue/v2"
	"github.com/jimwong/router-re/mgmtd/internal/dpiengine"
)

type dpiFakeQueue struct {
	mu     sync.Mutex
	hook   nfqueue.HookFunc
	closed bool
}

func (f *dpiFakeQueue) Register(ctx context.Context, fn nfqueue.HookFunc) error {
	f.mu.Lock()
	f.hook = fn
	f.mu.Unlock()
	return nil
}
func (f *dpiFakeQueue) SetVerdict(id uint32, verdict int) error { return nil }
func (f *dpiFakeQueue) SetVerdictWithMark(id uint32, verdict, mark int) error {
	return nil
}
func (f *dpiFakeQueue) Close() error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

type dpiFakeRunner struct {
	mu     sync.Mutex
	inputs []string
	runs   []string
	fail   bool
}

func (r *dpiFakeRunner) Run(name string, args ...string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs = append(r.runs, name+" "+strings.Join(args, " "))
	if r.fail {
		return "", errors.New("nft failed")
	}
	if name == "nft" && len(args) > 0 && args[0] == "list" {
		return "table inet router_nfq { chain classify { queue num 200 bypass } }", nil
	}
	return "", nil
}
func (r *dpiFakeRunner) RunWithInput(input, name string, args ...string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inputs = append(r.inputs, input)
	if r.fail {
		return "", errors.New("nft failed")
	}
	return "", nil
}

func newDPITestServer(t *testing.T) (*Server, *dpiFakeQueue, *dpiFakeRunner) {
	t.Helper()
	// SkipAsyncReconcile：New() 默认会 `go s.reconcileDPIEngine()`，那个
	// goroutine 在 New() 返回后的任意时刻才跑，会读到 store 里上一个用例写下的
	// dpi.engine 配置，然后 Start/Stop 本用例的引擎——和下面的清理、SetOpener
	// 抢同一个对象，实测约 5% 概率让 "engine should be stopped" 假失败。
	// 关掉它，测试才能从确定状态开始。
	s := New(Config{Addr: ":0", SecretKey: []byte("0123456789abcdef0123456789abcdef"), SkipAsyncReconcile: true})
	_ = s.dpiEngine.Stop()
	fq := &dpiFakeQueue{}
	fr := &dpiFakeRunner{}
	s.aclApplier = fr
	s.dpiEngine.SetOpener(func(dpiengine.Config) (dpiengine.Queue, error) { return fq, nil })
	return s, fq, fr
}

func postDPIEngine(t *testing.T, s *Server, body string) (int, map[string]interface{}) {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/v1/dpi/engine", bytes.NewBufferString(body))
	w := httptest.NewRecorder()
	s.handleSetDPIEngine(w, req)
	var out map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestDPIEngineStatusProbesRealOpener(t *testing.T) {
	s, _, _ := newDPITestServer(t)
	req := httptest.NewRequest("GET", "/api/v1/dpi/engine/status", nil)
	w := httptest.NewRecorder()
	s.handleGetDPIEngine(w, req)
	var out map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out["kernel_available"] != true {
		t.Fatalf("probe should report kernel available, got %v", out)
	}
}

func TestDPIEngineRequiresConfirm(t *testing.T) {
	s, _, _ := newDPITestServer(t)
	code, out := postDPIEngine(t, s, `{"enabled":true}`)
	if code != 422 || out["code"] != "10602" {
		t.Fatalf("want 422/10602, got %d %v", code, out)
	}
}

func TestDPIEngineEnableAppliesQueueThenDisableRemoves(t *testing.T) {
	s, fq, fr := newDPITestServer(t)
	code, out := postDPIEngine(t, s, `{"enabled":true,"queue_num":210,"confirm":true}`)
	if code != 200 || out["applied"] != true {
		t.Fatalf("enable failed: %d %v", code, out)
	}
	if !s.dpiEngine.Status().Running {
		t.Fatal("engine should be running")
	}
	fr.mu.Lock()
	joined := strings.Join(fr.inputs, "\n")
	fr.mu.Unlock()
	if !strings.Contains(joined, "queue num 210 bypass") {
		t.Fatalf("nft rule missing queue/bypass: %s", joined)
	}
	raw, _ := s.store.Get("dpi", dpiEngineStoreKey)
	if !strings.Contains(raw, `"enabled":true`) {
		t.Fatalf("config not persisted: %s", raw)
	}

	code, out = postDPIEngine(t, s, `{"enabled":false,"queue_num":210,"confirm":true}`)
	if code != 200 || out["applied"] != true {
		t.Fatalf("disable failed: %d %v", code, out)
	}
	if s.dpiEngine.Status().Running {
		t.Fatal("engine should be stopped")
	}
	if !fq.closed {
		t.Fatal("queue should be closed")
	}
}

func TestDPIEngineKernelUnavailableRejected(t *testing.T) {
	s, _, _ := newDPITestServer(t)
	s.dpiEngine.SetOpener(func(dpiengine.Config) (dpiengine.Queue, error) {
		return nil, errors.New("no module")
	})
	code, out := postDPIEngine(t, s, `{"enabled":true,"confirm":true}`)
	if code != 422 || out["code"] != "10607" {
		t.Fatalf("want 422/10607, got %d %v", code, out)
	}
	if s.dpiEngine.Status().Running {
		t.Fatal("engine must not run when kernel unavailable")
	}
}
