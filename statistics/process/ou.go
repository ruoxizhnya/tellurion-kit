package process

import (
	"fmt"
	"math"
)

// OUFit is the estimated parameter set of an Ornstein–Uhlenbeck process
//
//	dX = MeanReversion·(LongRunMean − X)·dt + Volatility·dW
//
// sampled at a fixed step Dt.
type OUFit struct {
	// MeanReversion is θ (> 0): the speed at which X is pulled back to the
	// long-run mean, per unit time.
	MeanReversion float64 `json:"mean_reversion"`
	// LongRunMean is μ: the level X reverts to.
	LongRunMean float64 `json:"long_run_mean"`
	// Volatility is σ (per sqrt(unit time)).
	Volatility float64 `json:"volatility"`
	// Dt is the sampling step the fit was computed with.
	Dt float64 `json:"dt"`
	// SampleSize is the number of adjacent-point pairs used (len(series)-1).
	SampleSize int `json:"sample_size"`
	// LogLikelihood is the Gaussian log-likelihood of the transitions at the
	// fitted parameters, in its maximum-likelihood form (variance divisor n).
	LogLikelihood float64 `json:"log_likelihood"`

	// series is a copy of the input, retained for Diagnose and Residuals.
	series []float64
	ols    ar1Fit
}

// ar1Fit is the ordinary least-squares decomposition of x[i+1] on x[i]:
//
//	x[i+1] = intercept + coefficient·x[i] + e,  e ~ N(0, residualVariance)
type ar1Fit struct {
	coefficient      float64
	intercept        float64
	residualSquares  float64
	residualVariance float64 // divisor n-2, used for inference
	sumSquaresX      float64 // Σ(x[i] - meanX)²
	meanX            float64
	pairs            int
}

// FitOU estimates an Ornstein–Uhlenbeck process from a sampled series by
// regressing each point on its predecessor. The discrete transition of the
// exact solution is linear in X, so this recovers the continuous parameters
// without numerical integration:
//
//	b = exp(-θ·dt)   ⇒   θ = -ln(b)/dt
//	a = μ·(1 - b)    ⇒   μ = a/(1 - b)
//	Var(e) = σ²(1 - b²)/(2θ)   ⇒   σ = sqrt(2θ·Var(e)/(1 - b²))
//
// The estimator is only defined for 0 < b < 1, i.e. for a series that is
// stationary at the sampling step. A unit root (b ≥ 1, a random walk or an
// explosive series) or a sign-flipping coefficient (b ≤ 0) returns
// ErrNotIdentified rather than a fabricated θ.
//
// Errors: ErrInvalidInput for non-finite input or dt, ErrInsufficientData for
// fewer than minObservations pairs, and ErrNotIdentified as above (also for a
// constant series, whose autoregressive coefficient is undefined).
func FitOU(series []float64, dt float64) (OUFit, error) {
	if err := checkStep(dt); err != nil {
		return OUFit{}, err
	}
	if err := checkFinite("series", series); err != nil {
		return OUFit{}, err
	}
	if pairs := len(series) - 1; pairs < minObservations {
		return OUFit{}, fmt.Errorf("%w: Ornstein-Uhlenbeck needs at least %d point pairs, got %d",
			ErrInsufficientData, minObservations, pairs)
	}

	ols, err := fitAR1(series)
	if err != nil {
		return OUFit{}, err
	}
	reversion, mean, volatility, err := ouParameters(ols, dt)
	if err != nil {
		return OUFit{}, err
	}

	return OUFit{
		MeanReversion: reversion,
		LongRunMean:   mean,
		Volatility:    volatility,
		Dt:            dt,
		SampleSize:    ols.pairs,
		LogLikelihood: gaussianLogLikelihood(ols.residualSquares/float64(ols.pairs), ols.pairs),
		series:        append([]float64(nil), series...),
		ols:           ols,
	}, nil
}

// Residuals returns the standardized one-step innovations
// (x[i+1] - a - b·x[i]) / sd(e). The slice is a fresh copy.
func (f OUFit) Residuals() []float64 {
	if len(f.series) < 2 || !(f.ols.residualVariance > 0) {
		return nil
	}
	sd := math.Sqrt(f.ols.residualVariance)
	out := make([]float64, 0, len(f.series)-1)
	for i := 1; i < len(f.series); i++ {
		out = append(out, (f.series[i]-f.ols.intercept-f.ols.coefficient*f.series[i-1])/sd)
	}
	return out
}

// fitAR1 runs the ordinary least-squares regression behind FitOU.
func fitAR1(series []float64) (ar1Fit, error) {
	pairs := len(series) - 1
	var sumX, sumY float64
	for i := 0; i < pairs; i++ {
		sumX += series[i]
		sumY += series[i+1]
	}
	meanX := sumX / float64(pairs)
	meanY := sumY / float64(pairs)

	var sumSquaresX, sumProducts float64
	for i := 0; i < pairs; i++ {
		dx := series[i] - meanX
		sumSquaresX += dx * dx
		sumProducts += dx * (series[i+1] - meanY)
	}
	if !(sumSquaresX > 0) || !isFinite(sumSquaresX) {
		return ar1Fit{}, fmt.Errorf("%w: the series has no dispersion, so the autoregressive coefficient is undefined",
			ErrNotIdentified)
	}

	coefficient := sumProducts / sumSquaresX
	intercept := meanY - coefficient*meanX

	var residualSquares float64
	for i := 0; i < pairs; i++ {
		e := series[i+1] - (intercept + coefficient*series[i])
		residualSquares += e * e
	}
	var residualVariance float64
	if pairs > 2 {
		residualVariance = residualSquares / float64(pairs-2)
	}

	return ar1Fit{
		coefficient:      coefficient,
		intercept:        intercept,
		residualSquares:  residualSquares,
		residualVariance: residualVariance,
		sumSquaresX:      sumSquaresX,
		meanX:            meanX,
		pairs:            pairs,
	}, nil
}

// ouParameters converts the AR(1) decomposition into continuous parameters.
func ouParameters(ols ar1Fit, dt float64) (reversion, mean, volatility float64, err error) {
	b := ols.coefficient
	if !(b > 0 && b < 1) {
		return 0, 0, 0, fmt.Errorf("%w: the autoregressive coefficient %.6f (= exp(-θ·dt) at dt=%v) is outside (0,1); "+
			"the series is not mean reverting at this sampling step", ErrNotIdentified, b, dt)
	}

	reversion = -math.Log(b) / dt
	mean = ols.intercept / (1 - b)
	variance := 2 * reversion * ols.residualVariance / (1 - b*b)
	if !(variance > 0) || !isFinite(variance) {
		return 0, 0, 0, fmt.Errorf("%w: the implied diffusion variance %.6g is not positive and finite",
			ErrNotIdentified, variance)
	}
	return reversion, mean, math.Sqrt(variance), nil
}
