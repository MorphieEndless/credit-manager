package money

import (
	"strings"
)

type aiStudioRate struct {
	price              PricePerMTok
	tiers              []PriceTier
	imageModel         bool
	textOutputPerMTok  MicroUSD
	perImageFallback   MicroUSD
}

var aiStudioOfficialRates = map[string]aiStudioRate{
	"gemini-4-argon": {
		price: PricePerMTok{
			Input:          4_000_000,
			Output:         20_000_000,
			CacheRead:      200_000,
			AccountingMode: AccountingInputIncludesCache,
		},
	},
	"gemini-4-carbon": {
		price: PricePerMTok{
			Input:          4_000_000,
			Output:         20_000_000,
			CacheRead:      200_000,
			AccountingMode: AccountingInputIncludesCache,
		},
	},
	"gemini-4-neon": {
		price: PricePerMTok{
			Input:          3_000_000,
			Output:         15_000_000,
			CacheRead:      150_000,
			AccountingMode: AccountingInputIncludesCache,
		},
	},
	"gemini-4-hydrogen": {
		price: PricePerMTok{
			Input:          1_500_000,
			Output:         7_500_000,
			CacheRead:      75_000,
			AccountingMode: AccountingInputIncludesCache,
		},
	},
	"gemini-3.8-flash": {
		price: PricePerMTok{
			Input:          750_000,
			Output:         3_750_000,
			CacheRead:      75_000,
			AccountingMode: AccountingInputIncludesCache,
		},
	},
	"gemini-3.7-flash": {
		price: PricePerMTok{
			Input:          750_000,
			Output:         3_750_000,
			CacheRead:      75_000,
			AccountingMode: AccountingInputIncludesCache,
		},
	},
	"gemini-3.6-flash": {
		price: PricePerMTok{
			Input:          750_000,
			Output:         3_750_000,
			CacheRead:      75_000,
			AccountingMode: AccountingInputIncludesCache,
		},
	},
	"gemini-3.5-flash": {
		price: PricePerMTok{
			Input:          1_500_000,
			Output:         9_000_000,
			CacheRead:      150_000,
			AccountingMode: AccountingInputIncludesCache,
		},
	},
	"gemini-3.5-flash-lite": {
		price: PricePerMTok{
			Input:          300_000,
			Output:         2_500_000,
			CacheRead:      30_000,
			AccountingMode: AccountingInputIncludesCache,
		},
	},
	"gemini-3.1-pro-preview": {
		price: PricePerMTok{
			Input:          2_000_000,
			Output:         12_000_000,
			CacheRead:      200_000,
			AccountingMode: AccountingInputIncludesCache,
		},
		tiers: []PriceTier{
			{
				Kind:      PriceTierContext,
				Label:     "200K",
				Threshold: 200_001,
				Price: PricePerMTok{
					Input:     4_000_000,
					Output:    18_000_000,
					CacheRead: 400_000,
				},
			},
		},
	},
	"gemini-3-flash-preview": {
		price: PricePerMTok{
			Input:          500_000,
			Output:         3_000_000,
			CacheRead:      50_000,
			AccountingMode: AccountingInputIncludesCache,
		},
	},
	"gemini-3.1-flash-lite": {
		price: PricePerMTok{
			Input:          250_000,
			Output:         1_500_000,
			CacheRead:      25_000,
			AccountingMode: AccountingInputIncludesCache,
		},
	},
	"gemini-3-pro-image": {
		price: PricePerMTok{
			Input:          2_000_000,
			Output:         120_000_000,
			CacheRead:      200_000,
			AccountingMode: AccountingInputIncludesCache,
		},
		imageModel:        true,
		textOutputPerMTok: 12_000_000,
		perImageFallback:  134_000,
	},
	"gemini-3.1-flash-image": {
		price: PricePerMTok{
			Input:          500_000,
			Output:         60_000_000,
			AccountingMode: AccountingInputIncludesCache,
		},
		imageModel:        true,
		textOutputPerMTok: 3_000_000,
		perImageFallback:  67_000,
	},
	"gemini-3.1-flash-lite-image": {
		price: PricePerMTok{
			Input:          250_000,
			Output:         30_000_000,
			AccountingMode: AccountingInputIncludesCache,
		},
		imageModel:        true,
		textOutputPerMTok: 1_500_000,
		perImageFallback:  33_600,
	},
	"gemini-nano-banana-2.1": {
		price: PricePerMTok{
			Input:          1_500_000,
			Output:         30_000_000,
			CacheRead:      150_000,
			AccountingMode: AccountingInputIncludesCache,
		},
		imageModel:        true,
		textOutputPerMTok: 7_500_000,
		perImageFallback:  33_600,
	},
}

// CanonicalGeminiBase strips thinking suffix (...) and channel suffixes
// (-ais, -vertex-sg, -vertex-us2, -vertex) and normalizes known aliases.
func CanonicalGeminiBase(model string) string {
	model = strings.ToLower(strings.TrimSpace(model))
	if model == "" {
		return ""
	}
	if open := strings.LastIndex(model, "("); open != -1 && strings.HasSuffix(model, ")") {
		if prefix := strings.TrimSpace(model[:open]); prefix != "" {
			model = prefix
		}
	}
	for _, suffix := range []string{"-vertex-sg", "-vertex-us2", "-vertex", "-ais"} {
		if strings.HasSuffix(model, suffix) {
			model = strings.TrimSuffix(model, suffix)
			break
		}
	}
	switch model {
	case "gemini-3.1-pro", "gemini-3-pro-preview", "gemini-3-pro":
		return "gemini-3.1-pro-preview"
	case "gemini-3-flash":
		return "gemini-3-flash-preview"
	case "gemini-3.1-flash-lite-preview":
		return "gemini-3.1-flash-lite"
	case "gemini-3-pro-image-preview":
		return "gemini-3-pro-image"
	case "gemini-3.1-flash-image-preview":
		return "gemini-3.1-flash-image"
	case "gemini-3.1-flash-lite-image-preview":
		return "gemini-3.1-flash-lite-image"
	default:
		return model
	}
}

// OfficialAIStudioCost calculates the Google AI Studio Gemini Developer API
// standard paid-tier cost for a Gemini call. For image models, it bills actual
// reported tokens first and falls back to the standard per-image price when
// output tokens are absent on non-failed calls.
func OfficialAIStudioCost(model, upstreamResponseModel string, usage TokenUsage, result string) (MicroUSD, bool) {
	base := CanonicalGeminiBase(upstreamResponseModel)
	rate, ok := aiStudioOfficialRates[base]
	if !ok {
		base = CanonicalGeminiBase(model)
		rate, ok = aiStudioOfficialRates[base]
	}
	if !ok {
		return 0, false
	}
	if err := usage.Validate(); err != nil {
		return 0, false
	}

	if !rate.imageModel {
		selected := SelectPrice(rate.price, rate.tiers, usage, "")
		cost, err := CostFor(usage, selected, base, "gemini")
		if err != nil {
			return 0, false
		}
		return cost, true
	}

	// Image model: bill input/cache + image output (candidates) + text reasoning,
	// with per-image fallback when output tokens are not reported on success.
	tokenUsage := usage
	tokenUsage.Reasoning = 0
	tokenCost, err := Cost(tokenUsage, rate.price)
	if err != nil {
		return 0, false
	}
	total := int64(tokenCost)
	if usage.Reasoning > 0 && rate.textOutputPerMTok > 0 {
		part, err := mulDivCeil(usage.Reasoning, int64(rate.textOutputPerMTok), TokensPerMTok)
		if err != nil {
			return 0, false
		}
		total += part
	}
	if usage.Output <= 0 && !isNonBillableAttemptResult(result) && rate.perImageFallback > 0 {
		images := usage.Images
		if images <= 0 {
			images = 1
		}
		total += images * int64(rate.perImageFallback)
	}
	return MicroUSD(total), true
}

func isNonBillableAttemptResult(result string) bool {
	switch strings.ToLower(strings.TrimSpace(result)) {
	case "failed", "cancelled", "canceled":
		return true
	default:
		return false
	}
}
