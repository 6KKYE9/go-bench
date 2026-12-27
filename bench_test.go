package main

import (
	"bytes"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// trueCmd 返回一条能立刻成功退出的命令。
func trueCmd() string {
	if runtime.GOOS == "windows" {
		return "cmd.exe /c exit 0"
	}
	return "true"
}

// falseCmd 返回一条会以非 0 退出码结束的命令。
func falseCmd() string {
	if runtime.GOOS == "windows" {
		return "cmd.exe /c exit 1"
	}
	return "false"
}

func TestRunnerCollectsAllRuns(t *testing.T) {
	r := &Runner{Command: trueCmd(), Runs: 3, Warmup: 0, Out: io.Discard}
	res, err := r.Run()
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Durs) != 3 {
		t.Errorf("应该有 3 轮记录，得到 %d", len(res.Durs))
	}
	if res.Stats.N != 3 {
		t.Errorf("统计的 N = %d，想要 3", res.Stats.N)
	}
}

// 预热轮不能计入统计，否则第一次的冷启动开销会污染平均值。
func TestRunnerWarmupNotCounted(t *testing.T) {
	r := &Runner{Command: trueCmd(), Runs: 2, Warmup: 3, Out: io.Discard}
	res, err := r.Run()
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Durs) != 2 {
		t.Errorf("预热轮不该计入，应该只有 2 条记录，得到 %d", len(res.Durs))
	}
}

// 退出码非 0 不该中断整轮测量——那仍然是一次有效的计时。
func TestRunnerCountsFailuresButContinues(t *testing.T) {
	r := &Runner{Command: falseCmd(), Runs: 3, Warmup: 0, Out: io.Discard}
	res, err := r.Run()
	if err != nil {
		t.Fatalf("退出码非 0 不该让整个测量失败: %v", err)
	}
	if len(res.Durs) != 3 {
		t.Errorf("应该跑满 3 轮，得到 %d", len(res.Durs))
	}
	if res.Failures != 3 {
		t.Errorf("应该记录 3 次失败，得到 %d", res.Failures)
	}
}

// 命令根本不存在时要报错，不能默默返回一堆 0。
func TestRunnerErrorsOnMissingCommand(t *testing.T) {
	r := &Runner{
		Command: "这个命令肯定不存在-zxcvbnm", Runs: 1, Warmup: 0, Out: io.Discard,
	}
	if _, err := r.Run(); err == nil {
		t.Error("命令不存在应该报错")
	}
}

func TestRunnerRejectsZeroRuns(t *testing.T) {
	r := &Runner{Command: trueCmd(), Runs: 0, Out: io.Discard}
	if _, err := r.Run(); err == nil {
		t.Error("轮数为 0 应该报错")
	}
}

// 默认要把子进程输出丢掉，否则跑几百轮屏幕就刷屏了，看不见统计结果。
func TestRunnerDiscardsOutputByDefault(t *testing.T) {
	var buf bytes.Buffer
	cmd := "cmd.exe /c echo 这行不该出现"
	if runtime.GOOS != "windows" {
		cmd = "echo 这行不该出现"
	}
	r := &Runner{Command: cmd, Runs: 1, Warmup: 0, ShowOutput: false, Out: &buf}
	if _, err := r.Run(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "这行不该出现") {
		t.Errorf("默认不该显示子进程输出，实际: %s", buf.String())
	}
}

func TestRunnerShowsOutputWhenAsked(t *testing.T) {
	var buf bytes.Buffer
	// 用纯 ASCII 文本：中文 Windows 的 cmd.exe 默认按 GBK 输出，
	// 直接拿中文去比对会因编码不同而误报失败。
	cmd := "cmd.exe /c echo visible-output"
	if runtime.GOOS != "windows" {
		cmd = "echo visible-output"
	}
	r := &Runner{Command: cmd, Runs: 1, Warmup: 0, ShowOutput: true, Out: &buf}
	if _, err := r.Run(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "visible-output") {
		t.Errorf("-show 时应该显示输出，实际: %s", buf.String())
	}
}

// 超时的那一轮算"跑了但没成功"，不能让整轮测量崩掉。
func TestRunnerTimeoutDoesNotAbort(t *testing.T) {
	if testing.Short() {
		t.Skip("这个用例要真的等一会儿")
	}
	cmd := "cmd.exe /c ping -n 5 127.0.0.1"
	if runtime.GOOS != "windows" {
		cmd = "sleep 5"
	}
	r := &Runner{
		Command: cmd, Runs: 2, Warmup: 0,
		Timeout: 100 * time.Millisecond, Out: io.Discard,
	}
	res, err := r.Run()
	if err != nil {
		t.Fatalf("超时不该让整个测量失败: %v", err)
	}
	if len(res.Durs) != 2 {
		t.Errorf("应该跑满 2 轮，得到 %d", len(res.Durs))
	}
	// 每轮都该在超时附近就被砍掉，不会真跑满 5 秒
	if res.Stats.Max > 3*time.Second {
		t.Errorf("超时没生效，最慢一轮跑了 %v", res.Stats.Max)
	}
}

func TestRunnerShellMode(t *testing.T) {
	// 管道只有在 shell 模式下才有意义
	cmd := "echo hi | findstr hi"
	if runtime.GOOS != "windows" {
		cmd = "echo hi | grep hi"
	}
	r := &Runner{Command: cmd, Runs: 1, Warmup: 0, Shell: true, Out: io.Discard}
	res, err := r.Run()
	if err != nil {
		t.Fatalf("shell 模式应该能跑带管道的命令: %v", err)
	}
	if res.Failures > 0 {
		t.Errorf("管道命令应该成功，失败了 %d 次", res.Failures)
	}
}

func TestRunCLIBasic(t *testing.T) {
	var buf bytes.Buffer
	err := run([]string{"-n", "2", "-warmup", "0", trueCmd()}, &buf)
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"中位数", "最快", "共 2 轮"} {
		if !strings.Contains(out, want) {
			t.Errorf("输出里应该有 %q，实际:\n%s", want, out)
		}
	}
}

func TestRunCLINoCommand(t *testing.T) {
	var buf bytes.Buffer
	if err := run(nil, &buf); err == nil {
		t.Error("不给命令应该报错")
	}
}

func TestRunCLIRejectsBadFlags(t *testing.T) {
	cases := [][]string{
		{"-n", "0", trueCmd()},
		{"-n", "-5", trueCmd()},
		{"-warmup", "-1", trueCmd()},
		{"   "}, // 空命令
	}
	for _, args := range cases {
		var buf bytes.Buffer
		if err := run(args, &buf); err == nil {
			t.Errorf("参数 %v 应该报错", args)
		}
	}
}

func TestRunCLICompareTwo(t *testing.T) {
	var buf bytes.Buffer
	err := run([]string{"-n", "2", "-warmup", "0", trueCmd(), trueCmd()}, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "对比") {
		t.Errorf("传两条命令应该出对比，实际:\n%s", buf.String())
	}
}

func TestRunCLIEachFlag(t *testing.T) {
	var buf bytes.Buffer
	err := run([]string{"-n", "3", "-warmup", "0", "-each", trueCmd()}, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "每轮") {
		t.Errorf("-each 应该列出每轮耗时，实际:\n%s", buf.String())
	}
}

// 有轮次失败时必须显眼提示，否则用户会拿着"某个报错程序秒退"的时间当性能数据。
func TestRunCLIWarnsOnFailures(t *testing.T) {
	var buf bytes.Buffer
	err := run([]string{"-n", "2", "-warmup", "0", falseCmd()}, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "退出码非 0") {
		t.Errorf("应该提示有轮次失败，实际:\n%s", buf.String())
	}
}

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}
