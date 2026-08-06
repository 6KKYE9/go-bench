// go-bench：给命令行程序计时，跑多轮出统计。
//
// 用 `Measure-Command` 或 `time` 只能跑一轮，而一轮的数字基本没参考价值——
// 第一次跑要加载文件、机器上还有别的进程在抢 CPU。
// 这个工具跑多轮，给出中位数和波动幅度，还能直接比较两条命令谁更快。
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("go-bench", flag.ContinueOnError)
	fs.SetOutput(out)
	var (
		runs    = fs.Int("n", 10, "跑多少轮")
		warmup  = fs.Int("warmup", 1, "预热轮数，不计入统计")
		timeout = fs.Duration("timeout", 0, "单轮超时，0 表示不限")
		shell   = fs.Bool("shell", false, "用系统 shell 执行，支持管道和重定向")
		show    = fs.Bool("show", false, "显示被测命令的输出")
		each    = fs.Bool("each", false, "列出每一轮的耗时")
	)
	fs.Usage = func() {
		fmt.Fprintln(out, `用法: go-bench [选项] <命令> [另一条命令...]

给一条或多条命令计时。传多条时会自动对比谁更快。

例子:
  go-bench "go build ./..."
  go-bench -n 20 "sort a.txt" "sort -u a.txt"
  go-bench -shell "cat big.log | grep ERROR"`)
		fmt.Fprintln(out)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}

	cmds := fs.Args()
	if len(cmds) == 0 {
		fs.Usage()
		return fmt.Errorf("请给出要测的命令")
	}
	if *runs < 1 {
		return fmt.Errorf("-n 至少是 1")
	}
	if *warmup < 0 {
		return fmt.Errorf("-warmup 不能是负数")
	}

	var results []*Result
	for _, c := range cmds {
		if strings.TrimSpace(c) == "" {
			return fmt.Errorf("命令不能是空的")
		}
		r := &Runner{
			Command: c, Runs: *runs, Warmup: *warmup,
			Timeout: *timeout, Shell: *shell, ShowOutput: *show, Out: out,
		}
		fmt.Fprintf(out, "正在测: %s\n", c)
		res, err := r.Run()
		if err != nil {
			return err
		}
		results = append(results, res)
		printResult(out, res, *each)
	}

	if len(results) > 1 {
		printCompare(out, Compare(results))
	}
	return nil
}

func printResult(out io.Writer, r *Result, each bool) {
	s := r.Stats
	fmt.Fprintf(out, "  中位数 %s   平均 %s ± %s\n",
		fmtDur(s.Median), fmtDur(s.Mean), fmtDur(s.Stddev))
	fmt.Fprintf(out, "  最快   %s   最慢 %s   p95 %s   共 %d 轮\n",
		fmtDur(s.Min), fmtDur(s.Max), fmtDur(s.P95), s.N)

	if r.Failures > 0 {
		fmt.Fprintf(out, "  注意：有 %d 轮退出码非 0，耗时可能不代表正常执行\n", r.Failures)
	}
	if s.Noisy() {
		fmt.Fprintf(out, "  注意：波动 %.0f%%，偏大。可能有别的程序在抢资源，结果参考价值有限\n",
			s.RelStddev()*100)
	}

	if each {
		fmt.Fprint(out, "  每轮: ")
		for i, d := range r.Durs {
			if i > 0 {
				fmt.Fprint(out, "  ")
			}
			fmt.Fprint(out, fmtDur(d))
		}
		fmt.Fprintln(out)
	}
	fmt.Fprintln(out)
}

func printCompare(out io.Writer, cs []Comparison) {
	fmt.Fprintln(out, "对比（按中位数）:")
	for i, c := range cs {
		if i == 0 {
			fmt.Fprintf(out, "  最快  %s  (%s)\n",
				fmtDur(c.Result.Stats.Median), c.Result.Command)
			continue
		}
		fmt.Fprintf(out, "  慢 %.2fx  %s  (%s)\n",
			c.Ratio, fmtDur(c.Result.Stats.Median), c.Result.Command)
	}

	// 两者波动都很大时，"谁更快"这个结论本身就不可靠，得说一声。
	noisy := false
	for _, c := range cs {
		if c.Result.Stats.Noisy() {
			noisy = true
		}
	}
	if noisy {
		fmt.Fprintln(out, "  （有命令波动偏大，这个排名不一定稳定，建议加大 -n 再测）")
	}
	// 差距小于波动幅度时，这个"快"很可能只是噪声。
	if len(cs) >= 2 {
		gap := cs[1].Ratio - 1
		if gap < cs[0].Result.Stats.RelStddev() {
			fmt.Fprintln(out, "  （差距比测量波动还小，基本可以认为两者一样快）")
		}
	}
}
