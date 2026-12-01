package process

import (
	"math"
	"testing"
)

// TestChiSquareCritical95 钉住卡方分位数的 Wilson–Hilferty 近似：
// 自由度小的时候误差会上去，所以逐档给相对容差，不许「大概齐」。
func TestChiSquareCritical95(t *testing.T) {
	cases := []struct {
		df      int
		want    float64 // 卡方分布 95% 分位表值
		relTol  float64
		comment string
	}{
		{1, 3.841, 0.04, "自由度 1 时近似最差"},
		{5, 11.070, 0.02, "诊断默认滞后数附近"},
		{10, 18.307, 0.015, "默认滞后阶数"},
		{20, 31.410, 0.015, "长样本滞后阶数"},
	}
	for _, c := range cases {
		got := chiSquareCritical95(c.df)
		if rel := math.Abs(got-c.want) / c.want; rel > c.relTol {
			t.Fatalf("chiSquareCritical95(%d) = %.4f，表值 %.3f，相对误差 %.4f 超容差 %.4f（%s）",
				c.df, got, c.want, rel, c.relTol, c.comment)
		}
	}
}

// TestDiagnosticLagCount 钉住滞后阶数的边界：样本再长也不超过上限，
// 样本短到无法检验时至少留一阶，绝不返回空滞后集合假装「无自相关」。
func TestDiagnosticLagCount(t *testing.T) {
	cases := []struct {
		n    int
		want int
	}{
		{20000, diagnosticLags},
		{40, 8},
		{5, 1},
		{1, 1},
	}
	for _, c := range cases {
		if got := lagCount(c.n); got != c.want {
			t.Fatalf("lagCount(%d) = %d，期望 %d", c.n, got, c.want)
		}
	}
}
