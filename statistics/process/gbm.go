package process

import (
	"fmt"
	"math"

	"github.com/ruoxizhnya/tellurion-kit/statistics"
)

// GBMFit is the estimated parameter set of a geometric Brownian motion
//
//	dS = Drift·S·dt + Volatility·S·dW
//
// sampled at a fixed step Dt. Drift is expressed per unit of time and
// Volatility per square root of a unit of time, matching the caller's Dt.
type GBMFit struct {
	// Drift is the instantaneous drift μ (per unit time).
	Drift float64 `json:"drift"`
	// Volatility is the diffusion coefficient σ (per sqrt(unit time)).
	Volatility float64 `json:"volatility"`
	// Dt is the sampling step the fit was computed with.
	Dt float64 `json:"dt"`
	// SampleSize is the number of log-returns used (len(prices)-1).
	SampleSize int `json:"sample_size"`
	// LogLikelihood is the Gaussian log-likelihood of the log-returns at the
	// fitted parameters, in its maximum-likelihood form (variance divisor n).
	// Compare models on the same sample only.
	LogLikelihood float64 `json:"log_likelihood"`

	// returns is retained so Diagnose and Residuals need no second argument.
	returns      []float64
	meanReturn   float64
	stdDevReturn float64
}

// FitGBM estimates the drift and volatility of a geometric Brownian motion
// from a strictly positive sampled series (prices in the caller's units).
//
// The estimator is the closed-form Gaussian maximum likelihood on the
// log-returns r[i] = ln(prices[i+1]/prices[i]):
//
//	σ = s / sqrt(dt)          (s = Bessel-corrected stddev of r)
//	μ = mean(r)/dt + σ²/2
//
// The σ²/2 term is not optional: it converts the expected log-return into the
// expected arithmetic drift, and dropping it biases μ downward by exactly σ²/2.
//
// Errors: ErrInvalidInput for a non-positive price or dt, ErrInsufficientData
// below minObservations returns, and ErrNotIdentified when the log-returns have
// no dispersion (a flat series identifies neither drift nor volatility).
func FitGBM(prices []float64, dt float64) (GBMFit, error) {
	if err := checkStep(dt); err != nil {
		return GBMFit{}, err
	}
	if err := checkFinite("prices", prices); err != nil {
		return GBMFit{}, err
	}
	if err := checkPositive("prices", prices); err != nil {
		return GBMFit{}, err
	}

	returns := statistics.LogReturns(prices)
	n := len(returns)
	if n < minObservations {
		return GBMFit{}, fmt.Errorf("%w: geometric Brownian motion needs at least %d log-returns, got %d",
			ErrInsufficientData, minObservations, n)
	}

	mean, stdDev := sampleMeanStdDev(returns)
	if !(stdDev > 0) || !isFinite(stdDev) {
		return GBMFit{}, fmt.Errorf("%w: log-returns have no dispersion, drift and volatility are not separately identifiable",
			ErrNotIdentified)
	}

	volatility := stdDev / math.Sqrt(dt)
	sumSquares := sumOfSquares(returns, mean)
	return GBMFit{
		Drift:         mean/dt + volatility*volatility/2,
		Volatility:    volatility,
		Dt:            dt,
		SampleSize:    n,
		LogLikelihood: gaussianLogLikelihood(sumSquares/float64(n), n),
		returns:       returns,
		meanReturn:    mean,
		stdDevReturn:  stdDev,
	}, nil
}

// Residuals returns the standardized log-returns (r - mean)/stddev, i.e. the
// innovations the fit assumes to be i.i.d. standard normal. The slice is a
// fresh copy; mutating it does not touch the fit.
func (f GBMFit) Residuals() []float64 {
	if len(f.returns) == 0 || !(f.stdDevReturn > 0) {
		return nil
	}
	return standardize(f.returns, f.meanReturn, f.stdDevReturn)
}
