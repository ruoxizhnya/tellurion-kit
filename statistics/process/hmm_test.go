package process_test

import (
	"errors"
	"math"
	"testing"

	"github.com/ruoxizhnya/tellurion-kit/statistics/process"
)

// threeStateSeries 是「三档均值、低噪声、强持续」的已知参数序列：
// 均值 -3 / 0 / 3，标准差 0.5，对角 0.98。状态间相隔 6 个标准差，
// 任何诚实的判据都应选 3 个状态；估回来的均值应落在真值附近。
func threeStateSeries() ([]float64, []float64, []float64) {
	means := []float64{-3, 0, 3}
	stdDevs := []float64{0.5, 0.5, 0.5}
	transitions := [][]float64{
		{0.98, 0.01, 0.01},
		{0.01, 0.98, 0.01},
		{0.01, 0.01, 0.98},
	}
	return simulateHMMSeries(20261201, 900, means, stdDevs, transitions), means, stdDevs
}

func TestHMMFitRecoversStates(t *testing.T) {
	series, wantMeans, wantVaraintes := threeStateSeries()
	observations := hmmColumns(series)
	options := process.HMMOptions{Window: len(series), MaxStates: 5}

	fit, err := process.FitHMM(observations, len(observations), options)
	if err != nil {
		t.Fatalf("三状态已知参数序列拟合失败：%v", err)
	}

	// 状态数是判据选出来的，不是硬编码：数据里就是 3 档。
	if fit.States != 3 {
		t.Fatalf("BIC 应选 3 个状态（真值 3），实际选了 %d 个；候选：%+v", fit.States, fit.Selection)
	}
	if len(fit.Selection) != 5 {
		t.Fatalf("状态数判据应覆盖 1..MaxStates 共 5 个候选，实际 %d 个：%+v", len(fit.Selection), fit.Selection)
	}
	// 被选中的候选必须是收敛且 BIC 最小的那个。
	best := math.Inf(1)
	for _, candidate := range fit.Selection {
		if candidate.Converged && candidate.BIC < best {
			best = candidate.BIC
		}
	}
	if math.Float64bits(best) != math.Float64bits(fit.BIC) {
		t.Fatalf("选中的 BIC 不是收敛候选里的最小值：选中 %v，最小 %v；候选：%+v", fit.BIC, best, fit.Selection)
	}

	// 规范序：状态 0 的均值最小。参数恢复的容差按「状态间隔的 1/10」定，
	// 不是零匹配即绿。
	for j := 0; j < fit.States; j++ {
		if gap := math.Abs(fit.Means[j][0] - wantMeans[j]); gap > 0.35 {
			t.Fatalf("状态 %d 的均值恢复失败：估计 %v，真值 %v，误差 %v 超过容差 0.35",
				j, fit.Means[j][0], wantMeans[j], gap)
		}
		if j+1 < fit.States && fit.Means[j][0] >= fit.Means[j+1][0] {
			t.Fatalf("状态没有按均值升序规范排序：Means = %v", fit.Means)
		}
		wantVariance := wantVaraintes[j] * wantVaraintes[j]
		variance := fit.Variances[j][0]
		if variance < 0.5*wantVariance || variance > 2*wantVariance {
			t.Fatalf("状态 %d 的方差恢复失败：估计 %v，真值 %v，超出 [%.3f, %.3f]",
				j, variance, wantVariance, 0.5*wantVariance, 2*wantVariance)
		}
	}

	// 强持续应该落在转移矩阵对角线上。
	for j := 0; j < fit.States; j++ {
		if fit.Transitions[j][j] < 0.85 {
			t.Fatalf("状态 %d 的自转移概率过低：%v（真值 0.98），Transitions = %v",
				j, fit.Transitions[j][j], fit.Transitions)
		}
		var rowSum float64
		for _, p := range fit.Transitions[j] {
			rowSum += p
		}
		if math.Abs(rowSum-1) > 1e-9 {
			t.Fatalf("转移矩阵第 %d 行不是行随机：和 = %v", j, rowSum)
		}
	}

	if fit.Window != len(series) || fit.WindowStart != 0 || fit.AsOf != len(series) || fit.SampleSize != len(series) {
		t.Fatalf("窗口元数据不对：Window=%d WindowStart=%d AsOf=%d SampleSize=%d，期望 %d/0/%d/%d",
			fit.Window, fit.WindowStart, fit.AsOf, fit.SampleSize, len(series), len(series), len(series))
	}
	if !isFiniteValue(fit.LogLikelihood) || !isFiniteValue(fit.BIC) {
		t.Fatalf("拟合的似然 / BIC 不是有限值：%v / %v", fit.LogLikelihood, fit.BIC)
	}
	if fit.Iterations < 1 || fit.Restart < 0 {
		t.Fatalf("收敛元数据不对：Iterations=%d Restart=%d", fit.Iterations, fit.Restart)
	}

	// 固定状态数时只拟合这一档，判据不参与选择。
	fixed, err := process.FitHMM(observations, len(observations), process.HMMOptions{Window: len(series), States: 3})
	if err != nil {
		t.Fatalf("固定 3 个状态拟合失败：%v", err)
	}
	if fixed.States != 3 || len(fixed.Selection) != 1 {
		t.Fatalf("固定状态数时应只拟合 1 档：States=%d Selection=%d", fixed.States, len(fixed.Selection))
	}
	t.Logf("3 状态：均值 %v，方差 %v，对角 %v，迭代 %d，BIC %.2f",
		fixed.Means[0][0:1], fixed.Variances, fixed.Transitions[0][0], fixed.Iterations, fixed.BIC)
}

// TestHMMFitSingleRegime 证明判据会「选少」：没有状态结构的数据不该被硬套成 3 档。
func TestHMMFitSingleRegime(t *testing.T) {
	series := simulateHMMSeries(20261202, 600, []float64{0}, []float64{1}, [][]float64{{1}})
	fit, err := process.FitHMM(hmmColumns(series), len(series), process.HMMOptions{Window: len(series), MaxStates: 5})
	if err != nil {
		t.Fatalf("单状态数据拟合失败：%v", err)
	}
	if fit.States > 2 {
		t.Fatalf("高斯数据里没有 3 档结构，判据却选了 %d 个状态；候选：%+v", fit.States, fit.Selection)
	}
	t.Logf("单状态数据被判据选成 %d 个状态，BIC 最小的候选 %+v", fit.States, fit.Selection)
}

// TestHMMFitTwoDimensions 覆盖多维度路径：两列观测、两状态。
func TestHMMFitTwoDimensions(t *testing.T) {
	first := simulateHMMSeries(20261203, 800, []float64{-2, 2}, []float64{0.5, 0.5}, [][]float64{{0.97, 0.03}, {0.03, 0.97}})
	second := simulateHMMSeries(20261204, 800, []float64{1, -1}, []float64{0.5, 0.5}, [][]float64{{0.97, 0.03}, {0.03, 0.97}})
	observations := hmmColumns(first, second)

	fit, err := process.FitHMM(observations, len(observations), process.HMMOptions{Window: len(observations), States: 2})
	if err != nil {
		t.Fatalf("二维观测拟合失败：%v", err)
	}
	if fit.Dimensions != 2 {
		t.Fatalf("维度应为 2，实际 %d", fit.Dimensions)
	}
	if got := math.Abs(fit.Means[1][0] - fit.Means[0][0]); got < 1 {
		t.Fatalf("第一维两状态均值差过小：%v，Means = %v", got, fit.Means)
	}
	result, err := fit.Filter(observations)
	if err != nil {
		t.Fatalf("二维滤波失败：%v", err)
	}
	if result.Dimensions != 2 || len(result.Filtered) != len(observations) || len(result.Filtered[0]) != 2 {
		t.Fatalf("二维滤波结果形状不对：Dimensions=%d rows=%d cols=%d",
			result.Dimensions, len(result.Filtered), len(result.Filtered[0]))
	}
}

// TestHMMFitFilterBitIdentical 是 E-V08-1 的核心断言：
// 同输入同参数，两次滤波必须逐位一致；前缀滤波的最后一行必须等于整段滤波的同一行
// （前向算法不许偷看未来）；同一拟合重复估计也必须逐位一致（无 map 遍历、无浮点顺序抖动）。
func TestHMMFitFilterBitIdentical(t *testing.T) {
	series, _, _ := threeStateSeries()
	observations := hmmColumns(series)
	options := process.HMMOptions{Window: len(series), States: 3}

	fit, err := process.FitHMM(observations, len(observations), options)
	if err != nil {
		t.Fatalf("拟合失败：%v", err)
	}
	again, err := process.FitHMM(observations, len(observations), options)
	if err != nil {
		t.Fatalf("重复拟合失败：%v", err)
	}
	assertSameHMMFit(t, fit, again)

	first, err := fit.Filter(observations)
	if err != nil {
		t.Fatalf("第一次滤波失败：%v", err)
	}
	second, err := fit.Filter(observations)
	if err != nil {
		t.Fatalf("第二次滤波失败：%v", err)
	}
	assertSameFloatBits(t, "LogLikelihood", []float64{first.LogLikelihood}, []float64{second.LogLikelihood})
	for row := range first.Filtered {
		assertSameFloatBits(t, "Filtered 行", first.Filtered[row], second.Filtered[row])
	}

	// 同一个模型从调用方手里重建一份（只读导出字段），结果必须仍是同一组比特：
	// 证明滤波不依赖隐藏状态、不依赖指针身份。
	rebuilt := process.HMMFit{
		States:      fit.States,
		Dimensions:  fit.Dimensions,
		Weights:     append([]float64(nil), fit.Weights...),
		Means:       copyRows(fit.Means),
		Variances:   copyRows(fit.Variances),
		Transitions: copyRows(fit.Transitions),
	}
	third, err := rebuilt.Filter(observations)
	if err != nil {
		t.Fatalf("重建模型后滤波失败：%v", err)
	}
	for row := range first.Filtered {
		assertSameFloatBits(t, "重建模型 Filtered 行", first.Filtered[row], third.Filtered[row])
	}
	assertSameFloatBits(t, "重建模型 LogLikelihood", []float64{first.LogLikelihood}, []float64{third.LogLikelihood})

	// 因果性：前缀滤波的第 t 行 = 整段滤波的第 t 行（前向算法不回溯）。
	prefixLength := 137
	prefix, err := fit.Filter(observations[:prefixLength])
	if err != nil {
		t.Fatalf("前缀滤波失败：%v", err)
	}
	assertSameFloatBits(t, "前缀滤波最后一行", first.Filtered[prefixLength-1], prefix.Filtered[prefixLength-1])

	// 滤波结果必须是概率分布。
	for row := range first.Filtered {
		var sum float64
		for _, p := range first.Filtered[row] {
			if p < 0 || p > 1 {
				t.Fatalf("第 %d 行的概率越界：%v", row, p)
			}
			sum += p
		}
		if math.Abs(sum-1) > 1e-12 {
			t.Fatalf("第 %d 行的概率不合 1：%v", row, sum)
		}
	}
	t.Logf("两次滤波逐位一致，%d 行；前缀第 %d 行同样逐位一致", len(first.Filtered), prefixLength)
}

// TestHMMFitHistoricalWindowOnly 是 V-08 的要点：拟合只能看历史窗。
// 同一个 as-of 下，往序列尾部追加未来数据，拟合结果必须逐位不变；
// 而把 as-of 挪到尾部（真的把未来算进来）则必须改变结果，否则用例本身没判别力。
func TestHMMFitHistoricalWindowOnly(t *testing.T) {
	base, _, _ := threeStateSeries()
	cut := 600
	options := process.HMMOptions{Window: cut, States: 3}

	historyOnly, err := process.FitHMM(hmmColumns(base[:cut]), cut, options)
	if err != nil {
		t.Fatalf("历史窗拟合失败：%v", err)
	}

	future := simulateHMMSeries(20261299, 400, []float64{8, -8, 0}, []float64{0.1, 0.1, 0.1},
		[][]float64{{0.9, 0.05, 0.05}, {0.05, 0.9, 0.05}, {0.05, 0.05, 0.9}})
	extended := append(append([]float64(nil), base...), future...)

	withFutureData, err := process.FitHMM(hmmColumns(extended), cut, options)
	if err != nil {
		t.Fatalf("带未来数据但 as-of 不变时拟合失败：%v", err)
	}
	assertSameHMMFit(t, historyOnly, withFutureData)

	// as-of 推到全样本：同一段数据、不同窗口内容 ⇒ 参数必须变，
	// 证明上面的「逐位一致」不是两张空结果相等。
	fullSample, err := process.FitHMM(hmmColumns(extended), len(extended),
		process.HMMOptions{Window: len(extended), States: 3})
	if err != nil {
		t.Fatalf("全样本拟合失败：%v", err)
	}
	if math.Float64bits(fullSample.LogLikelihood) == math.Float64bits(historyOnly.LogLikelihood) {
		t.Fatalf("把未来 400 个观测算进来后似然居然不变（%v），用例没有判别力", historyOnly.LogLikelihood)
	}
}

// TestHMMFitErrors 覆盖全部失败路径：一律报错且不返回参数，不许给「看起来合理」的数。
func TestHMMFitErrors(t *testing.T) {
	series, _, _ := threeStateSeries()
	observations := hmmColumns(series)
	good := process.HMMOptions{Window: 400, States: 2}

	t.Run("空观测", func(t *testing.T) {
		if _, err := process.FitHMM(nil, 0, good); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})

	t.Run("未给窗口", func(t *testing.T) {
		// 窗口没有默认值：不给就是不给，绝不隐式用全样本。
		_, err := process.FitHMM(observations, 400, process.HMMOptions{States: 2})
		if !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput（窗口必须显式），实际 %v", err)
		}
	})

	t.Run("as-of越界", func(t *testing.T) {
		for _, asOf := range []int{-1, 0, len(observations) + 1} {
			if _, err := process.FitHMM(observations, asOf, good); !errors.Is(err, process.ErrInvalidInput) {
				t.Fatalf("as-of=%d 期望 ErrInvalidInput，实际 %v", asOf, err)
			}
		}
	})

	t.Run("窗口超过可见数据", func(t *testing.T) {
		if _, err := process.FitHMM(observations, 100, good); !errors.Is(err, process.ErrInsufficientData) {
			t.Fatalf("期望 ErrInsufficientData，实际 %v", err)
		}
	})

	t.Run("窗口过短", func(t *testing.T) {
		if _, err := process.FitHMM(observations, 20, process.HMMOptions{Window: 20, States: 2}); !errors.Is(err, process.ErrInsufficientData) {
			t.Fatalf("期望 ErrInsufficientData，实际 %v", err)
		}
	})

	t.Run("非有限观测", func(t *testing.T) {
		broken := hmmColumns(append([]float64(nil), series...))
		broken[10][0] = math.NaN()
		// as-of 与窗口都定在 400：缺陷落在窗口内，必须被拒绝。
		if _, err := process.FitHMM(broken, 400, good); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})

	t.Run("观测列长不一致", func(t *testing.T) {
		broken := hmmColumns(append([]float64(nil), series...))
		broken[5] = []float64{1, 2}
		if _, err := process.FitHMM(broken, 400, good); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})

	t.Run("常量窗口不可识别", func(t *testing.T) {
		flat := make([][]float64, 200)
		for i := range flat {
			flat[i] = []float64{1}
		}
		_, err := process.FitHMM(flat, len(flat), process.HMMOptions{Window: len(flat), States: 2})
		if !errors.Is(err, process.ErrNotIdentified) {
			t.Fatalf("期望 ErrNotIdentified，实际 %v", err)
		}
	})

	t.Run("状态占用低于识别下限", func(t *testing.T) {
		// 3 档各占约 1/3，把识别下限抬到 0.5 后必有状态不达标。
		_, err := process.FitHMM(observations, len(observations),
			process.HMMOptions{Window: len(observations), States: 3, MinOccupancy: 0.5})
		if !errors.Is(err, process.ErrNotIdentified) {
			t.Fatalf("期望 ErrNotIdentified（占用不足），实际 %v", err)
		}
	})

	t.Run("不收敛不给参数", func(t *testing.T) {
		fit, err := process.FitHMM(observations, len(observations),
			process.HMMOptions{Window: len(observations), States: 3, MaxIterations: 1, Tolerance: 1e-15})
		if !errors.Is(err, process.ErrNotConverged) {
			t.Fatalf("期望 ErrNotConverged，实际 %v", err)
		}
		if fit.States != 0 || fit.Means != nil || fit.Transitions != nil {
			t.Fatalf("不收敛时必须不返回参数，实际返回了 States=%d Means=%v", fit.States, fit.Means)
		}
	})

	t.Run("状态数超出上限", func(t *testing.T) {
		if _, err := process.FitHMM(observations, 400, process.HMMOptions{Window: 400, MaxStates: 11}); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})

	t.Run("States超过MaxStates", func(t *testing.T) {
		if _, err := process.FitHMM(observations, 400, process.HMMOptions{Window: 400, States: 4, MaxStates: 3}); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})
}

// TestHMMFilterErrors 覆盖滤波侧的输入校验：零值拟合、维度不符、非随机转移矩阵、
// 非有限观测都必须在给出概率之前拒绝。
func TestHMMFilterErrors(t *testing.T) {
	series, _, _ := threeStateSeries()
	observations := hmmColumns(series)
	fit, err := process.FitHMM(observations, len(observations), process.HMMOptions{Window: len(observations), States: 3})
	if err != nil {
		t.Fatalf("拟合失败：%v", err)
	}

	t.Run("零值拟合", func(t *testing.T) {
		var zero process.HMMFit
		if _, err := zero.Filter(observations); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})

	t.Run("空观测", func(t *testing.T) {
		if _, err := fit.Filter(nil); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})

	t.Run("维度不符", func(t *testing.T) {
		wrong := hmmColumns(series[:100], series[:100])
		if _, err := fit.Filter(wrong); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})

	t.Run("转移矩阵不是行随机", func(t *testing.T) {
		broken := fit
		broken.Transitions = copyRows(fit.Transitions)
		broken.Transitions[0][0] = 0.5
		if _, err := broken.Filter(observations); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})

	t.Run("非有限观测", func(t *testing.T) {
		broken := hmmColumns(append([]float64(nil), series...))
		broken[3][0] = math.Inf(1)
		if _, err := fit.Filter(broken); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})

	t.Run("负方差", func(t *testing.T) {
		broken := fit
		broken.Variances = copyRows(fit.Variances)
		broken.Variances[0][0] = -1
		if _, err := broken.Filter(observations); !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})
}

// TestHMMStability 是 I-V08.P6 / E-V08-2 的判据：
// 稳定数据上滚动重估应判可用；结构突变（均值整体平移）后漂移超阈应判不可用并给原因。
func TestHMMStability(t *testing.T) {
	stable := simulateHMMSeries(20261205, 1500, []float64{-1.5, 1.5}, []float64{0.5, 0.5},
		[][]float64{{0.97, 0.03}, {0.03, 0.97}})
	stableOptions := process.HMMOptions{Window: 500, States: 2}
	stableRolling := process.HMMRollingOptions{Window: 500, Step: 250}

	report, err := process.HMMRollingStability(hmmColumns(stable), 1500, stableOptions, stableRolling)
	if err != nil {
		t.Fatalf("稳定序列的滚动重估失败：%v", err)
	}
	if len(report.Refits) != 5 {
		t.Fatalf("500 窗口 / 250 步长应有 5 次重估（as-of 500/750/1000/1250/1500），实际 %d：%+v", len(report.Refits), report.Refits)
	}
	for i, wantEnd := range []int{500, 750, 1000, 1250, 1500} {
		if report.Refits[i].WindowEnd != wantEnd || report.Refits[i].WindowStart != wantEnd-500 {
			t.Fatalf("第 %d 次重估窗口应为 [%d, %d]，实际 [%d, %d]",
				i, wantEnd-500, wantEnd, report.Refits[i].WindowStart, report.Refits[i].WindowEnd)
		}
	}
	if !report.Usable {
		t.Fatalf("稳定序列应判可用，实际不可用，原因：%v（漂移 %v / %v）",
			report.Reasons, report.MeanDrift, report.TransitionDrift)
	}
	if report.MeanDrift > report.MeanDriftThreshold || report.TransitionDrift > report.TransitionDriftThreshold {
		t.Fatalf("可用时漂移不应超过阈值：均值 %v vs %v，转移 %v vs %v",
			report.MeanDrift, report.MeanDriftThreshold, report.TransitionDrift, report.TransitionDriftThreshold)
	}
	if len(report.Reasons) != 0 {
		t.Fatalf("可用时不应带原因，实际：%v", report.Reasons)
	}
	// 重估按时间正序，窗口首尾相接、可核对。
	for i := 1; i < len(report.Refits); i++ {
		if report.Refits[i].WindowEnd <= report.Refits[i-1].WindowEnd {
			t.Fatalf("重估不是按时间正序：%+v", report.Refits)
		}
	}

	// 结构突变：前 750 个观测均值 -3/3，后 750 个整体压到 -0.3/0.3。
	firstHalf := simulateHMMSeries(20261206, 750, []float64{-3, 3}, []float64{0.4, 0.4},
		[][]float64{{0.98, 0.02}, {0.02, 0.98}})
	secondHalf := simulateHMMSeries(20261207, 750, []float64{-0.3, 0.3}, []float64{0.4, 0.4},
		[][]float64{{0.98, 0.02}, {0.02, 0.98}})
	shifted := append(append([]float64(nil), firstHalf...), secondHalf...)

	broken, err := process.HMMRollingStability(hmmColumns(shifted), len(shifted),
		process.HMMOptions{Window: 400, States: 2},
		process.HMMRollingOptions{Window: 400, Step: 200})
	if err != nil {
		t.Fatalf("结构突变序列的滚动重估失败：%v", err)
	}
	if broken.Usable {
		t.Fatalf("均值整体平移后应判不可用，实际可用（漂移 %v / %v，阈值 %v / %v）",
			broken.MeanDrift, broken.TransitionDrift, broken.MeanDriftThreshold, broken.TransitionDriftThreshold)
	}
	if broken.MeanDrift <= broken.MeanDriftThreshold {
		t.Fatalf("判不可用但均值漂移未超阈：%v vs %v", broken.MeanDrift, broken.MeanDriftThreshold)
	}
	if !hasReason(broken.Reasons, "emission means moved") {
		t.Fatalf("不可用原因没有点名均值漂移：%v", broken.Reasons)
	}
	if broken.DriftWindowStart < 0 || broken.DriftWindowStart >= len(shifted) {
		t.Fatalf("漂移窗口起点不合法：%d", broken.DriftWindowStart)
	}
	t.Logf("稳定：漂移 %v / %v；突变：漂移 %v / %v，原因 %v",
		report.MeanDrift, report.TransitionDrift, broken.MeanDrift, broken.TransitionDrift, broken.Reasons)
}

// TestHMMStabilityInputErrors 覆盖滚动重估的参数校验与窗口不足。
func TestHMMStabilityInputErrors(t *testing.T) {
	series, _, _ := threeStateSeries()
	observations := hmmColumns(series)

	t.Run("窗口不足两次重估", func(t *testing.T) {
		_, err := process.HMMRollingStability(observations, 200,
			process.HMMOptions{Window: 200, States: 2},
			process.HMMRollingOptions{Window: 200, Step: 100})
		if !errors.Is(err, process.ErrInsufficientData) {
			t.Fatalf("期望 ErrInsufficientData，实际 %v", err)
		}
	})

	t.Run("重估窗口过短", func(t *testing.T) {
		_, err := process.HMMRollingStability(observations, 900,
			process.HMMOptions{Window: 100, States: 2},
			process.HMMRollingOptions{Window: 10, Step: 5})
		if !errors.Is(err, process.ErrInsufficientData) {
			t.Fatalf("期望 ErrInsufficientData，实际 %v", err)
		}
	})

	t.Run("负步长", func(t *testing.T) {
		_, err := process.HMMRollingStability(observations, 900,
			process.HMMOptions{Window: 100, States: 2},
			process.HMMRollingOptions{Window: 100, Step: -1})
		if !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})

	t.Run("负阈值", func(t *testing.T) {
		_, err := process.HMMRollingStability(observations, 900,
			process.HMMOptions{Window: 100, States: 2},
			process.HMMRollingOptions{Window: 100, Step: 100, MeanDriftThreshold: -1})
		if !errors.Is(err, process.ErrInvalidInput) {
			t.Fatalf("期望 ErrInvalidInput，实际 %v", err)
		}
	})
}

func copyRows(in [][]float64) [][]float64 {
	out := make([][]float64, len(in))
	for i, row := range in {
		out[i] = append([]float64(nil), row...)
	}
	return out
}

func hasReason(reasons []string, want string) bool {
	for _, reason := range reasons {
		if contains(reason, want) {
			return true
		}
	}
	return false
}

func isFiniteValue(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
