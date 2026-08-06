package main

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// Stats 是一组耗时的统计结果。
type Stats struct {
	N      int
	Min    time.Duration
	Max    time.Duration
	Mean   time.Duration
	Median time.Duration
	Stddev time.Duration
	P95    time.Duration
}

// Summarize 统计一组耗时。传空切片返回零值。
func Summarize(ds []time.Duration) Stats {
	if len(ds) == 0 {
		return Stats{}
	}

	// 排序前先复制。直接排调用方的切片是个很讨厌的副作用——
	// 调用方后面还想按执行顺序输出每轮耗时就拿不到了。
	sorted := make([]time.Duration, len(ds))
	copy(sorted, ds)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })

	s := Stats{
		N:      len(sorted),
		Min:    sorted[0],
		Max:    sorted[len(sorted)-1],
		Median: median(sorted),
		P95:    percentile(sorted, 0.95),
	}

	// 用 float64 累加而不是 Duration 相加：
	// Duration 是 int64 纳秒，跑很多轮的长任务累加有溢出风险
	// （约 292 年会翻转，看起来遥远，但 1 万轮 × 每轮几分钟就有可能）。
	var sum float64
	for _, d := range sorted {
		sum += float64(d)
	}
	mean := sum / float64(len(sorted))
	s.Mean = time.Duration(mean)

	// 样本标准差用 n-1（贝塞尔校正）。
	// 用 n 算的是总体标准差，而我们跑的这几轮是抽样，不是全部可能的运行。
	// 只跑 1 轮时没有离散度可言，标准差是 0 而不是除以 0。
	if len(sorted) > 1 {
		var sq float64
		for _, d := range sorted {
			diff := float64(d) - mean
			sq += diff * diff
		}
		s.Stddev = time.Duration(math.Sqrt(sq / float64(len(sorted)-1)))
	}

	return s
}

// median 求中位数，输入必须已排序。
// 偶数个时取中间两个的平均，不是随便挑一个——这是个常见的偷懒错误。
func median(sorted []time.Duration) time.Duration {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return sorted[n/2]
	}
	// 先除以 2 再相加，避免两个大 Duration 相加溢出。
	return sorted[n/2-1]/2 + sorted[n/2]/2
}

// percentile 求分位数，输入必须已排序。p 取 0~1。
// 用最近秩法：向上取整，这样 p95 在 20 个样本时取第 19 个，符合直觉。
func percentile(sorted []time.Duration, p float64) time.Duration {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	idx := int(math.Ceil(p*float64(n))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
	}
	return sorted[idx]
}

// RelStddev 返回相对标准差（变异系数），用来判断这次测量稳不稳。
// 均值为 0 时返回 0，别除出个 Inf 来。
func (s Stats) RelStddev() float64 {
	if s.Mean == 0 {
		return 0
	}
	return float64(s.Stddev) / float64(s.Mean)
}

// Noisy 判断测量结果是否波动过大、不太可信。
// 20% 是个经验阈值：超过这个数说明机器上有别的东西在抢资源，
// 或者任务本身受缓存影响很大，这时候比较两个命令的快慢没什么意义。
func (s Stats) Noisy() bool {
	return s.N > 1 && s.RelStddev() > 0.20
}

// fmtDur 把时长格式化成好读的样子。
//
// time.Duration 默认的 String() 会输出 "1.234567891s" 这种，
// 小数点后一长串没有意义的数字；很短的又变成 "1.234µs"。
// 统一成三位有效数字，一眼能比大小。
func fmtDur(d time.Duration) string {
	switch {
	case d == 0:
		return "0"
	case d < time.Microsecond:
		return fmt.Sprintf("%d ns", d.Nanoseconds())
	case d < time.Millisecond:
		return fmt.Sprintf("%.1f µs", float64(d)/float64(time.Microsecond))
	case d < time.Second:
		return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
	case d < time.Minute:
		return fmt.Sprintf("%.3f s", d.Seconds())
	default:
		m := int(d.Minutes())
		s := d.Seconds() - float64(m)*60
		return fmt.Sprintf("%d 分 %.1f 秒", m, s)
	}
}
