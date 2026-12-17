package chat

import (
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/iamcheyan/hoshi/internal/pimsg"
)

// USD per million tokens. Pointer rates distinguish unknown prices from free usage.
type PriceRates struct {
	Input        float64
	Output       float64
	CacheRead    *float64
	CacheWrite   *float64
	CacheWrite1h *float64
}

type PriceTier struct {
	Above int
	PriceRates
}

type ModelPrice struct {
	PriceRates
	Tiers   []PriceTier
	Context int
	Source  string
}

//go:embed bedrock-prices.json
var bedrockPriceData []byte

var bedrockPrices = func() map[string]ModelPrice {
	var prices map[string]ModelPrice
	if err := json.Unmarshal(bedrockPriceData, &prices); err != nil {
		panic(err)
	}
	return prices
}()

// Exact profile IDs have their own prices. Opaque custom profiles and ARNs require overrides.
func BedrockPrice(model string) (ModelPrice, bool) {
	p, ok := bedrockPrices[strings.TrimPrefix(strings.TrimPrefix(model, "amazon-bedrock/"), "bedrock/")]
	return p, ok
}

// EstimateCost mirrors Pi's separate usage buckets and highest matching context tier.
// Bedrock inputTokens already excludes cache reads and writes.
func EstimateCost(p ModelPrice, u *Usage) (float64, bool) {
	cost, ok := RequestCost(p, u)
	return cost.Total, ok
}

// RequestCost prices one model invocation, before tool rounds are combined.
func RequestCost(p ModelPrice, u *Usage) (pimsg.Cost, bool) {
	if u == nil {
		return pimsg.Cost{}, false
	}
	rates := p.PriceRates
	prompt := u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens
	threshold := -1
	for _, tier := range p.Tiers {
		if prompt > tier.Above && tier.Above > threshold {
			rates, threshold = tier.PriceRates, tier.Above
		}
	}
	longWrite := u.CacheWrite1hTokens
	shortWrite := u.CacheWriteTokens - longWrite
	longRate := rates.CacheWrite1h
	if longRate == nil && strings.HasPrefix(p.Source, "models.dev") {
		// Pi's Anthropic one-hour write price is twice the selected input rate.
		v := rates.Input * 2
		longRate = &v
	}
	if longWrite < 0 || shortWrite < 0 || (u.CacheReadTokens > 0 && rates.CacheRead == nil) || (shortWrite > 0 && rates.CacheWrite == nil) || (longWrite > 0 && longRate == nil) {
		return pimsg.Cost{}, false
	}
	cost := pimsg.Cost{Input: float64(u.InputTokens) * rates.Input / 1e6, Output: float64(u.OutputTokens) * rates.Output / 1e6}
	if u.CacheReadTokens > 0 {
		cost.CacheRead = float64(u.CacheReadTokens) * *rates.CacheRead / 1e6
	}
	if shortWrite > 0 {
		cost.CacheWrite = float64(shortWrite) * *rates.CacheWrite / 1e6
	}
	if longWrite > 0 {
		cost.CacheWrite += float64(longWrite) * *longRate / 1e6
	}
	cost.Total = cost.Input + cost.Output + cost.CacheRead + cost.CacheWrite
	return cost, true
}
