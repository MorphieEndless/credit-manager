package management

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/yuluo688/credit-manager/internal/config"
	"github.com/yuluo688/credit-manager/internal/service"
	"github.com/yuluo688/credit-manager/internal/store"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestManagementAuthSpendCapsRoundTrip(t *testing.T) {
	service.Shutdown()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	svc, err := service.Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	service.Replace(svc)
	t.Cleanup(service.Shutdown)

	resp, err := Handle(context.Background(), pluginapi.ManagementRequest{
		Method: http.MethodGet,
		Path:   "credit-manager/auth-spend-caps",
	})
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET auth-spend-caps = (%+v, %v)", resp, err)
	}
	var listBody struct {
		Items []store.AuthSpendCap `json:"items"`
	}
	if err := json.Unmarshal(resp.Body, &listBody); err != nil {
		t.Fatal(err)
	}
	if len(listBody.Items) != 1 || listBody.Items[0].AuthID != store.DefaultAISAuthID || listBody.Items[0].CapMicroUSD != 10_000_000 {
		t.Fatalf("items = %+v", listBody.Items)
	}

	updResp, err := Handle(context.Background(), pluginapi.ManagementRequest{
		Method: http.MethodPost,
		Path:   "credit-manager/auth-spend-caps",
		Body:   []byte(`{"auth_id":"gemini:apikey:09e66d5f4496","cap_micro_usd":15000000,"enabled":true}`),
	})
	if err != nil || updResp.StatusCode != http.StatusOK {
		t.Fatalf("POST auth-spend-caps = (%+v, %v)", updResp, err)
	}
	recalcResp, err := Handle(context.Background(), pluginapi.ManagementRequest{
		Method: http.MethodPost,
		Path:   "credit-manager/auth-spend-caps/recalculate",
		Body:   []byte(`{"auth_id":"gemini:apikey:09e66d5f4496"}`),
	})
	if err != nil || recalcResp.StatusCode != http.StatusOK {
		t.Fatalf("POST recalculate = (%+v, %v)", recalcResp, err)
	}
}
