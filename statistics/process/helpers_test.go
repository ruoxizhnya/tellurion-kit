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
