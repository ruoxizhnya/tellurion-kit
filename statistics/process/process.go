package process

import (
	"errors"
	"fmt"
	"math"
)

// Sentinel errors. Callers branch on these with errors.Is; each wraps the
// concrete cause in its message so a report can quote the number that failed.
var (
	// ErrInvalidInput reports input that cannot be interpreted at all: a
	// non-finite value, a non-positive price, or a non-positive time step.
	ErrInvalidInput = errors.New("process: invalid input")
	// ErrInsufficientData reports a sample too short for the estimate to
	// carry the diagnostics that must accompany it.
	ErrInsufficientData = errors.New("process: insufficient observations")
	// ErrNotIdentified reports a well-formed sample from which the requested
	// parameters cannot be recovered (no dispersion, unit root, explosive).
	ErrNotIdentified = errors.New("process: parameters not identified")
	// ErrNotConverged reports an iterative estimator that did not reach its
	// tolerance. No parameters are returned: a half-converged fit is not a fit.
	ErrNotConverged = errors.New("process: estimator did not converge")
)

// minObservations is the smallest sample this package will estimate from.
// Below it the residual autocorrelation check has too few lags to mean
// anything, so a fit would ship a verdict nobody can defend.
const minObservations = 30

// checkStep validates the sampling step.
func checkStep(dt float64) error {
	if !isFinite(dt) || dt <= 0 {
		return fmt.Errorf("%w: time step must be finite and > 0, got %v", ErrInvalidInput, dt)
	}
	return nil
}

// checkFinite validates that a series holds only finite values.
func checkFinite(name string, values []float64) error {
	for i, v := range values {
		if !isFinite(v) {
			return fmt.Errorf("%w: %s[%d] is not finite (%v)", ErrInvalidInput, name, i, v)
		}
	}
	return nil
}

// checkPositive validates that a series holds only strictly positive values.
func checkPositive(name string, values []float64) error {
	for i, v := range values {
		if v <= 0 {
			return fmt.Errorf("%w: %s[%d] must be > 0, got %v", ErrInvalidInput, name, i, v)
		}
	}
	return nil
}

// isFinite reports whether v is neither NaN nor an infinity.
func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// sampleMeanStdDev returns the mean and the Bessel-corrected (n-1) standard
// deviation of values. Both are 0 for fewer than 2 elements.
func sampleMeanStdDev(values []float64) (mean, stdDev float64) {
	n := len(values)
	if n < 2 {
		return 0, 0
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	mean = sum / float64(n)
	var sumSquares float64
	for _, v := range values {
		d := v - mean
		sumSquares += d * d
	}
	return mean, math.Sqrt(sumSquares / float64(n-1))
}

// standardize returns (v - mean) / stdDev for every element.
func standardize(values []float64, mean, stdDev float64) []float64 {
	out := make([]float64, len(values))
	for i, v := range values {
		out[i] = (v - mean) / stdDev
	}
	return out
}

// gaussianLogLikelihood returns the Gaussian log-likelihood of n observations
// whose variance is given in its maximum-likelihood form (divisor n, not n-1).
func gaussianLogLikelihood(variance float64, n int) float64 {
	return -0.5 * float64(n) * (math.Log(2*math.Pi*variance) + 1)
}

// sumOfSquares returns the sum of squared deviations from mean.
func sumOfSquares(values []float64, mean float64) float64 {
	var sum float64
	for _, v := range values {
		d := v - mean
		sum += d * d
	}
	return sum
}
