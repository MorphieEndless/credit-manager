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
	key, err := st.CreatePluginKey(ctx, PluginKeySpec{
		CallerID:    "default",
		Kid:         "test-key-k1",
		KeyHash:     []byte("test-key-hash-k1-0123456789abcdef"),
		PepperID:    "p1",
		Fingerprint: "fp1",
		Principal:   "credit-manager:test-key-k1",
		CallerScope: "credit-manager:test-key-k1",
		Label:       "test-key-k1",
		Enabled:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureDefaultAISSpendCap(ctx); err != nil {
		t.Fatal(err)
	}

	res, err := st.Reserve(ctx, ReserveRequest{
		CallerID:             "default",
		PluginKeyID:          key.ID,
		IdempotencyKey:       "idem-1",
		Model:                "gemini-4-argon-vertex-sg",
		RequestTokenEstimate: 1000,
		AmountMicroUSD:       1000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Settle(ctx, Settlement{
		LedgerID:      "led-1",
		ReservationID: res.ID,
		Model:         "gemini-4-argon-vertex-sg",
		Source:        "reserved_fallback",
	}); err != nil {
		t.Fatal(err)
	}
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
	if capRow.SpentMicroUSD != 12_100_000 || !capRow.Exhausted || capRow.RemainingMicroUSD != 0 {
		t.Fatalf("capRow = %+v, want spent=12100000 exhausted=true", capRow)
	}
}
