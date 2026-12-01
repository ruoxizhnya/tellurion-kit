package process

import (
	"fmt"
	"math"
)

const (
	// intervalZ is the two-sided 95% standard-normal quantile.
	intervalZ = 1.959963984540054
	// normalQuantile95 is the one-sided 95% standard-normal quantile, used by
	// the chi-square approximation below.
	normalQuantile95 = 1.6448536269514722
	// diagnosticLags is the maximum number of residual autocorrelation lags
	// the Ljung-Box statistic is accumulated over.
	diagnosticLags = 10
	// stabilitySigmaThreshold is how many combined standard errors the two
	// half-sample estimates may differ by before the fit is called unstable.
	stabilitySigmaThreshold = 3.0
)

// ParameterInterval is the point estimate of one parameter together with its
// asymptotic 95% confidence interval.
type ParameterInterval struct {
	// Name is the parameter's name in the fit: "drift", "volatility",
	// "mean_reversion" or "long_run_mean".
	Name string `json:"name"`
	// Estimate is the fitted value.
	Estimate float64 `json:"estimate"`
	// StdErr is the asymptotic standard error of Estimate.
	StdErr float64 `json:"std_err"`
	// Lower and Upper bound the 95% interval, Estimate ± 1.96·StdErr.
	Lower float64 `json:"lower"`
	Upper float64 `json:"upper"`
}

// Autocorrelation is the Ljung-Box check on the standardized residuals.
type Autocorrelation struct {
	// Lags lists the tested lags (1..k).
	Lags []int `json:"lags"`
	// Values holds the sample autocorrelation at each lag, same order as Lags.
	Values []float64 `json:"values"`
	// Statistic is the Ljung-Box Q statistic.
	Statistic float64 `json:"statistic"`
	// Critical is the 95% chi-square critical value for len(Lags) degrees of
	// freedom (Wilson–Hilferty approximation, see chiSquareCritical95).
	Critical float64 `json:"critical_value"`
	// Pass is true only when Statistic ≤ Critical: residual structure that
	// the model failed to explain makes the estimate unusable as a summary.
	Pass bool `json:"pass"`
}

// Stability compares the estimate made on the first half of the sample with
// the one made on the second half.
type Stability struct {
	// Parameter is the parameter that was compared.
	Parameter string `json:"parameter"`
	// FirstHalf and SecondHalf are the two sub-sample estimates.
	FirstHalf  float64 `json:"first_half"`
	SecondHalf float64 `json:"second_half"`
	// GapInSEs is |FirstHalf - SecondHalf| divided by the combined standard
	// error of the two sub-sample estimates. NaN means a sub-sample estimate
	// was not available at all.
	GapInSEs float64 `json:"gap_in_standard_errors"`
	// Pass is true only when GapInSEs ≤ stabilitySigmaThreshold.
	Pass bool `json:"pass"`
}

// Diagnostics is the usability verdict for one fit. Usable is true only when
// every interval is finite, the residuals show no significant autocorrelation,
// and the two half-sample estimates agree.
type Diagnostics struct {
	// Usable is the single answer callers branch on.
	Usable bool `json:"usable"`
	// Reasons lists, in plain text, why Usable is false. Empty when usable.
	Reasons []string `json:"reasons,omitempty"`
	// Intervals holds the 95% interval of every fitted parameter.
	Intervals []ParameterInterval `json:"intervals"`
	// Autocorrelation is the residual Ljung-Box check.
	Autocorrelation Autocorrelation `json:"autocorrelation"`
	// Stability is the split-half agreement check.
	Stability Stability `json:"stability"`
}

// Diagnose returns the usability verdict for a geometric Brownian motion fit.
// The parameters of interest are the drift and the volatility; stability is
// checked on the volatility, which is the parameter a downstream path
// generator actually consumes.
func (f GBMFit) Diagnose() Diagnostics {
	if f.SampleSize < minObservations || len(f.returns) != f.SampleSize {
		return unavailable("the fit carries no sample; call FitGBM before Diagnose")
	}

	n := float64(f.SampleSize)
	// Var(mean) = s²/n and Var(s) ≈ s²/(2(n-1)) for normal log-returns;
	// the two are independent, so μ = mean/dt + σ²/2 propagates as
	// Var(μ) = Var(mean)/dt² + (s/dt)²·Var(s).
	seMean := f.stdDevReturn / math.Sqrt(n)
	seStdDev := f.stdDevReturn / math.Sqrt(2*(n-1))
	seDrift := math.Hypot(seMean/f.Dt, f.stdDevReturn/f.Dt*seStdDev)
	seVolatility := seStdDev / math.Sqrt(f.Dt)

	return finalize(Diagnostics{
		Intervals: []ParameterInterval{
			newInterval("drift", f.Drift, seDrift),
			newInterval("volatility", f.Volatility, seVolatility),
		},
		Autocorrelation: autocorrelationOf(f.Residuals()),
		Stability:       gbmStability(f.returns, f.Dt),
	})
}

// Diagnose returns the usability verdict for an Ornstein–Uhlenbeck fit. The
// parameters of interest are the mean-reversion speed, the long-run mean and
// the volatility; stability is checked on the mean-reversion speed, because
// that is the parameter a regime filter actually consumes.
func (f OUFit) Diagnose() Diagnostics {
	if f.SampleSize < minObservations || len(f.series) != f.SampleSize+1 {
		return unavailable("the fit carries no sample; call FitOU before Diagnose")
	}

	seReversion, seMean, seVolatility, err := ouStdErrors(f.ols, f.Dt)
	if err != nil {
		return unavailable(err.Error())
	}

	return finalize(Diagnostics{
		Intervals: []ParameterInterval{
			newInterval("mean_reversion", f.MeanReversion, seReversion),
			newInterval("long_run_mean", f.LongRunMean, seMean),
			newInterval("volatility", f.Volatility, seVolatility),
		},
		Autocorrelation: autocorrelationOf(f.Residuals()),
		Stability:       ouStability(f.series, f.Dt),
	})
}

// ouStdErrors propagates the AR(1) regression covariance to the continuous
// parameters. Under normality the residual variance is independent of the
// coefficients (a) and (b), and Var(a) / Cov(a,b) follow from the regression:
//
//	Var(b) = s²/Sxx,  Var(a) = s²(1/n + x̄²/Sxx),  Cov(a,b) = -x̄·Var(b)
func ouStdErrors(ols ar1Fit, dt float64) (seReversion, seMean, seVolatility float64, err error) {
	b := ols.coefficient
	if !(b > 0 && b < 1) || !(ols.residualVariance > 0) || !(ols.sumSquaresX > 0) {
		return 0, 0, 0, fmt.Errorf("the fit has no usable regression decomposition; call FitOU before Diagnose")
	}

	n := float64(ols.pairs)
	residualVariance := ols.residualVariance
	varB := residualVariance / ols.sumSquaresX
	varA := residualVariance * (1/n + ols.meanX*ols.meanX/ols.sumSquaresX)
	covAB := -ols.meanX * varB

	// θ = -ln(b)/dt.
	seReversion = math.Sqrt(varB) / (b * dt)

	// μ = a/(1-b): dμ/da = 1/(1-b), dμ/db = a/(1-b)².
	oneMinusB := 1 - b
	dMeanB := ols.intercept / (oneMinusB * oneMinusB)
	varMean := varA/(oneMinusB*oneMinusB) +
		dMeanB*dMeanB*varB +
		2*dMeanB*covAB/oneMinusB
	if !(varMean > 0) {
		return 0, 0, 0, fmt.Errorf("the long-run-mean variance is not positive")
	}
	seMean = math.Sqrt(varMean)

	// σ² = 2θ(b)·s²/(1-b²): propagate Var(s²) = 2s⁴/(n-2) and Var(b).
	reversion := -math.Log(b) / dt
	dThetaDb := -1 / (b * dt)
	oneMinusB2 := 1 - b*b
	variance := 2 * reversion * residualVariance / oneMinusB2
	dVarianceDs2 := 2 * reversion / oneMinusB2
	dVarianceDb := 2 * residualVariance * (dThetaDb*oneMinusB2 + reversion*2*b) / (oneMinusB2 * oneMinusB2)
	varResidualVariance := 2 * residualVariance * residualVariance / (n - 2)
	varVariance := dVarianceDs2*dVarianceDs2*varResidualVariance + dVarianceDb*dVarianceDb*varB
	if !(variance > 0) || !(varVariance > 0) {
		return 0, 0, 0, fmt.Errorf("the volatility variance is not positive")
	}
	seVolatility = math.Sqrt(varVariance) / (2 * math.Sqrt(variance))

	return seReversion, seMean, seVolatility, nil
}

// autocorrelationOf runs the Ljung-Box test on a residual series. The lag
// count is capped by both diagnosticLags and one fifth of the sample, so short
// samples are tested at fewer lags rather than not at all.
func autocorrelationOf(residuals []float64) Autocorrelation {
	n := len(residuals)
	lags := lagCount(n)
	out := Autocorrelation{
		Lags:     make([]int, lags),
		Values:   make([]float64, lags),
		Critical: chiSquareCritical95(lags),
	}

	mean, _ := sampleMeanStdDev(residuals)
	denominator := sumOfSquares(residuals, mean)
	if !(denominator > 0) {
		out.Statistic = math.NaN()
		return out
	}

	var accumulated float64
	for k := 1; k <= lags; k++ {
		var numerator float64
		for i := k; i < n; i++ {
			numerator += (residuals[i] - mean) * (residuals[i-k] - mean)
		}
		rho := numerator / denominator
		out.Lags[k-1] = k
		out.Values[k-1] = rho
		accumulated += rho * rho / float64(n-k)
	}
	out.Statistic = float64(n) * float64(n+2) * accumulated
	out.Pass = isFinite(out.Statistic) && out.Statistic <= out.Critical
	return out
}

// lagCount returns the number of autocorrelation lags tested for a sample of
// n residuals: at most diagnosticLags, at most n/5, at least 1.
func lagCount(n int) int {
	lags := n / 5
	if lags > diagnosticLags {
		lags = diagnosticLags
	}
	if lags < 1 {
		lags = 1
	}
	return lags
}

// chiSquareCritical95 returns the 95% quantile of the chi-square distribution
// with df degrees of freedom, via the Wilson–Hilferty approximation
//
//	χ²(p) ≈ df·(1 - 2/(9df) + z_p·sqrt(2/(9df)))³
//
// The approximation is accurate to a few percent at df=1 and better above;
// TestChiSquareCritical95 pins it against the published table.
func chiSquareCritical95(df int) float64 {
	if df <= 0 {
		return 0
	}
	d := float64(df)
	term := 1 - 2/(9*d) + normalQuantile95*math.Sqrt(2/(9*d))
	return d * term * term * term
}

// gbmStability compares the volatility estimated on each half of the sample.
func gbmStability(returns []float64, dt float64) Stability {
	mid := len(returns) / 2
	first, seFirst, okFirst := halfVolatility(returns[:mid], dt)
	second, seSecond, okSecond := halfVolatility(returns[mid:], dt)
	return stabilityOf("volatility", first, seFirst, second, seSecond, okFirst && okSecond)
}

// halfVolatility returns the volatility of one sub-sample and its standard
// error. dt only scales the value; the gap in standard errors is invariant.
func halfVolatility(returns []float64, dt float64) (volatility, stdErr float64, ok bool) {
	if len(returns) < 3 {
		return 0, 0, false
	}
	_, stdDev := sampleMeanStdDev(returns)
	if !(stdDev > 0) {
		return 0, 0, false
	}
	scale := math.Sqrt(dt)
	return stdDev / scale, stdDev / math.Sqrt(2*float64(len(returns)-1)) / scale, true
}

// ouStability compares the mean-reversion speed estimated on each half.
func ouStability(series []float64, dt float64) Stability {
	mid := len(series) / 2
	first, seFirst, okFirst := halfReversion(series[:mid], dt)
	second, seSecond, okSecond := halfReversion(series[mid:], dt)
	return stabilityOf("mean_reversion", first, seFirst, second, seSecond, okFirst && okSecond)
}

// halfReversion re-estimates the mean-reversion speed on one sub-sample.
func halfReversion(series []float64, dt float64) (reversion, stdErr float64, ok bool) {
	if len(series)-1 < minObservations {
		return 0, 0, false
	}
	ols, err := fitAR1(series)
	if err != nil {
		return 0, 0, false
	}
	reversion, _, _, err = ouParameters(ols, dt)
	if err != nil {
		return 0, 0, false
	}
	stdErr, _, _, err = ouStdErrors(ols, dt)
	if err != nil {
		return 0, 0, false
	}
	return reversion, stdErr, true
}

// stabilityOf builds the split-half comparison shared by both models.
func stabilityOf(name string, first, seFirst, second, seSecond float64, ok bool) Stability {
	out := Stability{Parameter: name, FirstHalf: first, SecondHalf: second, GapInSEs: math.NaN()}
	if !ok {
		return out
	}
	combined := math.Hypot(seFirst, seSecond)
	if !(combined > 0) {
		return out
	}
	out.GapInSEs = math.Abs(first-second) / combined
	out.Pass = isFinite(out.GapInSEs) && out.GapInSEs <= stabilitySigmaThreshold
	return out
}

// newInterval builds a 95% interval around an estimate.
func newInterval(name string, estimate, stdErr float64) ParameterInterval {
	return ParameterInterval{
		Name:     name,
		Estimate: estimate,
		StdErr:   stdErr,
		Lower:    estimate - intervalZ*stdErr,
		Upper:    estimate + intervalZ*stdErr,
	}
}

// unavailable builds a verdict for a fit that carries no usable sample.
func unavailable(reason string) Diagnostics {
	return Diagnostics{Reasons: []string{reason}}
}

// finalize turns the evidence into the single Usable flag plus its reasons.
func finalize(diag Diagnostics) Diagnostics {
	diag.Reasons = nil
	for _, interval := range diag.Intervals {
		if !isFinite(interval.StdErr) || interval.StdErr <= 0 ||
			!isFinite(interval.Lower) || !isFinite(interval.Upper) {
			diag.Reasons = append(diag.Reasons,
				fmt.Sprintf("the 95%% interval of %s is not finite (std_err=%.6g)", interval.Name, interval.StdErr))
		}
	}
	if !diag.Autocorrelation.Pass {
		diag.Reasons = append(diag.Reasons,
			fmt.Sprintf("residual autocorrelation: Ljung-Box %.3f exceeds the critical value %.3f at lags 1..%d",
				diag.Autocorrelation.Statistic, diag.Autocorrelation.Critical, len(diag.Autocorrelation.Lags)))
	}
	if !diag.Stability.Pass {
		if math.IsNaN(diag.Stability.GapInSEs) {
			diag.Reasons = append(diag.Reasons,
				fmt.Sprintf("stability: half-sample %s estimate is not available", diag.Stability.Parameter))
		} else {
			diag.Reasons = append(diag.Reasons,
				fmt.Sprintf("stability: %s differs by %.2f standard errors between halves, threshold %.1f",
					diag.Stability.Parameter, diag.Stability.GapInSEs, stabilitySigmaThreshold))
		}
	}
	diag.Usable = len(diag.Reasons) == 0
	return diag
}
