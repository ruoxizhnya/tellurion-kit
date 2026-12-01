package process_test

import (
	"math"
	"testing"

	"github.com/ruoxizhnya/tellurion-kit/statistics/process"
)

// TestDiagnostics 是 I-V06.P2 的判据：诊断要给出区间 / 残差自相关 / 稳定性，
// 并且**真的判**——拟合正确的序列判可用且区间覆盖真值，误用的序列判不可用并点名原因。
func TestDiagnostics(t *testing.T) {
	t.Run("gbm/可用且区间覆盖真值", func(t *testing.T) {
		const (
			wantDrift      = 0.5
			wantVolatility = 0.2
			dt             = 1.0 / 252.0
		)
		prices := simulateGBMPrices(41, 20000, wantDrift, wantVolatility, dt, 100.0)
		fit, err := process.FitGBM(prices, dt)
		if err != nil {
			t.Fatalf("FitGBM 返回错误：%v", err)
		}

		diag := fit.Diagnose()
		assertUsable(t, diag)

		drift := intervalFor(t, diag, "drift")
		volatility := intervalFor(t, diag, "volatility")
		if !(drift.Lower <= wantDrift && wantDrift <= drift.Upper) {
			t.Fatalf("drift 的 95%% 区间 [%.6f, %.6f] 未覆盖真值 %.6f", drift.Lower, drift.Upper, wantDrift)
		}
		if !(volatility.Lower <= wantVolatility && wantVolatility <= volatility.Upper) {
			t.Fatalf("volatility 的 95%% 区间 [%.6f, %.6f] 未覆盖真值 %.6f",
				volatility.Lower, volatility.Upper, wantVolatility)
		}
		if drift.StdErr <= 0 || volatility.StdErr <= 0 {
			t.Fatalf("标准误必须为正：drift=%v volatility=%v", drift.StdErr, volatility.StdErr)
		}
		if len(diag.Autocorrelation.Lags) == 0 {
			t.Fatal("残差自相关未给出任何滞后阶")
		}
		if !diag.Autocorrelation.Pass || !diag.Stability.Pass {
			t.Fatalf("期望两项检验通过：自相关=%v 稳定性=%v", diag.Autocorrelation, diag.Stability)
		}
	})

	t.Run("ou/可用且区间覆盖真值", func(t *testing.T) {
		const (
			wantReversion  = 2.0
			wantMean       = 1.0
			wantVolatility = 0.5
			dt             = 1.0
		)
		series := simulateOUSeries(43, 20000, wantReversion, wantMean, wantVolatility, dt, wantMean)
		fit, err := process.FitOU(series, dt)
		if err != nil {
			t.Fatalf("FitOU 返回错误：%v", err)
		}

		diag := fit.Diagnose()
		assertUsable(t, diag)

		cases := []struct {
			name string
			want float64
		}{
			{"mean_reversion", wantReversion},
			{"long_run_mean", wantMean},
			{"volatility", wantVolatility},
		}
		for _, c := range cases {
			iv := intervalFor(t, diag, c.name)
			if !(iv.Lower <= c.want && c.want <= iv.Upper) {
				t.Fatalf("%s 的 95%% 区间 [%.6f, %.6f] 未覆盖真值 %.6f", c.name, iv.Lower, iv.Upper, c.want)
			}
		}
	})

	t.Run("gbm/把均值回归序列当几何布朗运动即判不可用", func(t *testing.T) {
		// 价格取 exp(OU)：对数收益是 OU 的增量，天然负自相关，GBM 的残差假设不成立。
		const dt = 1.0
		ou := simulateOUSeries(47, 20000, 2.0, 0, 0.2, dt, 0)
		prices := make([]float64, len(ou))
		for i, x := range ou {
			prices[i] = math.Exp(x)
		}
		fit, err := process.FitGBM(prices, dt)
		if err != nil {
			t.Fatalf("FitGBM 返回错误：%v", err)
		}

		diag := fit.Diagnose()
		assertUnusableWith(t, diag, "autocorrelation")
		if diag.Autocorrelation.Pass {
			t.Fatal("残差自相关检验应当失败（Ljung-Box 统计量应超临界值）")
		}
		if diag.Autocorrelation.Statistic <= diag.Autocorrelation.Critical {
			t.Fatalf("Ljung-Box 统计量 %.3f 应大于临界值 %.3f",
				diag.Autocorrelation.Statistic, diag.Autocorrelation.Critical)
		}
	})

	t.Run("ou/前后半段均值回归速度不同即判不可用", func(t *testing.T) {
		// 同一段里拼两条回归速度差异极大的 OU 路径：整体仍可估计，但两半不一致。
		const dt = 1.0
		fast := simulateOUSeries(53, 10000, 4.0, 1.0, 0.5, dt, 1.0)
		slow := simulateOUSeries(59, 10000, 0.25, 1.0, 0.5, dt, 1.0)
		series := append(append([]float64(nil), fast...), slow...)

		fit, err := process.FitOU(series, dt)
		if err != nil {
			t.Fatalf("FitOU 返回错误：%v", err)
		}

		diag := fit.Diagnose()
		assertUnusableWith(t, diag, "stability")
		if diag.Stability.Parameter != "mean_reversion" {
			t.Fatalf("稳定性检验的参数应为 mean_reversion，实际 %q", diag.Stability.Parameter)
		}
		if diag.Stability.GapInSEs <= 3 {
			t.Fatalf("两半估计的差距 %.2f 个标准误应超过阈值 3", diag.Stability.GapInSEs)
		}
	})

	t.Run("ou/半段无波动即稳定性不可用", func(t *testing.T) {
		// 后半段被压平：半样本估计不存在，必须判不可用并说明缺哪一项，
		// 不许沿用整段估计假装稳定。
		const dt = 1.0
		first := simulateOUSeries(61, 10000, 2.0, 1.0, 0.5, dt, 1.0)
		flat := make([]float64, 10000)
		for i := range flat {
			flat[i] = 1.0
		}
		series := append(append([]float64(nil), first...), flat...)

		fit, err := process.FitOU(series, dt)
		if err != nil {
			t.Fatalf("FitOU 返回错误：%v", err)
		}
		diag := fit.Diagnose()
		assertUnusableWith(t, diag, "stability")
		if !math.IsNaN(diag.Stability.GapInSEs) {
			t.Fatalf("半样本估计缺失时 GapInSEs 应为 NaN，实际 %v", diag.Stability.GapInSEs)
		}
	})

	t.Run("零值拟合不给假可用", func(t *testing.T) {
		var gbm process.GBMFit
		if diag := gbm.Diagnose(); diag.Usable || len(diag.Reasons) == 0 {
			t.Fatalf("零值 GBM 拟合不得判为可用且必须给原因，实际：%+v", diag)
		}
		if gbm.Residuals() != nil {
			t.Fatal("零值 GBM 拟合没有样本，残差必须是 nil 而不是空实现")
		}

		var ou process.OUFit
		if diag := ou.Diagnose(); diag.Usable || len(diag.Reasons) == 0 {
			t.Fatalf("零值 OU 拟合不得判为可用且必须给原因，实际：%+v", diag)
		}
		if ou.Residuals() != nil {
			t.Fatal("零值 OU 拟合没有样本，残差必须是 nil")
		}
	})
}
