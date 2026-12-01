// Package process provides parameter estimators for the stochastic processes
// the v2.0 design names (V-06, V-08): geometric Brownian motion, the
// Ornstein–Uhlenbeck process and a Gaussian hidden Markov model, with the same
// error/result contract reserved for the Hawkes slice.
//
// Design rules:
//
//  1. Pure numbers, no domain semantics. Every estimate is a float64 in the
//     caller's own units; the sampling step `dt` is always an explicit
//     argument (there is no built-in annualization window, trading calendar,
//     or return convention). Callers decide what one step means.
//
//  2. Closed-form estimates where a closed form exists, a deterministic
//     iteration where it does not. GBM and OU have exact Gaussian
//     maximum-likelihood estimators on the sampled series, so those fits run no
//     iterative solver. The hidden Markov fit (FitHMM) has no closed form, so it
//     runs Baum-Welch expectation maximisation instead: fixed initialisation
//     grid, fixed summation order, log-space recursions, no random numbers and
//     no map traversal. Same window and options out, same bits out — a fit made
//     for one date stays identical when later data arrives.
//
//  3. Every fit sees a historical window, never the full sample. The window is
//     an explicit argument (HMMOptions.Window plus the as-of index), so "fit on
//     everything up to today" is a decision the caller writes down rather than
//     one the library makes silently.
//
//  4. Non-identifiable or non-converged inputs are errors, never
//     plausible-looking numbers. A constant series, a random walk (unit root),
//     an explosive series, a collapsed hidden state or an iteration that missed
//     its tolerance returns ErrNotIdentified / ErrNotConverged instead of a
//     parameter set.
//
//  5. Diagnostics are a separate, explicit call (Fit… then Diagnose, or
//     HMMRollingStability for the re-estimation drift check). A fit is a number
//     set; whether that number set may be used is a judgement
//     (Diagnostics.Usable / HMMStability.Usable), and the judgement carries its
//     reasons in plain text so a report can quote them instead of guessing.
//
// The package is consumable straight from the numeric layer: every result
// struct is JSON-tagged and holds only float64/int fields plus, in the
// diagnostics, the interval / autocorrelation / stability evidence that
// produced the verdict.
package process
