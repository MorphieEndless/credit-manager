package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/yuluo688/credit-manager/internal/money"
)

func TestAuthSpendCapSyncIsIdempotentAndTracksOfficialPrice(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"), OpenOptions{BusyTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.CreateCaller(ctx, CallerSpec{ID: "default", DisplayName: "Default", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	minted, err := st.CreatePluginKey(ctx, PluginKeySpec{CallerID: "default", Label: "k1", Enabled: true}, "secret-123", "p1")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureDefaultAISSpendCap(ctx); err != nil {
		t.Fatal(err)
	}

	res, err := st.Reserve(ctx, ReserveRequest{
		CallerID:             "default",
		PluginKeyID:          minted.Key.ID,
		IdempotencyKey:       "idem-1",
		Model:                "gemini-4-argon-vertex-sg",
		RequestTokenEstimate: 1000,
		AmountMicroUSD:       1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Settled initially with fallback 0 and no auth yet.
	if _, err := st.Settle(ctx, Settlement{
		LedgerID:      "led-1",
		ReservationID: res.ID,
		Model:         "gemini-4-argon-vertex-sg",
		Source:        "reserved_fallback",
	}); err != nil {
		t.Fatal(err)
	}
	// Host callback arrives with AIS auth + real tokens.
	if err := st.UpdateUsageAuth(ctx, "led-1", AuthIdentity{AuthID: DefaultAISAuthID, Provider: "gemini"}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateUsageUpstreamResponseModel(ctx, "led-1", "gemini-4-argon"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateUsageDetail(ctx, "led-1", money.TokenUsage{
		Input:     1_000_000,
		Output:    250_000,
		Reasoning: 250_000,
		Cached:    500_000,
	}, 13_310_000); err != nil {
		t.Fatal(err)
	}

	// Sync twice to verify idempotency.
	if err := st.SyncAuthSpendCapForLedger(ctx, "led-1"); err != nil {
		t.Fatal(err)
	}
	if err := st.SyncAuthSpendCapForLedger(ctx, "led-1"); err != nil {
		t.Fatal(err)
	}
	capRow, err := st.GetAuthSpendCap(ctx, DefaultAISAuthID)
	if err != nil {
		t.Fatal(err)
	}
	// Official gemini-4-argon: 500k uncached input ($2) + 500k cache ($0.10) + 500k output+reasoning ($10) = $12.10 = 12_100_000
	if capRow.SpentMicroUSD != 12_100_000 || !capRow.Exhausted || capRow.RemainingMicroUSD != 0 {
		t.Fatalf("capRow = %+v, want spent=12100000 exhausted=true", capRow)
	}
}
