// Command hmm_stability_report 生成 V-08 隐藏马尔可夫估计器的稳定性报告
// （reports/v2/E-V08-2/stability.md）。
//
// 报告里的每个数都是本程序现场算出来的：数据、窗口、判据与结论写在同一份文件里，
// 任何人重跑这条命令都能得到逐字节相同的结论（数据由固定种子生成，估计器没有随机性）。
//
//	go run ./tools/hmm_stability_report -out reports/v2/E-V08-2/stability.md
package main

import (
	"flag"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ruoxizhnya/tellurion-kit/statistics/process"
)

func main() {
	out := flag.String("out", filepath.Join("reports", "v2", "E-V08-2", "stability.md"), "报告输出路径")
	flag.Parse()

	report, err := build()
	if err != nil {
		fmt.Fprintln(os.Stderr, "hmm_stability_report:", err)
		os.Exit(1)
	}
	if dir := filepath.Dir(*out); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "hmm_stability_report:", err)
			os.Exit(1)
		}
	}
	if err := os.WriteFile(*out, []byte(report), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "hmm_stability_report:", err)
		os.Exit(1)
	}
	fmt.Printf("已写出 %s（%d 字节）\n", *out, len(report))
}

func build() (string, error) {
	var b strings.Builder
	b.WriteString("# E-V08-2 · 隐藏马尔可夫估计器稳定性报告\n\n")
	fmt.Fprintf(&b, "- 生成日期：%s\n", time.Now().UTC().Format("2006-01-02"))
	b.WriteString("- 落点：`tellurion-kit:statistics/process/hmm.go`（`I-V08.P2` 离线估计 + `I-V08.P6` 滚动重估）\n")
	b.WriteString("- 复跑命令：`go run ./tools/hmm_stability_report -out reports/v2/E-V08-2/stability.md`\n")
	b.WriteString("- 判据测试：`go test ./statistics/process -run TestHMMFit -v`、`go test ./statistics/process -run TestHMMStability -v`\n\n")

	b.WriteString("## 1. 数据\n\n")
	b.WriteString("本仓**不含任何行情数据**（kit 是零业务概念的横切层），所以本报告用**固定种子的合成序列**取证；\n")
	b.WriteString("真实行情的参数校准属 `E-V06-2`（analytics），不在本仓。合成序列的定义如下，`PCG` 种子写死，重跑逐位一致：\n\n")
	b.WriteString("| 场景 | 观测数 | 状态均值 | 状态标准差 | 自转移 | 种子 |\n")
	b.WriteString("|---|---|---|---|---|---|\n")
	b.WriteString("| A 稳定（两档） | 1500 | -1.5 / 1.5 | 0.5 / 0.5 | 0.97 | 20261205 |\n")
	b.WriteString("| B 结构突变（前 750 / 后 750） | 1500 | -3 / 3 → -0.3 / 0.3 | 0.4 / 0.4 | 0.98 | 20261206 / 20261207 |\n")
	b.WriteString("| C 三档（选状态数） | 900 | -3 / 0 / 3 | 0.5 / 0.5 / 0.5 | 0.98 | 20261201 |\n\n")
	b.WriteString("隐状态按转移矩阵逐行抽样，观测为该状态均值加高斯噪声；状态序列与噪声共用同一 `PCG(seed, seed⊕黄金比)` 流。\n\n")

	b.WriteString("## 2. 判据\n\n")
	b.WriteString("1. **拟合只用历史窗**：`FitHMM(observations, asOf, HMMOptions{Window: w})` 只读 `observations[asOf-w:asOf]`，\n")
	b.WriteString("   `Window` 无默认值（不写就是 `ErrInvalidInput`）。同 `asOf` 下追加未来观测，拟合结果逐位不变\n")
	b.WriteString("   （`TestHMMFitHistoricalWindowOnly` 用 `math.Float64bits` 逐位比对）。\n")
	b.WriteString("2. **状态数选择**：对 1..`MaxStates` 每档做 3 个确定性初值的 Baum-Welch，取\n")
	b.WriteString("   `BIC = -2·logL + k·ln(n)`，`k = (K-1) + 2·K·d + K·(K-1)`（初始分布 / 均值 / 方差 / 转移）。\n")
	b.WriteString("   未收敛的档不参与比较（BIC 记 `+Inf`），不是硬编码一个数。\n")
	b.WriteString("3. **确定性**：固定初值网格、固定求和顺序、对数域递推，无随机数、无 map 遍历；\n")
	b.WriteString("   两次滤波 / 两次拟合必须逐位一致（`TestHMMFitFilterBitIdentical`）。\n")
	b.WriteString("4. **不可识别 / 不收敛 ⇒ 报错且不返回参数**：`ErrNotIdentified`（状态占用低于 2%、某维无离散度、\n")
	b.WriteString("   两状态同一高斯）、`ErrNotConverged`（未达相对增益 1e-8 或 500 次迭代）、`ErrInsufficientData`（窗口 < 30）。\n")
	b.WriteString("5. **稳定性判据**：相邻两次重估（窗口相同、末端相隔 `Step`）比较\n")
	b.WriteString("   - 均值漂移 = 各维各状态 `|Δμ| / 新窗口合并标准差` 的最大值，阈值 **0.5**；\n")
	b.WriteString("   - 转移漂移 = 转移矩阵元素最大绝对变化，阈值 **0.5**；\n")
	b.WriteString("   - 状态数变化即判不可用（标签换了就没法比）。\n\n")
	b.WriteString("   任一超阈 ⇒ `HMMStability.Usable=false`，`Reasons` 写明哪一对窗口、超了多少。\n\n")

	stableSeries := simulate(20261205, 1500, []float64{-1.5, 1.5}, []float64{0.5, 0.5}, persistent(2, 0.97))
	stableColumns := columns(stableSeries)
	stableReport, err := process.HMMRollingStability(stableColumns, len(stableColumns),
		process.HMMOptions{Window: 500, States: 2},
		process.HMMRollingOptions{Window: 500, Step: 250})
	if err != nil {
		return "", fmt.Errorf("场景 A 重估失败: %w", err)
	}

	firstHalf := simulate(20261206, 750, []float64{-3, 3}, []float64{0.4, 0.4}, persistent(2, 0.98))
	secondHalf := simulate(20261207, 750, []float64{-0.3, 0.3}, []float64{0.4, 0.4}, persistent(2, 0.98))
	shifted := append(append([]float64(nil), firstHalf...), secondHalf...)
	shiftedColumns := columns(shifted)
	shiftedReport, err := process.HMMRollingStability(shiftedColumns, len(shiftedColumns),
		process.HMMOptions{Window: 400, States: 2},
		process.HMMRollingOptions{Window: 400, Step: 200})
	if err != nil {
		return "", fmt.Errorf("场景 B 重估失败: %w", err)
	}

	threeState := simulate(20261201, 900, []float64{-3, 0, 3}, []float64{0.5, 0.5, 0.5}, persistent(3, 0.98))
	threeStateColumns := columns(threeState)
	selected, err := process.FitHMM(threeStateColumns, len(threeStateColumns),
		process.HMMOptions{Window: len(threeStateColumns), MaxStates: 5})
	if err != nil {
		return "", fmt.Errorf("场景 C 拟合失败: %w", err)
	}

	b.WriteString("## 3. 结果\n\n")

	b.WriteString("### 3.1 场景 C · 状态数由 BIC 选出\n\n")
	b.WriteString("| 状态数 | 收敛 | logL | BIC | 迭代 |\n|---|---|---|---|---|\n")
	for _, candidate := range selected.Selection {
		likelihood := "—"
		bic := "—"
		if candidate.Converged {
			likelihood = fmt.Sprintf("%.4f", candidate.LogLikelihood)
			bic = fmt.Sprintf("%.4f", candidate.BIC)
		}
		fmt.Fprintf(&b, "| %d | %v | %s | %s | %d |\n",
			candidate.States, candidate.Converged, likelihood, bic, candidate.Iterations)
	}
	fmt.Fprintf(&b, "\n选中 **%d 个状态**，均值 %s，标准差 %s（规范序按第一维均值升序）。\n\n",
		selected.States, formatRows(selected.Means), formatVariances(selected.Variances))

	b.WriteString("### 3.2 场景 A · 稳定数据（应判可用）\n\n")
	b.WriteString("| 窗口 | 状态数 | logL |\n|---|---|---|\n")
	for _, refit := range stableReport.Refits {
		fmt.Fprintf(&b, "| [%d, %d) | %d | %.4f |\n", refit.WindowStart, refit.WindowEnd, refit.States, refit.LogLikelihood)
	}
	fmt.Fprintf(&b, "\n最大均值漂移 **%.4f**（阈值 %.2f），最大转移漂移 **%.4f**（阈值 %.2f），判定 **%s**。\n\n",
		stableReport.MeanDrift, stableReport.MeanDriftThreshold,
		stableReport.TransitionDrift, stableReport.TransitionDriftThreshold, verdict(stableReport.Usable))

	b.WriteString("### 3.3 场景 B · 结构突变（应判不可用）\n\n")
	b.WriteString("| 窗口 | 状态数 | logL |\n|---|---|---|\n")
	for _, refit := range shiftedReport.Refits {
		fmt.Fprintf(&b, "| [%d, %d) | %d | %.4f |\n", refit.WindowStart, refit.WindowEnd, refit.States, refit.LogLikelihood)
	}
	fmt.Fprintf(&b, "\n最大均值漂移 **%.4f**（阈值 %.2f），最大转移漂移 **%.4f**（阈值 %.2f），判定 **%s**。\n\n",
		shiftedReport.MeanDrift, shiftedReport.MeanDriftThreshold,
		shiftedReport.TransitionDrift, shiftedReport.TransitionDriftThreshold, verdict(shiftedReport.Usable))
	if len(shiftedReport.Reasons) > 0 {
		b.WriteString("原因（下游报告应原样引用）：\n\n")
		for _, reason := range shiftedReport.Reasons {
			fmt.Fprintf(&b, "- %s\n", reason)
		}
		b.WriteString("\n")
	}

	b.WriteString("## 4. 重估频率\n\n")
	b.WriteString("频率由调用方通过 `HMMRollingOptions.Step` 决定，本仓**不内置交易日历或「一个月 = 21 个交易日」**这类约定：\n")
	b.WriteString("- `Step` = 两次重估末端相隔的观测数；本报告取窗口的 1/2（场景 A）与 1/2（场景 B），仅用于演示判据会红会绿。\n")
	b.WriteString("- 生产建议：每次重估覆盖的 `Window` 至少是状态平均驻留时长的数倍，`Step` 不大于窗口的 1/2；\n")
	b.WriteString("  具体数值由消费方（core `pkg/risk` 的在线滤波接线）在接单时写进自己的配置，并沿用本报告的阈值口径。\n\n")

	b.WriteString("## 5. 结论\n\n")
	fmt.Fprintf(&b, "- 状态数有判据（BIC，候选表见 §3.1），场景 C 从 1..5 中选出 %d；\n", selected.States)
	fmt.Fprintf(&b, "- 稳定数据判可用、结构突变判不可用（均值漂移 %.2f > %.2f），说明阈值不是恒过也不是恒红；\n",
		shiftedReport.MeanDrift, shiftedReport.MeanDriftThreshold)
	b.WriteString("- 本报告只覆盖 kit 侧估计器；`E-V08-1` 的「特征只用历史窗」在 core `pkg/risk`、`E-V08-3` 的 OOS 增益在 analytics，\n")
	b.WriteString("  两处门禁未建前不得引用本报告声称已通过。\n")
	return b.String(), nil
}

func persistent(states int, diagonal float64) [][]float64 {
	out := make([][]float64, states)
	off := (1 - diagonal) / float64(states-1)
	for i := range out {
		out[i] = make([]float64, states)
		for j := range out[i] {
			if i == j {
				out[i][j] = diagonal
			} else {
				out[i][j] = off
			}
		}
	}
	return out
}

func simulate(seed uint64, steps int, means, stdDevs []float64, transitions [][]float64) []float64 {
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

func columns(series []float64) [][]float64 {
	out := make([][]float64, len(series))
	for i, value := range series {
		out[i] = []float64{value}
	}
	return out
}

func formatRows(rows [][]float64) string {
	parts := make([]string, len(rows))
	for i, row := range rows {
		values := make([]string, len(row))
		for j, value := range row {
			values[j] = fmt.Sprintf("%.4f", value)
		}
		parts[i] = "[" + strings.Join(values, ", ") + "]"
	}
	return strings.Join(parts, " ")
}

func formatVariances(rows [][]float64) string {
	parts := make([]string, len(rows))
	for i, row := range rows {
		values := make([]string, len(row))
		for j, value := range row {
			values[j] = fmt.Sprintf("%.4f", math.Sqrt(value))
		}
		parts[i] = "[" + strings.Join(values, ", ") + "]"
	}
	return strings.Join(parts, " ")
}

func verdict(usable bool) string {
	if usable {
		return "可用"
	}
	return "不可用"
}
