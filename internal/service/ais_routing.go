package service

import (
	"context"
	"strings"

	"github.com/yuluo688/credit-manager/internal/money"
	"github.com/yuluo688/credit-manager/internal/store"
)

const NuomiKeyKid = "zmefpmjv2fkp2iiu"

func splitThinkingSuffix(model string) (base, suffix string) {
	model = strings.TrimSpace(model)
	if model == "" {
		return "", ""
	}
	open := strings.LastIndex(model, "(")
	if open == -1 || !strings.HasSuffix(model, ")") {
		return model, ""
	}
	prefix := strings.TrimSpace(model[:open])
	if prefix == "" {
		return model, ""
	}
	return prefix, model[open:]
}

// IsAISModel reports whether the requested model targets the -ais channel.
func IsAISModel(model string) bool {
	base, _ := splitThinkingSuffix(model)
	return strings.HasSuffix(strings.ToLower(base), "-ais")
}

// IsNuomiArgonModel reports whether model is one of Nuomi's argon models
// eligible for background AIS routing.
func IsNuomiArgonModel(model string) bool {
	base, _ := splitThinkingSuffix(model)
	switch strings.ToLower(base) {
	case "gemini-4-argon-vertex", "gemini-4-argon-vertex-sg":
		return true
	default:
		return false
	}
}

// RewriteArgonToAIS rewrites Nuomi's argon vertex model to gemini-4-argon-ais
// while preserving any trailing thinking suffix like "(high)".
func RewriteArgonToAIS(model string) string {
	base, suffix := splitThinkingSuffix(model)
	switch strings.ToLower(base) {
	case "gemini-4-argon-vertex", "gemini-4-argon-vertex-sg":
		return "gemini-4-argon-ais" + suffix
	default:
		return strings.TrimSpace(model)
	}
}

func isAISSpendCapEntry(c store.AuthSpendCap) bool {
	id := strings.ToLower(strings.TrimSpace(c.AuthID))
	p := strings.ToLower(strings.TrimSpace(c.Provider))
	return strings.HasPrefix(id, "gemini:apikey:") || p == "gemini" || p == "aistudio"
}

func isHostAISAuthFile(file AuthQuotaFile) bool {
	id := strings.ToLower(strings.TrimSpace(file.ID))
	if strings.HasPrefix(id, "gemini:apikey:") {
		return true
	}
	provider := strings.ToLower(strings.TrimSpace(file.Provider))
	label := strings.ToLower(strings.TrimSpace(file.Label))
	typ := strings.ToLower(strings.TrimSpace(file.Type))
	return provider == "gemini" && (label == "gemini-apikey" || typ == "apikey")
}

func (s *Service) exhaustedAuthCapSet(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	if s == nil || s.store == nil {
		return out
	}
	caps, err := s.store.ListAuthSpendCaps(ctx)
	if err != nil {
		return out
	}
	for _, c := range caps {
		if c.Enabled && c.Exhausted {
			out[strings.TrimSpace(c.AuthID)] = true
		}
	}
	return out
}

// HasAvailableAISCap reports whether at least one AIS API key auth still has
// remaining budget under its configured spend cap.
func (s *Service) HasAvailableAISCap(ctx context.Context) bool {
	if s == nil || s.store == nil {
		return false
	}
	caps, err := s.store.ListAuthSpendCaps(ctx)
	if err != nil {
		return false
	}
	capByID := make(map[string]store.AuthSpendCap, len(caps))
	hasAISCap := false
	for _, c := range caps {
		id := strings.TrimSpace(c.AuthID)
		if id != "" {
			capByID[id] = c
		}
		if !isAISSpendCapEntry(c) {
			continue
		}
		hasAISCap = true
		if !c.Enabled || c.CapMicroUSD == 0 || !c.Exhausted {
			return true
		}
	}
	if source := s.authQuotaSourceValue(); source != nil {
		if files, listErr := source.ListAuthQuotaFiles(ctx); listErr == nil {
			for _, f := range files {
				if !isHostAISAuthFile(f) {
					continue
				}
				id := strings.TrimSpace(f.ID)
				if id == "" {
					continue
				}
				c, ok := capByID[id]
				if !ok || !c.Enabled || c.CapMicroUSD == 0 || !c.Exhausted {
					return true
				}
			}
		}
	}
	return !hasAISCap
}

// ResolveUpstreamModelForExecution decides what model string to pass to CPA
// upstream while keeping plan.Model as the client-requested model for billing.
func (s *Service) ResolveUpstreamModelForExecution(ctx context.Context, key store.PluginKey, requestedModel string) (upstreamModel string, rewrittenToAIS bool) {
	requestedModel = strings.TrimSpace(requestedModel)
	if strings.EqualFold(strings.TrimSpace(key.Kid), NuomiKeyKid) && IsNuomiArgonModel(requestedModel) && s.HasAvailableAISCap(ctx) {
		return RewriteArgonToAIS(requestedModel), true
	}
	return requestedModel, false
}

// SyncAuthSpendCapForLedger updates the official-cost tracker for a ledger row.
func (s *Service) SyncAuthSpendCapForLedger(ctx context.Context, ledgerID string) {
	if s == nil || s.store == nil || strings.TrimSpace(ledgerID) == "" {
		return
	}
	syncCtx, cancel := accountingContext(ctx)
	defer cancel()
	_ = s.store.SyncAuthSpendCapForLedger(syncCtx, ledgerID)
}

func (s *Service) ListAuthSpendCaps(ctx context.Context) ([]store.AuthSpendCap, error) {
	return s.store.ListAuthSpendCaps(ctx)
}

func (s *Service) UpsertAuthSpendCap(ctx context.Context, authID, provider, label string, capMicroUSD money.MicroUSD, enabled bool) (store.AuthSpendCap, error) {
	return s.store.UpsertAuthSpendCap(ctx, store.AuthSpendCap{
		AuthID:      authID,
		Provider:    provider,
		Label:       label,
		CapMicroUSD: capMicroUSD,
		Enabled:     enabled,
	})
}

func (s *Service) RecalculateAuthSpendCap(ctx context.Context, authID string) (store.AuthSpendCap, error) {
	return s.store.RecalculateAuthSpendCap(ctx, authID)
}
