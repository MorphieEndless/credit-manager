package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/yuluo688/credit-manager/internal/money"
)

const (
	DefaultAISAuthID           = "gemini:apikey:09e66d5f4496"
	DefaultAISSpendCapMicroUSD = money.MicroUSD(10_000_000) // $10.00
)

type AuthSpendCap struct {
	AuthID            string         `json:"auth_id"`
	Provider          string         `json:"provider"`
	Label             string         `json:"label"`
	CapMicroUSD       money.MicroUSD `json:"cap_micro_usd"`
	SpentMicroUSD     money.MicroUSD `json:"spent_micro_usd"`
	RemainingMicroUSD money.MicroUSD `json:"remaining_micro_usd"`
	Exhausted         bool           `json:"exhausted"`
	Enabled           bool           `json:"enabled"`
	LedgerCount       int64          `json:"ledger_count"`
	CreatedAtUnixMs   int64          `json:"created_at_unix_ms"`
	UpdatedAtUnixMs   int64          `json:"updated_at_unix_ms"`
}

func (c AuthSpendCap) normalized() AuthSpendCap {
	if c.Enabled && c.CapMicroUSD > 0 {
		if c.SpentMicroUSD >= c.CapMicroUSD {
			c.Exhausted = true
			c.RemainingMicroUSD = 0
		} else {
			c.RemainingMicroUSD = c.CapMicroUSD - c.SpentMicroUSD
		}
	} else {
		c.Exhausted = false
		c.RemainingMicroUSD = 0
	}
	return c
}

// EnsureDefaultAISSpendCap seeds the default $10 AIS API key spend cap on first
// run and backfills any existing usage_ledger rows for that auth_id that have
// not yet been recorded in auth_spend_cap_ledger.
func (s *Store) EnsureDefaultAISSpendCap(ctx context.Context) error {
	now := nowUnixMilli()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO auth_spend_caps(
		auth_id, provider, label, cap_micro_usd, spent_micro_usd, enabled, created_at_unix_ms, updated_at_unix_ms
	) VALUES (?, 'gemini', 'Google AI Studio ($10)', ?, 0, 1, ?, ?)
	ON CONFLICT(auth_id) DO NOTHING`,
		DefaultAISAuthID, DefaultAISSpendCapMicroUSD, now, now); err != nil {
		return fmt.Errorf("seed default ais spend cap: %w", err)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT u.id FROM usage_ledger u
		WHERE u.auth_id = ?
		  AND NOT EXISTS (SELECT 1 FROM auth_spend_cap_ledger l WHERE l.ledger_id = u.id)`, DefaultAISAuthID)
	if err != nil {
		return fmt.Errorf("query unbacked ais ledger rows: %w", err)
	}
	var pendingIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		pendingIDs = append(pendingIDs, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	for _, ledgerID := range pendingIDs {
		if err := s.SyncAuthSpendCapForLedger(ctx, ledgerID); err != nil {
			return err
		}
	}
	return nil
}

// ListAuthSpendCaps returns every configured auth spend cap ordered by auth_id.
func (s *Store) ListAuthSpendCaps(ctx context.Context) ([]AuthSpendCap, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT
		c.auth_id, c.provider, c.label, c.cap_micro_usd, c.spent_micro_usd, c.enabled,
		c.created_at_unix_ms, c.updated_at_unix_ms,
		(SELECT COUNT(1) FROM auth_spend_cap_ledger l WHERE l.auth_id = c.auth_id) AS ledger_count
		FROM auth_spend_caps c
		ORDER BY c.auth_id`)
	if err != nil {
		return nil, fmt.Errorf("list auth spend caps: %w", err)
	}
	defer rows.Close()
	var out []AuthSpendCap
	for rows.Next() {
		var item AuthSpendCap
		var enabledInt int
		if err := rows.Scan(&item.AuthID, &item.Provider, &item.Label, &item.CapMicroUSD, &item.SpentMicroUSD, &enabledInt, &item.CreatedAtUnixMs, &item.UpdatedAtUnixMs, &item.LedgerCount); err != nil {
			return nil, fmt.Errorf("scan auth spend cap: %w", err)
		}
		item.Enabled = enabledInt != 0
		out = append(out, item.normalized())
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate auth spend caps: %w", err)
	}
	return out, nil
}

// GetAuthSpendCap fetches a single auth spend cap by auth_id.
func (s *Store) GetAuthSpendCap(ctx context.Context, authID string) (AuthSpendCap, error) {
	authID = strings.TrimSpace(authID)
	if authID == "" {
		return AuthSpendCap{}, fmt.Errorf("%w: auth_id is required", ErrInvalidArgument)
	}
	var item AuthSpendCap
	var enabledInt int
	err := s.db.QueryRowContext(ctx, `SELECT
		c.auth_id, c.provider, c.label, c.cap_micro_usd, c.spent_micro_usd, c.enabled,
		c.created_at_unix_ms, c.updated_at_unix_ms,
		(SELECT COUNT(1) FROM auth_spend_cap_ledger l WHERE l.auth_id = c.auth_id) AS ledger_count
		FROM auth_spend_caps c WHERE c.auth_id = ?`, authID).Scan(
		&item.AuthID, &item.Provider, &item.Label, &item.CapMicroUSD, &item.SpentMicroUSD, &enabledInt,
		&item.CreatedAtUnixMs, &item.UpdatedAtUnixMs, &item.LedgerCount)
	if errors.Is(err, sql.ErrNoRows) {
		return AuthSpendCap{}, fmt.Errorf("%w: auth spend cap %q not found", ErrInvalidArgument, authID)
	}
	if err != nil {
		return AuthSpendCap{}, fmt.Errorf("get auth spend cap: %w", err)
	}
	item.Enabled = enabledInt != 0
	return item.normalized(), nil
}

// UpsertAuthSpendCap creates or updates an auth spend cap's settings without
// resetting accumulated spent_micro_usd.
func (s *Store) UpsertAuthSpendCap(ctx context.Context, input AuthSpendCap) (AuthSpendCap, error) {
	authID := strings.TrimSpace(input.AuthID)
	if authID == "" {
		return AuthSpendCap{}, fmt.Errorf("%w: auth_id is required", ErrInvalidArgument)
	}
	if input.CapMicroUSD < 0 {
		return AuthSpendCap{}, fmt.Errorf("%w: cap_micro_usd must not be negative", ErrInvalidArgument)
	}
	provider := strings.TrimSpace(input.Provider)
	if provider == "" {
		provider = "gemini"
	}
	label := strings.TrimSpace(input.Label)
	now := nowUnixMilli()
	enabledInt := 0
	if input.Enabled {
		enabledInt = 1
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO auth_spend_caps(
		auth_id, provider, label, cap_micro_usd, spent_micro_usd, enabled, created_at_unix_ms, updated_at_unix_ms
	) VALUES (?, ?, ?, ?, 0, ?, ?, ?)
	ON CONFLICT(auth_id) DO UPDATE SET
		provider = CASE WHEN TRIM(excluded.provider) != '' THEN excluded.provider ELSE auth_spend_caps.provider END,
		label = CASE WHEN TRIM(excluded.label) != '' THEN excluded.label ELSE auth_spend_caps.label END,
		cap_micro_usd = excluded.cap_micro_usd,
		enabled = excluded.enabled,
		updated_at_unix_ms = excluded.updated_at_unix_ms`,
		authID, provider, label, input.CapMicroUSD, enabledInt, now, now)
	if err != nil {
		return AuthSpendCap{}, fmt.Errorf("upsert auth spend cap: %w", err)
	}
	return s.GetAuthSpendCap(ctx, authID)
}

// SyncAuthSpendCapForLedger idempotently computes the official Google AI Studio
// cost of a usage_ledger row and applies any delta to its auth_spend_caps entry.
func (s *Store) SyncAuthSpendCapForLedger(ctx context.Context, ledgerID string) error {
	ledgerID = strings.TrimSpace(ledgerID)
	if ledgerID == "" {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin auth spend cap sync: %w", err)
	}
	defer tx.Rollback()

	var authID, model, upstreamModel, resultLabel string
	var billedCost int64
	var usage money.TokenUsage
	err = tx.QueryRowContext(ctx, `SELECT
		COALESCE(auth_id, ''), model, COALESCE(upstream_response_model, ''),
		input_tokens, output_tokens, reasoning_tokens, cached_tokens, cache_read_tokens, cache_creation_tokens, total_tokens,
		cost_micro_usd, COALESCE(result, '')
		FROM usage_ledger WHERE id = ?`, ledgerID).Scan(
		&authID, &model, &upstreamModel,
		&usage.Input, &usage.Output, &usage.Reasoning, &usage.Cached, &usage.CacheRead, &usage.CacheCreation, &usage.ReportedTotal,
		&billedCost, &resultLabel)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load usage ledger for spend cap sync: %w", err)
	}
	authID = strings.TrimSpace(authID)
	if authID == "" {
		return nil
	}

	var capExists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM auth_spend_caps WHERE auth_id = ?`, authID).Scan(&capExists)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check auth spend cap existence: %w", err)
	}

	officialCost, ok := money.OfficialAIStudioCost(model, upstreamModel, usage, resultLabel)
	if !ok {
		officialCost = money.MicroUSD(billedCost)
	}

	var prevAuthID string
	var prevCost int64
	hadPrev := true
	err = tx.QueryRowContext(ctx, `SELECT auth_id, cost_micro_usd FROM auth_spend_cap_ledger WHERE ledger_id = ?`, ledgerID).Scan(&prevAuthID, &prevCost)
	if errors.Is(err, sql.ErrNoRows) {
		hadPrev = false
	} else if err != nil {
		return fmt.Errorf("load previous spend cap ledger: %w", err)
	}

	now := nowUnixMilli()
	if hadPrev {
		if prevAuthID == authID && prevCost == int64(officialCost) {
			return nil
		}
		if prevAuthID == authID {
			delta := int64(officialCost) - prevCost
			if _, err := tx.ExecContext(ctx, `UPDATE auth_spend_cap_ledger SET model = ?, cost_micro_usd = ?, updated_at_unix_ms = ? WHERE ledger_id = ?`,
				model, officialCost, now, ledgerID); err != nil {
				return fmt.Errorf("update auth spend cap ledger: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE auth_spend_caps SET
				spent_micro_usd = CASE WHEN spent_micro_usd + ? < 0 THEN 0 ELSE spent_micro_usd + ? END,
				updated_at_unix_ms = ?
				WHERE auth_id = ?`, delta, delta, now, authID); err != nil {
				return fmt.Errorf("adjust auth spend cap spent: %w", err)
			}
		} else {
			if _, err := tx.ExecContext(ctx, `UPDATE auth_spend_caps SET
				spent_micro_usd = CASE WHEN spent_micro_usd - ? < 0 THEN 0 ELSE spent_micro_usd - ? END,
				updated_at_unix_ms = ?
				WHERE auth_id = ?`, prevCost, prevCost, now, prevAuthID); err != nil {
				return fmt.Errorf("revert previous auth spend cap spent: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE auth_spend_cap_ledger SET auth_id = ?, model = ?, cost_micro_usd = ?, updated_at_unix_ms = ? WHERE ledger_id = ?`,
				authID, model, officialCost, now, ledgerID); err != nil {
				return fmt.Errorf("reassign auth spend cap ledger: %w", err)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE auth_spend_caps SET
				spent_micro_usd = spent_micro_usd + ?,
				updated_at_unix_ms = ?
				WHERE auth_id = ?`, officialCost, now, authID); err != nil {
				return fmt.Errorf("add reassigned auth spend cap spent: %w", err)
			}
		}
	} else {
		if _, err := tx.ExecContext(ctx, `INSERT INTO auth_spend_cap_ledger(
			ledger_id, auth_id, model, cost_micro_usd, created_at_unix_ms, updated_at_unix_ms
		) VALUES (?, ?, ?, ?, ?, ?)`, ledgerID, authID, model, officialCost, now, now); err != nil {
			return fmt.Errorf("insert auth spend cap ledger: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE auth_spend_caps SET
			spent_micro_usd = spent_micro_usd + ?,
			updated_at_unix_ms = ?
			WHERE auth_id = ?`, officialCost, now, authID); err != nil {
			return fmt.Errorf("increment auth spend cap spent: %w", err)
		}
	}
	return tx.Commit()
}

// RecalculateAuthSpendCap rebuilds auth_spend_cap_ledger and spent_micro_usd
// for authID directly from usage_ledger using Google AI Studio official pricing.
func (s *Store) RecalculateAuthSpendCap(ctx context.Context, authID string) (AuthSpendCap, error) {
	authID = strings.TrimSpace(authID)
	if authID == "" {
		return AuthSpendCap{}, fmt.Errorf("%w: auth_id is required", ErrInvalidArgument)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AuthSpendCap{}, fmt.Errorf("begin recalculate auth spend cap: %w", err)
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM auth_spend_caps WHERE auth_id = ?`, authID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AuthSpendCap{}, fmt.Errorf("%w: auth spend cap %q not found", ErrInvalidArgument, authID)
		}
		return AuthSpendCap{}, err
	}

	type ledgerRow struct {
		id            string
		model         string
		upstreamModel string
		usage         money.TokenUsage
		billedCost    int64
		resultLabel   string
	}
	rows, err := tx.QueryContext(ctx, `SELECT
		id, model, COALESCE(upstream_response_model, ''),
		input_tokens, output_tokens, reasoning_tokens, cached_tokens, cache_read_tokens, cache_creation_tokens, total_tokens,
		cost_micro_usd, COALESCE(result, '')
		FROM usage_ledger WHERE auth_id = ?`, authID)
	if err != nil {
		return AuthSpendCap{}, fmt.Errorf("query usage_ledger for recalculate: %w", err)
	}
	var items []ledgerRow
	for rows.Next() {
		var r ledgerRow
		if err := rows.Scan(&r.id, &r.model, &r.upstreamModel,
			&r.usage.Input, &r.usage.Output, &r.usage.Reasoning, &r.usage.Cached, &r.usage.CacheRead, &r.usage.CacheCreation, &r.usage.ReportedTotal,
			&r.billedCost, &r.resultLabel); err != nil {
			_ = rows.Close()
			return AuthSpendCap{}, err
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return AuthSpendCap{}, err
	}
	_ = rows.Close()

	if _, err := tx.ExecContext(ctx, `DELETE FROM auth_spend_cap_ledger WHERE auth_id = ?`, authID); err != nil {
		return AuthSpendCap{}, err
	}
	now := nowUnixMilli()
	var totalSpent int64
	for _, r := range items {
		officialCost, ok := money.OfficialAIStudioCost(r.model, r.upstreamModel, r.usage, r.resultLabel)
		if !ok {
			officialCost = money.MicroUSD(r.billedCost)
		}
		totalSpent += int64(officialCost)
		if _, err := tx.ExecContext(ctx, `INSERT INTO auth_spend_cap_ledger(
			ledger_id, auth_id, model, cost_micro_usd, created_at_unix_ms, updated_at_unix_ms
		) VALUES (?, ?, ?, ?, ?, ?)`, r.id, authID, r.model, officialCost, now, now); err != nil {
			return AuthSpendCap{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE auth_spend_caps SET spent_micro_usd = ?, updated_at_unix_ms = ? WHERE auth_id = ?`,
		totalSpent, now, authID); err != nil {
		return AuthSpendCap{}, err
	}
	if err := tx.Commit(); err != nil {
		return AuthSpendCap{}, err
	}
	return s.GetAuthSpendCap(ctx, authID)
}
