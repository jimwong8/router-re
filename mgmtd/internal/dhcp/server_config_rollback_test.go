package dhcp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

// rollbackRunner 用于 Apply 的回滚测试：可让 restart 失败，并可在失败时对
// confPath 动手脚来模拟"回滚也失败"。
type rollbackRunner struct {
	calls    [][]string
	fail     bool
	onFail   func()
	fired    bool
	failText string
}

func (f *rollbackRunner) Run(name string, args ...string) (string, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	if f.fail {
		if f.onFail != nil && !f.fired {
			f.fired = true
			f.onFail()
		}
		msg := f.failText
		if msg == "" {
			msg = "boom-restart"
		}
		return "", errors.New(msg)
	}
	return "", nil
}

func (f *rollbackRunner) RunWithInput(input, name string, args ...string) (string, error) {
	return f.Run(name, args...)
}

var _ execx.Runner = (*rollbackRunner)(nil)

func rollbackTestConfig() ServerConfig {
	return ServerConfig{DHCPConfig: DHCPConfig{
		Interface:  "lan",
		RangeStart: "192.168.1.100",
		RangeEnd:   "192.168.1.200",
		Netmask:    "255.255.255.0",
		Gateway:    "192.168.1.1",
		LeaseTime:  "12h",
		DNS:        []string{"223.5.5.5"},
	}}
}

// A: 旧 conf 存在 + 重启失败 → 内容字节级回到旧值。
func TestApplyRestoresOldConfOnRestartFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router-re.conf")
	old := []byte("# old conf\ninterface=lan\ndhcp-range=192.168.1.10,192.168.1.20,12h\n")
	if err := os.WriteFile(path, old, 0644); err != nil {
		t.Fatal(err)
	}

	r := &rollbackRunner{fail: true}
	if err := Apply(r, rollbackTestConfig(), path); err == nil {
		t.Fatal("Apply must return the restart error")
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("conf must still exist after rollback: %v", err)
	}
	if string(got) != string(old) {
		t.Fatalf("conf not rolled back byte-for-byte:\n got: %q\nwant: %q", got, old)
	}
}

// B: 无旧 conf + 重启失败 → confPath 不存在。
func TestApplyRemovesNewConfOnRestartFailureWithoutOld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router-re.conf")

	r := &rollbackRunner{fail: true}
	if err := Apply(r, rollbackTestConfig(), path); err == nil {
		t.Fatal("Apply must return the restart error")
	}

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("conf must be removed, stat err = %v", err)
	}
}

// C: 重启成功 → conf 内容 == RenderDnsmasq()。
func TestApplyWritesRenderedConfOnRestartSuccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router-re.conf")
	cfg := rollbackTestConfig()

	r := &rollbackRunner{}
	if err := Apply(r, cfg, path); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := cfg.RenderDnsmasq(); string(got) != want {
		t.Fatalf("conf mismatch:\n got: %q\nwant: %q", got, want)
	}
}

// D1: 重启失败时 error 文本含重启错误关键子串。
func TestApplyErrorCarriesRestartError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "router-re.conf")
	if err := os.WriteFile(path, []byte("# old\n"), 0644); err != nil {
		t.Fatal(err)
	}

	r := &rollbackRunner{fail: true, failText: "synthetic-restart-failure"}
	err := Apply(r, rollbackTestConfig(), path)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "synthetic-restart-failure") {
		t.Fatalf("error must carry the restart error, got: %v", err)
	}
}

// D2: 回滚失败（把 confPath 换成目录，任何写入/删除都会失败）→ error 含
// "conf rollback failed"。
func TestApplyReportsConfRollbackFailure(t *testing.T) {
	t.Run("hadOld", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "router-re.conf")
		if err := os.WriteFile(path, []byte("# old\n"), 0644); err != nil {
			t.Fatal(err)
		}
		r := &rollbackRunner{fail: true, onFail: func() {
			_ = os.Remove(path)
			if err := os.MkdirAll(path, 0755); err != nil {
				t.Fatalf("sabotage: %v", err)
			}
		}}
		err := Apply(r, rollbackTestConfig(), path)
		if err == nil {
			t.Fatal("expected error")
		}
		if !strings.Contains(err.Error(), "conf rollback failed") {
			t.Fatalf("error must disclose rollback failure, got: %v", err)
		}
		if !strings.Contains(err.Error(), "boom-restart") {
			t.Fatalf("error must still carry restart error, got: %v", err)
		}
	})

	t.Run("noOld", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "router-re.conf")
		r := &rollbackRunner{fail: true, onFail: func() {
			_ = os.Remove(path)
			if err := os.MkdirAll(path, 0755); err != nil {
				t.Fatalf("sabotage: %v", err)
			}
			// 目录非空，os.Remove 才会失败（空目录能被 Remove 删掉）。
			if err := os.WriteFile(filepath.Join(path, "child"), []byte("x"), 0644); err != nil {
				t.Fatalf("sabotage child: %v", err)
			}
		}}
		err := Apply(r, rollbackTestConfig(), path)
		if err == nil {
			t.Fatal("expected error")
		}
		if !strings.Contains(err.Error(), "conf rollback failed") {
			t.Fatalf("error must disclose rollback failure, got: %v", err)
		}
	})
}
