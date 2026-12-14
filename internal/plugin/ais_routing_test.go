package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/yuluo688/credit-manager/internal/money"
	"github.com/yuluo688/credit-manager/internal/service"
	"github.com/yuluo688/credit-manager/internal/store"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func seedVertexAndAISPricing(t *testing.T, svc *service.Service) {
	t.Helper()
	ctx := context.Background()
	for _, rule := range []store.PricingRule{
		{
			ID:        "gemini-4-argon-vertex",
			MatchKind: store.MatchExact,
			Pattern:   "gemini-4-argon-vertex",
			Priority:  100,
			Enabled:   true,
			Price: money.PricePerMTok{
				Input:          4_400_000,
				Output:         22_000_000,
				CacheRead:      220_000,
				AccountingMode: money.AccountingInputIncludesCache,
			},
		},
		{
			ID:        "gemini-4-argon-vertex-sg",
			MatchKind: store.MatchExact,
			Pattern:   "gemini-4-argon-vertex-sg",
			Priority:  100,
			Enabled:   true,
			Price: money.PricePerMTok{
				Input:          4_400_000,
				Output:         22_000_000,
				CacheRead:      220_000,
				AccountingMode: money.AccountingInputIncludesCache,
			},
		},
		{
			ID:        "gemini-4-argon-ais",
			MatchKind: store.MatchExact,
			Pattern:   "gemini-4-argon-ais",
			Priority:  100,
			Enabled:   true,
			Price: money.PricePerMTok{
				Input:          3_960_000,
				Output:         19_800_000,
				CacheRead:      198_000,
				AccountingMode: money.AccountingInputIncludesCache,
			},
		},
	} {
		if err := svc.Store().PutPricingRule(ctx, rule); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNuomiArgonExecuteRoutesToAISBilledAtVertexAndFallsBackAfter10USD(t *testing.T) {
	ctx := context.Background()
	svc := newLifecycleTestService(t)
	seedVertexAndAISPricing(t, svc)

	nuomi, nuomiMat, err := svc.MintKeyWithPolicy(ctx, service.MintKeyRequest{
		CallerID:      service.BootstrapCallerID,
		Label:         "糯米",
		QuotaMicroUSD: 200_000_000,
		AllowedModels: []string{"gemini-4-argon-vertex", "gemini-4-argon-vertex-sg"},
		KeyMaterial:   "tk-" + service.NuomiKeyKid + "-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	})
	if err != nil {
		t.Fatal(err)
	}
	if nuomi.Kid != service.NuomiKeyKid {
		t.Fatalf("nuomi kid = %q, want %q", nuomi.Kid, service.NuomiKeyKid)
	}

	if up, ok := svc.ResolveUpstreamModelForExecution(ctx, nuomi, "gemini-4-argon-vertex-sg(high)"); !ok || up != "gemini-4-argon-ais(high)" {
		t.Fatalf("ResolveUpstreamModelForExecution = (%q, %t), want (gemini-4-argon-ais(high), true)", up, ok)
	}

	other, _, err := svc.MintKeyWithPolicy(ctx, service.MintKeyRequest{
		CallerID:      service.BootstrapCallerID,
		Label:         "other",
		QuotaMicroUSD: 100_000_000,
		AllowedModels: []string{"gemini-4-argon-vertex-sg"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if up, ok := svc.ResolveUpstreamModelForExecution(ctx, other, "gemini-4-argon-vertex-sg"); ok || up != "gemini-4-argon-vertex-sg" {
		t.Fatalf("non-nuomi ResolveUpstreamModelForExecution = (%q, %t)", up, ok)
	}

	oldHost := HostCall
	defer func() { HostCall = oldHost }()

	var seenModels []string
	HostCall = func(method string, payload []byte) ([]byte, int, error) {
		if method != pluginabi.MethodHostModelExecute {
			return nil, 0, errors.New("unexpected method: " + method)
		}
		var hreq hostModelExecutionRequest
		if err := json.Unmarshal(payload, &hreq); err != nil {
			return nil, 0, err
		}
		seenModels = append(seenModels, hreq.Model)
		if hreq.Model == "gemini-4-argon-ais" {
			svc.ObserveHostUsage(time.Now(), store.AuthIdentity{AuthID: store.DefaultAISAuthID, Provider: "gemini"}, money.TokenUsage{
				Input:  1_000_000,
				Output: 500_000,
			}, "gemini-4-argon", hreq.Model)
		}
		encoded, err := okEnvelope(pluginapi.HostModelExecutionResponse{
			StatusCode: http.StatusOK,
			Body:       []byte(`{"usage":{"prompt_tokens":1000000,"completion_tokens":500000}}`),
		})
		return encoded, 0, err
	}

	req1, _ := json.Marshal(rpcExecutorRequest{
		ExecutorRequest: pluginapi.ExecutorRequest{
			SourceFormat: "openai",
			Format:       "openai",
			Model:        "gemini-4-argon-vertex-sg",
			Headers:      http.Header{"Authorization": []string{"Bearer " + nuomiMat.Plaintext}},
			Payload:      []byte(`{"model":"gemini-4-argon-vertex-sg","messages":[{"role":"user","content":"hi"}]}`),
		},
	})
	resp1, err := execute(req1)
	if err != nil {
		t.Fatal(err)
	}
	var env1 envelope
	if err := json.Unmarshal(resp1, &env1); err != nil || !env1.OK {
		t.Fatalf("execute #1 env = %+v err=%v", env1, err)
	}
	if len(seenModels) != 1 || seenModels[0] != "gemini-4-argon-ais" {
		t.Fatalf("seenModels #1 = %v, want [gemini-4-argon-ais]", seenModels)
	}

	// Nuomi must be billed at Vertex price ($4.40 * 1M + $22.00 * 0.5M = $15.40 = 15,400,000), NOT AIS 0.9x.
	updatedNuomi, err := svc.Store().GetPluginKey(ctx, nuomi.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedNuomi.SettledSpendMicroUSD != 15_400_000 {
		t.Fatalf("nuomi settled_spend = %d, want 15400000", updatedNuomi.SettledSpendMicroUSD)
	}

	// AIS spend cap must have accumulated Google AI Studio official price ($4.00 * 1M + $20.00 * 0.5M = $14.00 = 14,000,000 >= $10 cap).
	capRow, err := svc.Store().GetAuthSpendCap(ctx, store.DefaultAISAuthID)
	if err != nil {
		t.Fatal(err)
	}
	if capRow.SpentMicroUSD != 14_000_000 || !capRow.Exhausted {
		t.Fatalf("capRow = %+v, want spent=14000000 exhausted=true", capRow)
	}

	// Next Nuomi requests must fall back to original requested suffix (-vertex-sg or -vertex).
	for _, wantModel := range []string{"gemini-4-argon-vertex-sg", "gemini-4-argon-vertex"} {
		seenModels = nil
		reqNext, _ := json.Marshal(rpcExecutorRequest{
			ExecutorRequest: pluginapi.ExecutorRequest{
				SourceFormat: "openai",
				Format:       "openai",
				Model:        wantModel,
				Headers:      http.Header{"Authorization": []string{"Bearer " + nuomiMat.Plaintext}},
				Payload:      []byte(`{"model":"` + wantModel + `","messages":[{"role":"user","content":"hi"}]}`),
			},
		})
		respNext, err := execute(reqNext)
		if err != nil {
			t.Fatal(err)
		}
		var envNext envelope
		if err := json.Unmarshal(respNext, &envNext); err != nil || !envNext.OK {
			t.Fatalf("execute fallback(%s) env = %+v err=%v", wantModel, envNext, err)
		}
		if len(seenModels) != 1 || seenModels[0] != wantModel {
			t.Fatalf("fallback(%s) seenModels = %v", wantModel, seenModels)
		}
	}

	// Direct -ais call by Rikkahub must be rejected without calling upstream.
	rikkahub, _, err := svc.MintKeyWithPolicy(ctx, service.MintKeyRequest{
		CallerID:      service.BootstrapCallerID,
		Label:         "Rikkahub",
		QuotaMicroUSD: 0,
		AllowedModels: []string{"gemini-*-ais"},
	})
	if err != nil {
		t.Fatal(err)
	}
	hostCalled := false
	HostCall = func(method string, payload []byte) ([]byte, int, error) {
		hostCalled = true
		return nil, 0, errors.New("should not call upstream")
	}
	rawDirect, _ := json.Marshal(rpcExecutorRequest{
		ExecutorRequest: pluginapi.ExecutorRequest{
			SourceFormat: "openai",
			Format:       "openai",
			Model:        "gemini-4-argon-ais",
			Payload:      []byte(`{"model":"gemini-4-argon-ais","messages":[{"role":"user","content":"hi"}]}`),
			Metadata:     map[string]any{service.CallerScopeMetadataKey: rikkahub.CallerScope},
		},
	})
	respDirect, err := execute(rawDirect)
	if err != nil {
		t.Fatal(err)
	}
	if hostCalled {
		t.Fatal("upstream host was called after AIS cap exceeded")
	}
	var envDirect envelope
	if err := json.Unmarshal(respDirect, &envDirect); err != nil {
		t.Fatal(err)
	}
	if envDirect.OK || envDirect.Error == nil || envDirect.Error.Code != "ais_cap_exceeded" {
		t.Fatalf("execute post-cap envelope = %+v, want ais_cap_exceeded", envDirect)
	}
}

func TestNuomiRuntimeFallbackWhenAISUpstreamFails(t *testing.T) {
	ctx := context.Background()
	svc := newLifecycleTestService(t)
	seedVertexAndAISPricing(t, svc)

	_, nuomiMat, err := svc.MintKeyWithPolicy(ctx, service.MintKeyRequest{
		CallerID:      service.BootstrapCallerID,
		Label:         "糯米",
		QuotaMicroUSD: 200_000_000,
		AllowedModels: []string{"gemini-4-argon-vertex-sg"},
		KeyMaterial:   "tk-" + service.NuomiKeyKid + "-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	})
	if err != nil {
		t.Fatal(err)
	}

	oldHost := HostCall
	defer func() { HostCall = oldHost }()

	var seenModels []string
	HostCall = func(method string, payload []byte) ([]byte, int, error) {
		var hreq hostModelExecutionRequest
		if err := json.Unmarshal(payload, &hreq); err != nil {
			return nil, 0, err
		}
		seenModels = append(seenModels, hreq.Model)
		if hreq.Model == "gemini-4-argon-ais" {
			return nil, 0, errors.New("upstream 429")
		}
		encoded, err := okEnvelope(pluginapi.HostModelExecutionResponse{
			StatusCode: http.StatusOK,
			Body:       []byte(`{"usage":{"prompt_tokens":1000,"completion_tokens":100}}`),
		})
		return encoded, 0, err
	}

	reqRaw, _ := json.Marshal(rpcExecutorRequest{
		ExecutorRequest: pluginapi.ExecutorRequest{
			SourceFormat: "openai",
			Format:       "openai",
			Model:        "gemini-4-argon-vertex-sg",
			Headers:      http.Header{"Authorization": []string{"Bearer " + nuomiMat.Plaintext}},
			Payload:      []byte(`{"model":"gemini-4-argon-vertex-sg","messages":[{"role":"user","content":"hi"}]}`),
		},
	})
	respRaw, err := execute(reqRaw)
	if err != nil {
		t.Fatal(err)
	}
	var env envelope
	if err := json.Unmarshal(respRaw, &env); err != nil || !env.OK {
		t.Fatalf("runtime fallback execute = %+v err=%v", env, err)
	}
	if len(seenModels) != 2 || seenModels[0] != "gemini-4-argon-ais" || seenModels[1] != "gemini-4-argon-vertex-sg" {
		t.Fatalf("seenModels = %v, want [gemini-4-argon-ais gemini-4-argon-vertex-sg]", seenModels)
	}
}

func TestSchedulerRejectsExhaustedAISAuthCandidate(t *testing.T) {
	ctx := context.Background()
	svc := newLifecycleTestService(t)
	seedVertexAndAISPricing(t, svc)

	k, _, err := svc.MintKey(ctx, service.BootstrapCallerID, "test", 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Store().Reserve(ctx, store.ReserveRequest{
		CallerID:             k.CallerID,
		PluginKeyID:          k.ID,
		IdempotencyKey:       "sched-1",
		Model:                "gemini-4-argon-ais",
		RequestTokenEstimate: 100,
		AmountMicroUSD:       100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Store().Settle(ctx, store.Settlement{
		LedgerID:      "sched-led-1",
		ReservationID: res.ID,
		Model:         "gemini-4-argon-ais",
		Usage:         money.TokenUsage{Input: 1_000_000, Output: 500_000},
		CostMicroUSD:  12_600_000,
		Auth:          store.AuthIdentity{AuthID: store.DefaultAISAuthID, Provider: "gemini"},
	}); err != nil {
		t.Fatal(err)
	}
	svc.SyncAuthSpendCapForLedger(ctx, "sched-led-1")

	pickReqRaw, _ := json.Marshal(pluginapi.SchedulerPickRequest{
		Model: "gemini-4-argon-ais",
		Candidates: []pluginapi.SchedulerAuthCandidate{
			{ID: store.DefaultAISAuthID, Provider: "gemini", Status: "active"},
		},
		Options: pluginapi.SchedulerOptions{Headers: http.Header{}},
	})
	respRaw, err := pickAuth(pickReqRaw)
	if err != nil {
		t.Fatal(err)
	}
	var env envelope
	if err := json.Unmarshal(respRaw, &env); err != nil || !env.OK {
		t.Fatalf("pickAuth env = %+v err=%v", env, err)
	}
	var picked pluginapi.SchedulerPickResponse
	if err := json.Unmarshal(env.Result, &picked); err != nil {
		t.Fatal(err)
	}
	if !picked.Reject || picked.RejectCode != "auth_spend_cap_exceeded" {
		t.Fatalf("SchedulerPickResponse = %+v, want Reject=true RejectCode=auth_spend_cap_exceeded", picked)
	}
}
