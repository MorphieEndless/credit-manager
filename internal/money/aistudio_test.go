package money

import "testing"

func TestCostForBillsGeminiReasoningAtOutputRate(t *testing.T) {
	usage := TokenUsage{
		Input:     267_054,
		Output:    312,
		Reasoning: 201,
		Cached:    263_783,
		CacheRead: 263_783,
	}
	price := PricePerMTok{
		Input:          1_485_000,
		Output:         7_425_000,
		CacheRead:      74_250,
		AccountingMode: AccountingInputIncludesCache,
	}
	got, err := CostFor(usage, price, "gemini-4-hydrogen-ais", "gemini")
	if err != nil {
		t.Fatal(err)
	}
	if got != 28_254 {
		t.Fatalf("CostFor gemini-4-hydrogen-ais = %d, want 28254", got)
	}
}

func TestOfficialAIStudioCostAllModels(t *testing.T) {
	// gemini-4-argon: in $4, out $20, cache $0.20
	cost, ok := OfficialAIStudioCost("gemini-4-argon-vertex", "gemini-4-argon", TokenUsage{
		Input:     1_000_000,
		Output:    500_000,
		Reasoning: 500_000,
		Cached:    500_000,
	}, "success")
	if !ok || cost != 22_100_000 {
		t.Fatalf("argon official = (%d, %t), want (22100000, true)", cost, ok)
	}

	// gemini-3.1-pro-preview >200k tier
	costPro200k, ok := OfficialAIStudioCost("gemini-3.1-pro-preview-ais", "", TokenUsage{
		Input:  250_000,
		Output: 100_000,
	}, "success")
	if !ok || costPro200k != 2_800_000 {
		t.Fatalf("3.1-pro >200k = (%d, %t), want (2800000, true)", costPro200k, ok)
	}

	// Image model with output tokens reported
	costImgTokens, ok := OfficialAIStudioCost("gemini-3-pro-image-ais", "", TokenUsage{
		Input:  10_000,
		Output: 1_120,
	}, "success")
	// 10k * $2 + 1120 * $120 = 20_000 + 134_400 = 154_400
	if !ok || costImgTokens != 154_400 {
		t.Fatalf("3-pro-image tokens = (%d, %t), want (154400, true)", costImgTokens, ok)
	}

	// Image model without output tokens -> fallback per-image + input/reasoning
	costImgFallback, ok := OfficialAIStudioCost("gemini-nano-banana-2.1-ais", "", TokenUsage{
		Input:     2,
		Output:    0,
		Reasoning: 21,
	}, "success")
	// 2 * $1.50 (ceil = 3) + 21 * $7.50 (ceil = 158) + $0.0336 (33_600) = 33_761
	if !ok || costImgFallback != 33_761 {
		t.Fatalf("nano-banana fallback = (%d, %t), want (33761, true)", costImgFallback, ok)
	}

	// Failed image call with zero tokens must cost 0
	costImgFail, ok := OfficialAIStudioCost("gemini-3.1-flash-image-ais", "", TokenUsage{}, "failed")
	if !ok || costImgFail != 0 {
		t.Fatalf("failed image = (%d, %t), want (0, true)", costImgFail, ok)
	}
}
