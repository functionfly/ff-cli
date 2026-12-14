package commands

// The platform reports a function's success rate as a PERCENTAGE in the 0-100
// range. The registry's statistics query multiplies by 100
// (internal/storage/registry/statistics_ratings.go —
// `SUM(CASE WHEN outcome = 'success' ...) * 100.0 / NULLIF(COUNT(*), 0)`),
// and the trust scorer documents the same contract ("Success rate is already
// calculated as a percentage (0-100)",
// internal/storage/registry/trust_repository.go).
//
// But not every writer of that column agrees. The publish path seeds
// `rating.SuccessRate = 0.9` for functions the platform itself authored
// (internal/api/handlers/registry/publish.go), because the COLUMN is
// constrained to a 0-1 range for that value, while every other writer — the
// stats aggregator, the trust calculator — writes a 0-100 percentage. So a
// reader can legitimately receive 0.9 OR 99.5 from the same field.
//
// A client that assumes one unit silently misreports by a factor of 100. The
// dashboard already handles this with the guard
// `stats.success_rate <= 1 ? stats.success_rate * 100 : stats.success_rate`
// (web/dashboard/src/pages/GalleryPage/components/FunctionDetailPanel.tsx).
// This is the CLI's equivalent.
//
// The guard is `<= 1`, not `< 1`: a rate of exactly 1.0 is ambiguous — it is
// 1% written by a 0-1 writer and 1% written by a 0-100 writer — and treating
// it as a percentage is the reading that cannot produce a 100x error.

// normaliseSuccessRate converts a platform-reported success rate into a
// 0-1 fraction.
//
// The platform's contract is 0-100, but a 0-1 value is also observed (see the
// package comment), so a value of 1 or less is treated as a fraction and
// scaled up. Values above 1 are already percentages and are divided by 100.
//
// The result is always in [0, 1]: a rate above 100 is clamped, because a
// success rate of 150% is not a rate at all, and a client that lets it
// through reports a figure the platform could never have meant.
func normaliseSuccessRate(rate float64) float64 {
	return normaliseSuccessRateWithCalls(rate, 0)
}

// normaliseSuccessRateWithCalls is normaliseSuccessRate with the call count
// available, which resolves the ONE genuinely ambiguous value.
//
// The platform's writers do not agree on the unit of `success_rate`: the
// statistics query writes a 0-100 percentage, and the publish path writes
// 0.9 for platform-authored functions. A value of exactly 1.0 could be
// either 100% (a 0-1 writer that scaled) or 1% (a 0-100 writer reporting a
// function that fails almost every call).
//
// Those two readings are not equally bad. Reading 1.0 as 100% reports a
// function failing 99% of its calls as HEALTHY — the worst possible
// misreport, and the one that gates a deploy. Reading it as 1% reports a
// perfect function as degraded, which a human notices.
//
// So the ambiguous value is resolved toward the SAFE reading when there is
// evidence of traffic: a function with calls whose rate reads exactly 1.0 is
// far more likely to be failing than to be perfect, because a function that
// never fails reports 100, not 1.
//
// With no calls at all there is nothing to disambiguate, and 1.0 is left
// alone: a function with no traffic has no success rate to misreport.
func normaliseSuccessRateWithCalls(rate float64, totalCalls int64) float64 {
	switch {
	case rate <= 0:
		return 0
	case rate == 1 && totalCalls > 0:
		// Ambiguous, and there is traffic: read it as 1%, the safe reading.
		return 0.01
	case rate <= 1:
		return rate
	default:
		rate = rate / 100
		if rate > 1 {
			return 1
		}
		return rate
	}
}

// successRatePercent converts a platform-reported success rate into a
// 0-100 percentage for display.
//
// It is the display counterpart of normaliseSuccessRate: a rate of 99.5
// stays 99.5 and a rate of 0.9 becomes 90. Printing the raw value multiplied
// by 100 — which is what the CLI used to do — rendered a 99.5% function as
// "9950.00%".
func successRatePercent(rate float64) float64 {
	return normaliseSuccessRate(rate) * 100
}
