package main

import (
	"math"
	"testing"
	"time"
)

func ds(ms ...int) []time.Duration {
	out := make([]time.Duration, len(ms))
	for i, m := range ms {
		out[i] = time.Duration(m) * time.Millisecond
	}
	return out
}

func TestSummarizeBasic(t *testing.T) {
	s := Summarize(ds(10, 20, 30, 40, 50))
	if s.N != 5 {
		t.Errorf("N = %d，想要 5", s.N)
	}
	if s.Min != 10*time.Millisecond {
		t.Errorf("Min = %v", s.Min)
	}
	if s.Max != 50*time.Millisecond {
		t.Errorf("Max = %v", s.Max)
	}
	if s.Mean != 30*time.Millisecond {
		t.Errorf("Mean = %v，想要 30ms", s.Mean)
	}
	if s.Median != 30*time.Millisecond {
		t.Errorf("Median = %v，想要 30ms", s.Median)
	}
}

// 偶数个样本的中位数要取中间两个的平均，
// 随便挑一个是个很常见的偷懒错误。
func TestMedianEvenCount(t *testing.T) {
	s := Summarize(ds(10, 20, 30, 40))
	want := 25 * time.Millisecond
	if s.Median != want {
		t.Errorf("Median = %v，想要 %v（中间两个的平均）", s.Median, want)
	}
}

func TestMedianOddCount(t *testing.T) {
	s := Summarize(ds(10, 20, 30))
	if s.Median != 20*time.Millisecond {
		t.Errorf("Median = %v，想要 20ms", s.Median)
	}
}

// 输入乱序时也要算对——不能假设调用方已经排好了。
func TestSummarizeHandlesUnsorted(t *testing.T) {
	s := Summarize(ds(50, 10, 40, 20, 30))
	if s.Min != 10*time.Millisecond || s.Max != 50*time.Millisecond {
		t.Errorf("乱序输入没算对: Min=%v Max=%v", s.Min, s.Max)
	}
	if s.Median != 30*time.Millisecond {
		t.Errorf("Median = %v，想要 30ms", s.Median)
	}
}

// Summarize 不能把调用方的切片顺序改掉——
// 调用方后面还要按执行顺序打印每轮耗时。
func TestSummarizeDoesNotMutateInput(t *testing.T) {
	in := ds(50, 10, 40, 20, 30)
	before := make([]time.Duration, len(in))
	copy(before, in)

	Summarize(in)

	for i := range in {
		if in[i] != before[i] {
			t.Fatalf("输入被改动了: %v -> %v", before, in)
		}
	}
}

func TestSummarizeEmpty(t *testing.T) {
	s := Summarize(nil)
	if s.N != 0 || s.Mean != 0 || s.Median != 0 {
		t.Errorf("空输入应该全是零值，得到 %+v", s)
	}
}

// 只跑一轮时没有离散度，标准差应该是 0，而不是 NaN 或者除零 panic。
func TestSummarizeSingleSample(t *testing.T) {
	s := Summarize(ds(42))
	if s.N != 1 {
		t.Errorf("N = %d", s.N)
	}
	if s.Stddev != 0 {
		t.Errorf("单个样本的标准差应该是 0，得到 %v", s.Stddev)
	}
	if s.Min != s.Max || s.Min != s.Median || s.Min != s.Mean {
		t.Error("单个样本时各项统计量应该相等")
	}
}

// 全都一样时标准差必须是 0。
func TestStddevZeroWhenIdentical(t *testing.T) {
	s := Summarize(ds(100, 100, 100, 100))
	if s.Stddev != 0 {
		t.Errorf("完全相同的样本标准差应该是 0，得到 %v", s.Stddev)
	}
}

// 用样本标准差（除以 n-1）而不是总体标准差（除以 n）。
// 我们跑的这几轮是抽样，不是全部可能的运行。
func TestStddevUsesBesselCorrection(t *testing.T) {
	// 2,4,4,4,5,5,7,9：总体标准差 = 2，样本标准差 = 2.138...
	s := Summarize(ds(2, 4, 4, 4, 5, 5, 7, 9))
	got := float64(s.Stddev) / float64(time.Millisecond)
	wantSample := 2.13809
	wantPopulation := 2.0

	if math.Abs(got-wantPopulation) < 0.01 {
		t.Errorf("用的是总体标准差（除以 n），应该用样本标准差（除以 n-1）")
	}
	if math.Abs(got-wantSample) > 0.01 {
		t.Errorf("标准差 = %.5f，想要 %.5f", got, wantSample)
	}
}

func TestPercentile(t *testing.T) {
	// 1..100，p95 用最近秩法应该落在 95
	var all []time.Duration
	for i := 1; i <= 100; i++ {
		all = append(all, time.Duration(i)*time.Millisecond)
	}
	s := Summarize(all)
	if s.P95 != 95*time.Millisecond {
		t.Errorf("P95 = %v，想要 95ms", s.P95)
	}
}

func TestPercentileSmallSamples(t *testing.T) {
	// 样本很少时不能越界
	for n := 1; n <= 5; n++ {
		var in []time.Duration
		for i := 0; i < n; i++ {
			in = append(in, time.Duration(i+1)*time.Millisecond)
		}
		s := Summarize(in)
		if s.P95 < s.Min || s.P95 > s.Max {
			t.Errorf("n=%d 时 P95=%v 跑到 [%v,%v] 之外了", n, s.P95, s.Min, s.Max)
		}
	}
}

func TestRelStddev(t *testing.T) {
	s := Summarize(ds(90, 100, 110))
	rel := s.RelStddev()
	if rel <= 0 || rel > 0.5 {
		t.Errorf("相对标准差 = %v，看着不对", rel)
	}
}

// 均值为 0 时不能除出 Inf。
func TestRelStddevZeroMean(t *testing.T) {
	s := Stats{Mean: 0, Stddev: 5}
	if got := s.RelStddev(); got != 0 {
		t.Errorf("均值为 0 时应该返回 0，得到 %v", got)
	}
	if math.IsInf(s.RelStddev(), 0) {
		t.Error("不该返回 Inf")
	}
}

func TestNoisy(t *testing.T) {
	stable := Summarize(ds(100, 101, 99, 100, 100))
	if stable.Noisy() {
		t.Errorf("这组数据很稳定，不该判为波动大（rel=%v）", stable.RelStddev())
	}

	jumpy := Summarize(ds(10, 100, 50, 200, 30))
	if !jumpy.Noisy() {
		t.Errorf("这组数据波动很大，应该提示（rel=%v）", jumpy.RelStddev())
	}
}

// 只有一个样本时谈不上波动。
func TestNoisyNeedsMultipleSamples(t *testing.T) {
	if Summarize(ds(100)).Noisy() {
		t.Error("单个样本不该判为波动大")
	}
}

func TestFmtDur(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{0, "0"},
		{500 * time.Nanosecond, "500 ns"},
		{1500 * time.Nanosecond, "1.5 µs"},
		{1500 * time.Microsecond, "1.5 ms"},
		{1500 * time.Millisecond, "1.500 s"},
		{90 * time.Second, "1 分 30.0 秒"},
	}
	for _, c := range cases {
		if got := fmtDur(c.d); got != c.want {
			t.Errorf("fmtDur(%v) = %q，想要 %q", c.d, got, c.want)
		}
	}
}

func TestSplitArgs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"go build", []string{"go", "build"}},
		{"  go   build  ", []string{"go", "build"}},
		{`go build ./...`, []string{"go", "build", "./..."}},
		// 路径里有空格是常态，不能简单按空白拆
		{`"C:\Program Files\Go\bin\go.exe" version`,
			[]string{`C:\Program Files\Go\bin\go.exe`, "version"}},
		{`echo 'hello world'`, []string{"echo", "hello world"}},
		{`a "b c" d`, []string{"a", "b c", "d"}},
		{"", nil},
	}
	for _, c := range cases {
		got := splitArgs(c.in)
		if len(got) != len(c.want) {
			t.Errorf("splitArgs(%q) = %q，想要 %q", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("splitArgs(%q) = %q，想要 %q", c.in, got, c.want)
				break
			}
		}
	}
}

// 空引号 "" 应该产生一个空参数，而不是被吞掉。
func TestSplitArgsEmptyQuotes(t *testing.T) {
	got := splitArgs(`cmd "" x`)
	if len(got) != 3 {
		t.Fatalf("应该拆出 3 个参数，得到 %q", got)
	}
	if got[1] != "" {
		t.Errorf("中间应该是空字符串，得到 %q", got[1])
	}
}

func TestCompareOrdersByMedian(t *testing.T) {
	slow := &Result{Command: "慢", Stats: Summarize(ds(100, 100, 100))}
	fast := &Result{Command: "快", Stats: Summarize(ds(10, 10, 10))}
	mid := &Result{Command: "中", Stats: Summarize(ds(50, 50, 50))}

	cs := Compare([]*Result{slow, fast, mid})
	want := []string{"快", "中", "慢"}
	for i, w := range want {
		if cs[i].Result.Command != w {
			t.Errorf("第 %d 名是 %q，想要 %q", i+1, cs[i].Result.Command, w)
		}
	}
}

func TestCompareRatio(t *testing.T) {
	fast := &Result{Command: "快", Stats: Summarize(ds(10, 10, 10))}
	slow := &Result{Command: "慢", Stats: Summarize(ds(30, 30, 30))}

	cs := Compare([]*Result{slow, fast})
	if cs[0].Ratio != 1.0 {
		t.Errorf("最快的倍数应该是 1.0，得到 %v", cs[0].Ratio)
	}
	if math.Abs(cs[1].Ratio-3.0) > 0.01 {
		t.Errorf("慢的应该是 3.0x，得到 %v", cs[1].Ratio)
	}
}

func TestCompareEmpty(t *testing.T) {
	if got := Compare(nil); got != nil {
		t.Errorf("空输入应该返回 nil，得到 %v", got)
	}
}

// 中位数为 0（命令快到测不出来）时不能除出 Inf。
func TestCompareZeroMedian(t *testing.T) {
	a := &Result{Command: "a", Stats: Stats{Median: 0}}
	b := &Result{Command: "b", Stats: Stats{Median: 0}}
	cs := Compare([]*Result{a, b})
	for _, c := range cs {
		if math.IsInf(c.Ratio, 0) || math.IsNaN(c.Ratio) {
			t.Errorf("倍数不该是 Inf/NaN，得到 %v", c.Ratio)
		}
	}
}
