// Package diagreport 收集并渲染路由器诊断报告。
package diagreport

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/jimwong/router-re/mgmtd/internal/execx"
)

const (
	// defaultCmdTimeout 是单条诊断命令的超时上限。一条命令卡住（例如 nft
	// 在内核锁上等）只应让那一节显示超时错误，不能拖死整份报告。
	defaultCmdTimeout = 3 * time.Second
	// defaultMaxConcurrency 限制同时 fork 的子进程数。这些是外部命令，
	// 不按 goroutine 那样便宜——开太多会打爆路由器设备。
	defaultMaxConcurrency = 8
)

// errCmdTimeout 是命令超时时写进 Section.Errors 的错误。
var errCmdTimeout = errors.New("command timed out")

// Section 是诊断报告的一个章节。
type Section struct {
	Name   string   `json:"name"`
	Title  string   `json:"title"`
	OK     bool     `json:"ok"`
	Items  []string `json:"items"`
	Errors []string `json:"errors"`
}

// Summary 是报告的汇总。
type Summary struct {
	Total  int `json:"total"`
	Failed int `json:"failed"`
}

// Report 是完整诊断报告。
type Report struct {
	GeneratedAt int64     `json:"generated_at"`
	Hostname    string    `json:"hostname"`
	Sections    []Section `json:"sections"`
	Summary     Summary   `json:"summary"`
}

// titleFor maps a command name to a human-readable Chinese title.
func titleFor(name string) string {
	switch name {
	case "interfaces":
		return "网络接口"
	case "routes":
		return "路由表"
	case "neighbors":
		return "邻居表"
	case "nft":
		return "nftables 规则集"
	case "disk":
		return "磁盘使用"
	case "memory":
		return "内存使用"
	case "loadavg":
		return "系统负载"
	case "failed_units":
		return "失败的服务单元"
	default:
		return name
	}
}

// Collect 收集各类诊断信息。
//
// commands 是 name -> 命令参数 的映射，按名称排序后并发执行并收集输出行。
// 任何一条失败都要记在 Section.Errors 里，但不能让整份报告失败——
// 诊断报告的价值恰恰在于"某条命令跑不动"这件事本身。
//
// 并发语义：
//   - 最多 defaultMaxConcurrency 条命令同时执行，避免 fork 风暴打爆设备；
//   - 每条命令有独立超时，超时只让该节报错，不影响其它命令；
//   - Sections 仍然按 names 的排序顺序组装，与串行版本逐字节一致。
func Collect(hostname string, now int64, runner execx.Runner, commands map[string][]string) Report {
	r := Report{
		GeneratedAt: now,
		Hostname:    hostname,
		Sections:    []Section{},
	}
	// 稳定顺序：按名称排序
	names := make([]string, 0, len(commands))
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)

	// 预先按 names 的位置分配结果槽位。每个 goroutine 只写自己的
	// results[i]，互不重叠，因此无需加锁；主 goroutine 在 Wait 之后
	// 才读取，errgroup.Wait 提供 happens-before。
	results := make([]Section, len(names))
	done := make([]bool, len(names))

	g, _ := errgroup.WithContext(context.Background())
	sem := make(chan struct{}, defaultMaxConcurrency)
	for i, name := range names {
		i := i
		args := commands[name]
		sec := Section{
			Name:   name,
			Title:  titleFor(name),
			Items:  []string{},
			Errors: []string{},
		}
		if len(args) == 0 {
			sec.OK = false
			sec.Errors = append(sec.Errors, "empty command")
			results[i] = sec
			done[i] = true
			continue
		}
		g.Go(func() error {
			sem <- struct{}{}
			// release 必须恰好调用一次：正常完成或超时（由 runWithTimeout
			// 通知）各一次。超时后不再等那条卡住的命令，立即归还槽位，
			// 这样并发上限不会被拖死的外部进程慢慢撑破。
			released := false
			release := func() {
				if !released {
					released = true
					<-sem
				}
			}
			out, err := runWithTimeout(runner, args, release)
			release()
			if err != nil {
				sec.OK = false
				sec.Errors = append(sec.Errors, err.Error())
			} else {
				sec.OK = true
				for _, line := range strings.Split(out, "\n") {
					line = strings.TrimRight(line, "\r")
					if strings.TrimSpace(line) == "" {
						continue
					}
					sec.Items = append(sec.Items, line)
				}
			}
			results[i] = sec
			done[i] = true
			// 单条失败不能取消整份报告，永远返回 nil。
			return nil
		})
	}
	// 各 goroutine 永不返回错误，Wait 只用于等待全部完成。
	_ = g.Wait()

	failed := 0
	for i := range names {
		if !done[i] {
			// 理论上不会发生（goroutine 一定写 results），留作防御：
			// 宁可显示失败也不静默丢一节。
			results[i] = Section{
				Name:   names[i],
				Title:  titleFor(names[i]),
				Items:  []string{},
				Errors: []string{"not executed"},
			}
		}
		if !results[i].OK {
			failed++
		}
		r.Sections = append(r.Sections, results[i])
	}
	r.Summary = Summary{Total: len(r.Sections), Failed: failed}
	return r
}

// runWithTimeout 在独立 goroutine 里跑一条命令，超过 defaultCmdTimeout 就放弃等待。
//
// execx.Runner 没有 context 形参，命令一旦卡住无法被杀掉，所以这里用
// select + 缓冲 channel：超时后 goroutine 仍会把结果写进 buffered channel
// 才退出，不会泄漏或阻塞。onTimeout（可为 nil）在超时分支里被调用一次，
// 供调用方及时释放并发槽位。返回的文字在两种情况下与原串行实现一致：
// 成功时返回原始输出，失败时返回同一个 err.Error()。
func runWithTimeout(runner execx.Runner, args []string, onTimeout func()) (string, error) {
	type result struct {
		out string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		out, err := runner.Run(args[0], args[1:]...)
		ch <- result{out: out, err: err}
	}()
	timer := time.NewTimer(defaultCmdTimeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		return res.out, res.err
	case <-timer.C:
		if onTimeout != nil {
			onTimeout()
		}
		return "", fmt.Errorf("%s: %w after %s", args[0], errCmdTimeout, defaultCmdTimeout)
	}
}

// DefaultCommands 返回默认要跑的命令清单的 Section 骨架（Name+Title，Items 待填）。
func DefaultCommands() []Section {
	names := []string{"interfaces", "routes", "neighbors", "nft", "disk", "memory", "loadavg", "failed_units"}
	out := make([]Section, 0, len(names))
	for _, n := range names {
		out = append(out, Section{Name: n, Title: titleFor(n), Items: []string{}, Errors: []string{}})
	}
	return out
}

// RenderText 把报告渲染成人类可读的纯文本。
func RenderText(r Report) string {
	var b strings.Builder
	ts := time.Unix(r.GeneratedAt, 0).Format("2006-01-02 15:04:05")
	fmt.Fprintf(&b, "Router-RE 诊断报告  %s\n", ts)
	fmt.Fprintf(&b, "Host: %s\n", r.Hostname)
	fmt.Fprintf(&b, "================================================\n")
	for _, s := range r.Sections {
		mark := "[OK]"
		if !s.OK {
			mark = "[FAIL]"
		}
		fmt.Fprintf(&b, "%s %s (%s)\n", mark, s.Title, s.Name)
		if s.OK {
			for _, it := range s.Items {
				fmt.Fprintf(&b, "  %s\n", it)
			}
		} else {
			for _, e := range s.Errors {
				fmt.Fprintf(&b, "  错误: %s\n", e)
			}
		}
	}
	return b.String()
}
