package management

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/yuluo688/credit-manager/internal/money"
	"github.com/yuluo688/credit-manager/internal/service"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func listAuthSpendCaps(ctx context.Context, svc *service.Service) (pluginapi.ManagementResponse, error) {
	items, err := svc.ListAuthSpendCaps(ctx)
	if err != nil {
		return jsonErrNoStore(http.StatusInternalServerError, err.Error()), nil
	}
	return jsonOKNoStore(map[string]any{"items": items}), nil
}

func upsertAuthSpendCap(ctx context.Context, svc *service.Service, body []byte) (pluginapi.ManagementResponse, error) {
	var req struct {
		AuthID      string `json:"auth_id"`
		Provider    string `json:"provider"`
		Label       string `json:"label"`
		CapMicroUSD int64  `json:"cap_micro_usd"`
		Enabled     *bool  `json:"enabled"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return jsonErrNoStore(http.StatusBadRequest, "invalid json"), nil
	}
	if strings.TrimSpace(req.AuthID) == "" {
		return jsonErrNoStore(http.StatusBadRequest, "auth_id is required"), nil
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	item, err := svc.UpsertAuthSpendCap(ctx, req.AuthID, req.Provider, req.Label, money.MicroUSD(req.CapMicroUSD), enabled)
	if err != nil {
		return jsonErrNoStore(http.StatusBadRequest, err.Error()), nil
	}
	return jsonOKNoStore(map[string]any{"item": item}), nil
}

func recalculateAuthSpendCap(ctx context.Context, svc *service.Service, body []byte) (pluginapi.ManagementResponse, error) {
	var req struct {
		AuthID string `json:"auth_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return jsonErrNoStore(http.StatusBadRequest, "invalid json"), nil
	}
	if strings.TrimSpace(req.AuthID) == "" {
		return jsonErrNoStore(http.StatusBadRequest, "auth_id is required"), nil
	}
	item, err := svc.RecalculateAuthSpendCap(ctx, req.AuthID)
	if err != nil {
		return jsonErrNoStore(http.StatusBadRequest, err.Error()), nil
	}
	return jsonOKNoStore(map[string]any{"item": item}), nil
}
