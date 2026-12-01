package main

import (
	"math"
	"strings"
	"testing"
)

// TestBuildReport 断言报告真的由现场计算产生：状态数由 BIC 选出、稳定场景判可用、
// 突变场景判不可用并带出原因。没有这条，报告退化成一段静态 markdown 也没人发现。
func TestBuildReport(t *testing.T) {
	report, err := build()
	if err != nil {
		t.Fatalf("生成报告失败：%v", err)
	}
	for _, want := range []string{
		"# E-V08-2",
		"## 2. 判据",
		"选中 **3 个状态**",
		"判定 **可用**",
		"判定 **不可用**",
		"emission means moved",
	} {
		if !strings.Contains(report, want) {
			t.Fatalf("报告缺少 %q，实际内容：\n%s", want, report)
		}
	}
	if strings.Count(report, "| [") < 5 {
		t.Fatalf("报告里的重估窗口行太少，疑似没有真跑：\n%s", report)
	}
}

func TestSimulateIsReproducible(t *testing.T) {
	means := []float64{-1, 1}
	stdDevs := []float64{0.5, 0.5}
	transitions := persistent(2, 0.97)
	first := simulate(7, 200, means, stdDevs, transitions)
	second := simulate(7, 200, means, stdDevs, transitions)
	for i := range first {
		if math.Float64bits(first[i]) != math.Float64bits(second[i]) {
			t.Fatalf("同种子第 %d 个观测不一致：%v vs %v", i, first[i], second[i])
		}
	}
	if other := simulate(8, 200, means, stdDevs, transitions); math.Float64bits(other[0]) == math.Float64bits(first[0]) {
		t.Fatalf("不同种子给出了同一个首观测（%v），合成数据没有区分度", first[0])
	}
}

func TestPersistentRowsAreStochastic(t *testing.T) {
	for _, states := range []int{2, 3, 5} {
		matrix := persistent(states, 0.9)
		for i, row := range matrix {
			var sum float64
			for _, p := range row {
				sum += p
			}
			if math.Abs(sum-1) > 1e-12 {
				t.Fatalf("%d 状态转移矩阵第 %d 行和 = %v，不是 1", states, i, sum)
			}
			if row[i] != 0.9 {
				t.Fatalf("%d 状态的第 %d 个对角元 = %v，期望 0.9", states, i, row[i])
			}
		}
	}
}

func TestColumnsAndFormatting(t *testing.T) {
	series := []float64{1, 2, 3}
	rows := columns(series)
	if len(rows) != 3 || len(rows[0]) != 1 || rows[2][0] != 3 {
		t.Fatalf("单列构造不对：%v", rows)
	}
	if got := formatRows([][]float64{{-1.5}, {2}}); !strings.Contains(got, "-1.5000") {
		t.Fatalf("均值格式化不对：%q", got)
	}
	if got := formatVariances([][]float64{{4}}); !strings.Contains(got, "2.0000") {
		t.Fatalf("标准差格式化不对：%q", got)
	}
	if verdict(true) != "可用" || verdict(false) != "不可用" {
		t.Fatalf("判定文案不对：%q / %q", verdict(true), verdict(false))
	}
}
