package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// Runner 负责反复跑一条命令并记录耗时。
type Runner struct {
	Command string
	Runs    int
	Warmup  int
	Timeout time.Duration
	Shell   bool // 用系统 shell 跑（支持管道、重定向这些）
	// ShowOutput 为 false 时把子进程的输出丢掉，
	// 否则几百轮下来屏幕全是刷屏，看不到统计结果。
	ShowOutput bool
	Out        io.Writer
}

// Result 是一次完整测量的结果。
type Result struct {
	Command  string
	Durs     []time.Duration // 按执行顺序，不是排序后的
	Stats    Stats
	Failures int // 退出码非 0 的次数
}

// Run 执行测量。
func (r *Runner) Run() (*Result, error) {
	if r.Runs < 1 {
		return nil, fmt.Errorf("轮数至少是 1")
	}

	res := &Result{Command: r.Command}

	// 预热轮不计入统计。第一次跑通常明显慢：文件还没进页缓存、
	// 动态库还没加载、JIT 还没热。把它算进平均值会污染结果。
	for i := 0; i < r.Warmup; i++ {
		if _, _, err := r.once(); err != nil {
			return nil, fmt.Errorf("预热第 %d 轮失败: %w", i+1, err)
		}
	}

	for i := 0; i < r.Runs; i++ {
		d, ok, err := r.once()
		if err != nil {
			return nil, fmt.Errorf("第 %d 轮失败: %w", i+1, err)
		}
		if !ok {
			res.Failures++
		}
		res.Durs = append(res.Durs, d)
	}

	res.Stats = Summarize(res.Durs)
	return res, nil
}

// once 跑一遍命令，返回耗时和是否成功退出。
// 返回的 error 只表示"根本没跑起来"（比如命令不存在），
// 命令跑了但退出码非 0 用 ok=false 表示——那仍然是一次有效的计时。
func (r *Runner) once() (time.Duration, bool, error) {
	ctx := context.Background()
	var cancel context.CancelFunc
	if r.Timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, r.Timeout)
	}

	cmd := r.build(ctx)
	if r.ShowOutput {
		cmd.Stdout = r.Out
		cmd.Stderr = r.Out
	} else {
		cmd.Stdout = io.Discard
		cmd.Stderr = io.Discard
	}

	// 计时只包住 Run。cmd 的构造、管道设置都不算进去，
	// 那些是本工具的开销，不是被测命令的。
	start := time.Now()
	err := cmd.Run()
	d := time.Since(start)
	if cancel != nil {
		cancel()
	}

	// 先判断超时：context 被砍掉时进程多半会带上一个 ExitError，
	// 必须放在 ExitError 之前甄别，否则会把它当成"正常失败的一次计时"。
	if ctx.Err() == context.DeadlineExceeded {
		return r.Timeout, false, nil
	}

	if err != nil {
		// ExitError 说明进程跑起来了但退出码非 0，这次计时仍然有效。
		if _, ok := err.(*exec.ExitError); ok {
			return d, false, nil
		}
		return d, false, err
	}
	return d, true, nil
}

// build 构造要执行的命令。
func (r *Runner) build(ctx context.Context) *exec.Cmd {
	if r.Shell {
		if runtime.GOOS == "windows" {
			// Windows 优先用 cmd.exe /C：它对管道、重定向的处理比
			// PowerShell 更"字面"，用户写的 echo a | findstr a 这类命令
			// 在 stdout 被重定向时也能稳定拿到正确的退出码。
			if cmdexe, err := exec.LookPath("cmd.exe"); err == nil {
				return exec.CommandContext(ctx, cmdexe, "/C", r.Command)
			}
			return exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-Command", r.Command)
		}
		sh := os.Getenv("SHELL")
		if sh == "" {
			sh = "/bin/sh"
		}
		return exec.CommandContext(ctx, sh, "-c", r.Command)
	}

	args := splitArgs(r.Command)
	if len(args) == 0 {
		// 交给 exec 去报"找不到命令"，比这里 panic 强。
		return exec.CommandContext(ctx, "")
	}
	return exec.CommandContext(ctx, args[0], args[1:]...)
}

// splitArgs 按空白拆命令行，支持引号。
//
// 不能简单 strings.Fields：路径里有空格是常态
// （Windows 上 "C:\Program Files\..." 遍地都是），
// 拆错了就变成两个参数，命令直接跑不起来。
func splitArgs(s string) []string {
	var out []string
	var cur []rune
	var quote rune
	started := false

	flush := func() {
		if started {
			out = append(out, string(cur))
			cur = cur[:0]
			started = false
		}
	}

	for _, c := range s {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur = append(cur, c)
			}
			started = true
		case c == '"' || c == '\'':
			quote = c
			// 空引号 "" 也是一个（空的）参数，要标记成已开始。
			started = true
		case c == ' ' || c == '\t':
			flush()
		default:
			cur = append(cur, c)
			started = true
		}
	}
	flush()
	return out
}

// Compare 比较多个测量结果，返回按中位数从快到慢排好的顺序，
// 以及每个相对最快者的倍数。
func Compare(results []*Result) []Comparison {
	if len(results) == 0 {
		return nil
	}

	out := make([]Comparison, 0, len(results))
	for _, r := range results {
		out = append(out, Comparison{Result: r})
	}
	// 按中位数排，不用平均数——平均数容易被某一轮的异常值拽偏，
	// 而基准测试里出现一两个异常值几乎是必然的。
	sortByMedian(out)

	fastest := out[0].Result.Stats.Median
	for i := range out {
		if fastest > 0 {
			out[i].Ratio = float64(out[i].Result.Stats.Median) / float64(fastest)
		} else {
			out[i].Ratio = 1
		}
	}
	return out
}

// Comparison 是比较结果里的一项。
type Comparison struct {
	Result *Result
	Ratio  float64 // 相对最快者的倍数，最快的那个是 1.0
}

func sortByMedian(cs []Comparison) {
	for i := 1; i < len(cs); i++ {
		for j := i; j > 0 && cs[j].Result.Stats.Median < cs[j-1].Result.Stats.Median; j-- {
			cs[j], cs[j-1] = cs[j-1], cs[j]
		}
	}
}
