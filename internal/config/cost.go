package config

import (
	"math"

	"github.com/bluespada/ox/internal/schema/transport"
)

// CalculateCost prices one response at the model's rates. Rates are USD per
// million tokens. It returns nil when rates or usage are absent, so an unpriced
// model stays distinct from a free one. Long-retention cache writes are billed
// at twice the input rate, matching Anthropic's published pricing.
func CalculateCost(rates *ModelCost, usage *transport.Usage) *transport.Cost {
	if rates == nil || usage == nil {
		return nil
	}
	longWrite := 0
	if usage.CacheWrite1h != nil {
		longWrite = *usage.CacheWrite1h
	}
	if longWrite > usage.CacheWrite {
		longWrite = usage.CacheWrite
	}
	shortWrite := usage.CacheWrite - longWrite
	const perMillion = 1_000_000.0
	inputRate := sanitize(rates.Input)
	cost := &transport.Cost{
		Input:      float64(usage.Input) * inputRate / perMillion,
		Output:     float64(usage.Output) * sanitize(rates.Output) / perMillion,
		CacheRead:  float64(usage.CacheRead) * sanitize(rates.CacheRead) / perMillion,
		CacheWrite: (float64(shortWrite)*sanitize(rates.CacheWrite) + float64(longWrite)*inputRate*2) / perMillion,
	}
	cost.Total = cost.Input + cost.Output + cost.CacheRead + cost.CacheWrite
	return cost
}

// sanitize maps a non-finite rate to zero so one bad field cannot poison a total.
func sanitize(rate float64) float64 {
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 {
		return 0
	}
	return rate
}
