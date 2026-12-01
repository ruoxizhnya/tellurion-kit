package process_test

import (
	"errors"
	"math"
	"testing"

	"github.com/ruoxizhnya/tellurion-kit/statistics/process"
)

// TestParameterRecovery 是 I-V06.P1 / E-V06-1 的判据：给定已知参数的序列，
// 估回来的参数必须落进容差。容差按 n=20000 时的理论标准误定（约 3–4 倍 SE），
// 既不能靠「零匹配」假绿，也不能宽到任何实现都能过。
func TestParameterRecovery(t *testing.T) {
	t.Run("gbm", func(t *testing.T) {
		const (
			wantDrift = 0.5
			// 波动率取 1.0：σ²/2 项与漂移同量级，漏掉「对数收益 → 算术漂移」的
			// 修正会把 0.5 估成 0，这条用例才真的钉住那个口径。
			wantVolatility = 1.0
			// 日步长：20 年样本的漂移才可识别，同时价格不会涨到 float64 的边界。
			dt    = 1.0 / 252.0
			steps = 20000
			start = 100.0
			// SE(drift)≈1.1e-1（>σ²/2 的一半）、SE(volatility)≈5e-3
			driftTolerance      = 0.25
			volatilityTolerance = 0.02
		)
		prices := simulateGBMPrices(11, steps, wantDrift, wantVolatility, dt, start)

		fit, err := process.FitGBM(prices, dt)
		if err != nil {
			t.Fatalf("FitGBM 返回错误：%v", err)
		}
		if fit.SampleSize != steps {
			t.Fatalf("SampleSize = %d，期望 %d（对数收益条数）", fit.SampleSize, steps)
		}
		if fit.Dt != dt {
			t.Fatalf("Dt = %v，期望 %v", fit.Dt, dt)
		}
		if !finite(fit.LogLikelihood) {
			t.Fatalf("LogLikelihood 非有限值：%v", fit.LogLikelihood)
		}

		if got := math.Abs(fit.Drift - wantDrift); got > driftTolerance {
			t.Fatalf("漂移恢复误差 %.6f 超容差 %.6f（估计 %.6f，真值 %.6f）",
				got, driftTolerance, fit.Drift, wantDrift)
		}
		if got := math.Abs(fit.Volatility - wantVolatility); got > volatilityTolerance {
			t.Fatalf("波动率恢复误差 %.6f 超容差 %.6f（估计 %.6f，真值 %.6f）",
				got, volatilityTolerance, fit.Volatility, wantVolatility)
		}
		t.Logf("GBM 恢复：drift=%.6f（真值 %.6f）｜volatility=%.6f（真值 %.6f）",
			fit.Drift, wantDrift, fit.Volatility, wantVolatility)
	})

	t.Run("ou", func(t *testing.T) {
		const (
			wantReversion  = 2.0
			wantMean       = 1.0
			wantVolatility = 0.5
			dt             = 1.0
			points         = 20000
			// SE(reversion)≈5.2e-2、SE(mean)≈1.8e-3、SE(volatility)≈7e-3
			reversionTolerance  = 0.16
			meanTolerance       = 0.02
			volatilityTolerance = 0.02
		)
		series := simulateOUSeries(23, points, wantReversion, wantMean, wantVolatility, dt, wantMean)

		fit, err := process.FitOU(series, dt)
		if err != nil {
			t.Fatalf("FitOU 返回错误：%v", err)
		}
		if fit.SampleSize != points-1 {
			t.Fatalf("SampleSize = %d，期望 %d（相邻点对）", fit.SampleSize, points-1)
		}
		if !finite(fit.LogLikelihood) {
			t.Fatalf("LogLikelihood 非有限值：%v", fit.LogLikelihood)
		}

		if got := math.Abs(fit.MeanReversion - wantReversion); got > reversionTolerance {
			t.Fatalf("均值回归速度恢复误差 %.6f 超容差 %.6f（估计 %.6f，真值 %.6f）",
				got, reversionTolerance, fit.MeanReversion, wantReversion)
		}
		if got := math.Abs(fit.LongRunMean - wantMean); got > meanTolerance {
			t.Fatalf("长期均值恢复误差 %.6f 超容差 %.6f（估计 %.6f，真值 %.6f）",
				got, meanTolerance, fit.LongRunMean, wantMean)
		}
		if got := math.Abs(fit.Volatility - wantVolatility); got > volatilityTolerance {
			t.Fatalf("波动率恢复误差 %.6f 超容差 %.6f（估计 %.6f，真值 %.6f）",
				got, volatilityTolerance, fit.Volatility, wantVolatility)
		}
		t.Logf("OU 恢复：reversion=%.6f（真值 %.6f）｜mean=%.6f（真值 %.6f）｜volatility=%.6f（真值 %.6f）",
			fit.MeanReversion, wantReversion, fit.LongRunMean, wantMean, fit.Volatility, wantVolatility)
	})
}

// TestFitErrors 钉住失败契约：输入不合法 / 样本不足 / 参数不可识别必须是三条可区分
// 的哨兵错误，不许把「估不出来」伪装成一个看起来合理的数字。
func TestFitErrors(t *testing.T) {
	dt := 1.0
	good := simulateGBMPrices(31, 200, 0.1, 0.2, dt, 50.0)

	t.Run("gbm/非正价格", func(t *testing.T) {
		prices := append([]float64(nil), good...)
		prices[7] = 0
		if _, err := process.FitGBM(prices, dt); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})

	t.Run("gbm/步长非正", func(t *testing.T) {
		for _, bad := range []float64{0, -1, math.NaN(), math.Inf(1)} {
			if _, err := process.FitGBM(good, bad); !errors.Is(err, process.ErrInvalidInput) {
				t.Fatalf("dt=%v 时期望 ErrInvalidInput，实际 %v", bad, err)
			}
		}
	})

	t.Run("gbm/样本不足", func(t *testing.T) {
		if _, err := process.FitGBM(good[:20], dt); !errors.Is(err, process.ErrInsufficientData) {
			t.Fatalf("期望 ErrInsufficientData，实际 %v", err)
		}
	})

	t.Run("gbm/价格恒定即不可识别", func(t *testing.T) {
		prices := make([]float64, 500)
		for i := range prices {
			prices[i] = 42
		}
		if _, err := process.FitGBM(prices, dt); !errors.Is(err, process.ErrNotIdentified) {
			t.Fatalf("期望 ErrNotIdentified，实际 %v", err)
		}
	})

	t.Run("ou/样本不足", func(t *testing.T) {
		if _, err := process.FitOU(make([]float64, 10), dt); !errors.Is(err, process.ErrInsufficientData) {
			t.Fatalf("期望 ErrInsufficientData，实际 %v", err)
		}
	})

	t.Run("ou/非有限值", func(t *testing.T) {
		series := make([]float64, 200)
		for i := range series {
			series[i] = 0.5
		}
		series[11] = math.NaN()
		if _, err := process.FitOU(series, dt); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})

	t.Run("ou/序列恒定即不可识别", func(t *testing.T) {
		series := make([]float64, 500)
		for i := range series {
			series[i] = 3.5
		}
		if _, err := process.FitOU(series, dt); !errors.Is(err, process.ErrNotIdentified) {
			t.Fatalf("期望 ErrNotIdentified，实际 %v", err)
		}
	})

	t.Run("ou/单位根即不可识别", func(t *testing.T) {
		// 确定性构造 b = 1.02 > 1：自回归系数落在平稳域外，均值回归速度无定义。
		series := make([]float64, 500)
		series[0] = 1
		for i := 1; i < len(series); i++ {
			series[i] = 1.02*series[i-1] + 0.001*math.Sin(float64(i))
		}
		if _, err := process.FitOU(series, dt); !errors.Is(err, process.ErrNotIdentified) {
			t.Fatalf("期望 ErrNotIdentified，实际 %v", err)
		}
	})
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
