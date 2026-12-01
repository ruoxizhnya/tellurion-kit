package process_test

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/ruoxizhnya/tellurion-kit/statistics/process"
)

// simulateGBMPrices 用种子化 PCG 生成几何布朗运动价格路径：
//
//	d ln S = (drift - volatility^2/2) dt + volatility sqrt(dt) dW
//
// 返回 len = steps+1，即 steps 个对数收益。种子固定，用例可复现。
func simulateGBMPrices(seed uint64, steps int, drift, volatility, dt, start float64) []float64 {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	prices := make([]float64, steps+1)
	prices[0] = start
	logStep := (drift - 0.5*volatility*volatility) * dt
	volStep := volatility * math.Sqrt(dt)
	for i := 1; i <= steps; i++ {
		prices[i] = prices[i-1] * math.Exp(logStep+volStep*rng.NormFloat64())
	}
	return prices
}

// simulateOUSeries 生成均值回归过程的精确离散路径：
//
//	x[i+1] = mean + exp(-reversion*dt) (x[i] - mean) + sigma_d * z
//	sigma_d = volatility * sqrt((1 - exp(-2 reversion dt)) / (2 reversion))
//
// 返回 len = points，相邻点构成 points-1 个观测。
func simulateOUSeries(seed uint64, points int, reversion, mean, volatility, dt, start float64) []float64 {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	b := math.Exp(-reversion * dt)
	sd := volatility * math.Sqrt((1-b*b)/(2*reversion))
	series := make([]float64, points)
	series[0] = start
	for i := 1; i < points; i++ {
		series[i] = mean + b*(series[i-1]-mean) + sd*rng.NormFloat64()
	}
	return series
}

// intervalFor 取诊断结果里某个参数的区间；参数缺失时让用例红。
func intervalFor(t *testing.T, diag process.Diagnostics, name string) process.ParameterInterval {
	t.Helper()
	for _, iv := range diag.Intervals {
		if iv.Name == name {
			return iv
		}
	}
	t.Fatalf("诊断结果里没有参数 %q，实际参数：%v", name, intervalNames(diag))
	return process.ParameterInterval{}
}

func intervalNames(diag process.Diagnostics) []string {
	names := make([]string, 0, len(diag.Intervals))
	for _, iv := range diag.Intervals {
		names = append(names, iv.Name)
	}
	return names
}

// assertUsable 断言诊断判定可用；不可用时把原因打出来（失败信息要能直接定位）。
func assertUsable(t *testing.T, diag process.Diagnostics) {
	t.Helper()
	if !diag.Usable {
		t.Fatalf("期望诊断判定为可用，实际不可用，原因：%v", diag.Reasons)
	}
	if len(diag.Reasons) != 0 {
		t.Fatalf("可用时不应带原因，实际：%v", diag.Reasons)
	}
}

// assertUnusableWith 断言诊断判定不可用，且原因里点名了 want 指出的那一类。
func assertUnusableWith(t *testing.T, diag process.Diagnostics, want string) {
	t.Helper()
	if diag.Usable {
		t.Fatalf("期望诊断判定为不可用，实际可用（原因应为 %q）", want)
	}
	for _, reason := range diag.Reasons {
		if contains(reason, want) {
			return
		}
	}
	t.Fatalf("不可用原因里没有点名 %q，实际原因：%v", want, diag.Reasons)
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// simulateHMMSeries 用固定种子的 PCG 生成隐状态高斯序列：
// 初始状态固定为 0，之后按 transitions 的行概率切换，再按该状态的均值 / 标准差抽样。
// 种子固定 ⇒ 用例可复现；这里不测「随机性」，只测估计器能否把已知参数估回来。
func simulateHMMSeries(seed uint64, steps int, means, stdDevs []float64, transitions [][]float64) []float64 {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	series := make([]float64, steps)
	state := 0
	for t := 0; t < steps; t++ {
		if t > 0 {
			draw := rng.Float64()
			cumulative := 0.0
			next := state
			for j, p := range transitions[state] {
				cumulative += p
				next = j
				if draw < cumulative {
					break
				}
			}
			state = next
		}
		series[t] = means[state] + stdDevs[state]*rng.NormFloat64()
	}
	return series
}

// hmmColumns 把若干等长一元序列拼成观测矩阵（行 = 观测，列 = 维度）。
func hmmColumns(series ...[]float64) [][]float64 {
	rows := len(series[0])
	out := make([][]float64, rows)
	for i := 0; i < rows; i++ {
		row := make([]float64, len(series))
		for d, column := range series {
			row[d] = column[i]
		}
		out[i] = row
	}
	return out
}

// assertSameFloatBits 断言两个浮点序列逐位一致（NaN 也按位比较）。
func assertSameFloatBits(t *testing.T, what string, want, got []float64) {
	t.Helper()
	if len(want) != len(got) {
		t.Fatalf("%s 长度不一致：want %d，got %d", what, len(want), len(got))
	}
	for i := range want {
		if math.Float64bits(want[i]) != math.Float64bits(got[i]) {
			t.Fatalf("%s[%d] 不是逐位一致：want %v (bits %016x)，got %v (bits %016x)",
				what, i, want[i], math.Float64bits(want[i]), got[i], math.Float64bits(got[i]))
		}
	}
}

// assertSameHMMFit 断言两个拟合逐位一致：同历史窗、同参数、同代码路径必须给出同一组比特。
func assertSameHMMFit(t *testing.T, want, got process.HMMFit) {
	t.Helper()
	integers := []struct {
		name      string
		want, got int
	}{
		{"States", want.States, got.States},
		{"Dimensions", want.Dimensions, got.Dimensions},
		{"Iterations", want.Iterations, got.Iterations},
		{"Restart", want.Restart, got.Restart},
		{"Window", want.Window, got.Window},
		{"WindowStart", want.WindowStart, got.WindowStart},
		{"AsOf", want.AsOf, got.AsOf},
		{"SampleSize", want.SampleSize, got.SampleSize},
	}
	for _, item := range integers {
		if item.want != item.got {
			t.Fatalf("%s 不一致：want %d，got %d", item.name, item.want, item.got)
		}
	}
	assertSameFloatBits(t, "Weights", want.Weights, got.Weights)
	assertSameFloatBits(t, "LogLikelihood", []float64{want.LogLikelihood}, []float64{got.LogLikelihood})
	assertSameFloatBits(t, "BIC", []float64{want.BIC}, []float64{got.BIC})
	assertSameFloatBits(t, "PooledStdDev", want.PooledStdDev, got.PooledStdDev)
	for j := range want.Means {
		assertSameFloatBits(t, "Means 行", want.Means[j], got.Means[j])
		assertSameFloatBits(t, "Variances 行", want.Variances[j], got.Variances[j])
		assertSameFloatBits(t, "Transitions 行", want.Transitions[j], got.Transitions[j])
	}
	if len(want.Selection) != len(got.Selection) {
		t.Fatalf("Selection 长度不一致：want %d，got %d", len(want.Selection), len(got.Selection))
	}
	for i := range want.Selection {
		a, b := want.Selection[i], got.Selection[i]
		if a.States != b.States || a.Iterations != b.Iterations || a.Restart != b.Restart || a.Converged != b.Converged {
			t.Fatalf("Selection[%d] 元数据不一致：want %+v，got %+v", i, a, b)
		}
		assertSameFloatBits(t, "Selection LogLikelihood", []float64{a.LogLikelihood}, []float64{b.LogLikelihood})
		assertSameFloatBits(t, "Selection BIC", []float64{a.BIC}, []float64{b.BIC})
	}
}
