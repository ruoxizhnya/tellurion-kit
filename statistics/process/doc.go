// Package process provides parameter estimators for the four stochastic
// processes the v2.0 design names (V-06): geometric Brownian motion and
// Ornstein–Uhlenbeck here, with the same error/result contract reserved for
// the Hawkes and HMM slices.
//
// Design rules:
//
//  1. Pure numbers, no domain semantics. Every estimate is a float64 in the
//     caller's own units; the sampling step `dt` is always an explicit
//     argument (there is no built-in annualization window, trading calendar,
//     or return convention). Callers decide what one step means.
//
//  2. Closed-form estimates only. GBM and OU have exact Gaussian
//     maximum-likelihood estimators on the sampled series, so this package
//     runs no iterative solver and therefore has no step-size tuning: the
//     same input always yields the same output.
//
//  3. Non-identifiable inputs are errors, never plausible-looking numbers.
//     A constant series, a random walk (unit root), or an explosive series
//     returns ErrNotIdentified instead of a fabricated mean-reversion speed.
//
//  4. Diagnostics are a separate, explicit call (Fit… then Diagnose). A fit
//     is a number set; whether that number set may be used is a judgement
//     (`Diagnostics.Usable`), and the judgement carries its reasons in plain
//     text so a report can quote them instead of guessing.
//
// The package is consumable straight from the numeric layer: every result
// struct is JSON-tagged and holds only float64/int fields plus, in the
// diagnostics, the interval / autocorrelation / stability evidence that
// produced the verdict.
package process
