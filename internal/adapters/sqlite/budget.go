package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jedrz/changegraph/internal/analysis"
)

const budgetSchemaVersion = 2

// Reserve holds amount micros when spent+reserved+amount fits the limit.
func (s *Store) Reserve(ctx context.Context, req analysis.ReservationRequest) (analysis.Reservation, error) {
	if err := ctx.Err(); err != nil {
		return analysis.Reservation{}, err
	}
	if err := validateReserve(req); err != nil {
		return analysis.Reservation{}, err
	}
	if req.HardCap && !req.PriceKnown {
		return analysis.Reservation{}, analysis.ErrPricingUnavailable
	}
	if err := s.ensureBudgetSchema(ctx); err != nil {
		return analysis.Reservation{}, err
	}

	hash := reservationHash(req)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return analysis.Reservation{}, err
	}
	defer tx.Rollback()

	if err := upsertBudget(ctx, tx, req); err != nil {
		return analysis.Reservation{}, err
	}
	if err := limitMatches(ctx, tx, req); err != nil {
		return analysis.Reservation{}, err
	}

	existing, found, err := loadReservation(ctx, tx, req.BudgetID, req.AttemptID)
	if err != nil {
		return analysis.Reservation{}, err
	}
	if found {
		if existing.hash != hash {
			return analysis.Reservation{}, analysis.ErrIdempotencyConflict
		}
		if err := tx.Commit(); err != nil {
			return analysis.Reservation{}, err
		}
		return existing.reservation(req.BudgetID, req.AttemptID), nil
	}

	var blocked string
	err = tx.QueryRowContext(ctx, `SELECT blocked_reason FROM budgets WHERE id = ?`, string(req.BudgetID)).Scan(&blocked)
	if err != nil {
		return analysis.Reservation{}, err
	}
	if blocked != "" {
		return analysis.Reservation{}, analysis.ErrPricingMismatch
	}

	res, err := tx.ExecContext(ctx, `
		UPDATE budgets
		SET reserved_micros = reserved_micros + ?
		WHERE id = ?
		  AND blocked_reason = ''
		  AND spent_micros + reserved_micros + ? <= limit_micros`,
		req.AmountMicros, string(req.BudgetID), req.AmountMicros,
	)
	if err != nil {
		return analysis.Reservation{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return analysis.Reservation{}, err
	}
	if n != 1 {
		return analysis.Reservation{}, analysis.ErrBudgetExceeded
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO budget_reservations (
			budget_id, attempt_id, analysis_id, amount_micros, model, token_ceiling,
			price_snapshot, payload_hash, status
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'reserved')`,
		string(req.BudgetID), req.AttemptID, req.AnalysisID, req.AmountMicros,
		req.Model, req.TokenCeiling, req.PriceSnapshot, hash,
	)
	if err != nil {
		return analysis.Reservation{}, err
	}
	if err := tx.Commit(); err != nil {
		return analysis.Reservation{}, err
	}
	return reservationFrom(req), nil
}

// Settle applies a known cost once, keeps an unknown hold, or releases a call that was not sent.
func (s *Store) Settle(ctx context.Context, result analysis.Settlement) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateSettlement(result); err != nil {
		return err
	}
	if err := s.ensureBudgetSchema(ctx); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	row, found, err := loadReservation(ctx, tx, result.BudgetID, result.AttemptID)
	if err != nil {
		return err
	}
	if !found {
		return analysis.ErrReservationNotFound
	}

	switch row.status {
	case "settled":
		if result.Kind == analysis.SettlementKnown && row.actual.Valid && row.actual.Int64 == result.ActualMicros {
			return tx.Commit()
		}
		return analysis.ErrIdempotencyConflict
	case "released":
		if result.Kind == analysis.SettlementNotSent {
			return tx.Commit()
		}
		return analysis.ErrIdempotencyConflict
	case "reserved":
		if err := applyReservedSettle(ctx, tx, result, row); err != nil {
			return err
		}
		return tx.Commit()
	default:
		return analysis.ErrInvalidReservation
	}
}

// Get returns the micro-USD limit, spent, and reserved totals.
func (s *Store) Get(ctx context.Context, id analysis.BudgetID) (analysis.BudgetState, error) {
	if err := ctx.Err(); err != nil {
		return analysis.BudgetState{}, err
	}
	if id == "" {
		return analysis.BudgetState{}, analysis.ErrInvalidReservation
	}
	if err := s.ensureBudgetSchema(ctx); err != nil {
		return analysis.BudgetState{}, err
	}
	var state analysis.BudgetState
	var currency string
	err := s.db.QueryRowContext(ctx, `
		SELECT limit_micros, spent_micros, reserved_micros, currency
		FROM budgets WHERE id = ?`, string(id),
	).Scan(&state.Limit, &state.Spent, &state.Reserved, &currency)
	if errors.Is(err, sql.ErrNoRows) {
		return analysis.BudgetState{}, analysis.ErrBudgetNotFound
	}
	if err != nil {
		return analysis.BudgetState{}, err
	}
	if currency != "USD" {
		return analysis.BudgetState{}, analysis.ErrInvalidReservation
	}
	return state, nil
}

func applyReservedSettle(ctx context.Context, tx *sql.Tx, result analysis.Settlement, row reservationRow) error {
	switch result.Kind {
	case analysis.SettlementUnknown:
		return nil
	case analysis.SettlementNotSent:
		res, err := tx.ExecContext(ctx, `
			UPDATE budgets
			SET reserved_micros = reserved_micros - ?
			WHERE id = ? AND reserved_micros >= ?`,
			row.amount, string(result.BudgetID), row.amount,
		)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return analysis.ErrInvalidReservation
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE budget_reservations
			SET status = 'released'
			WHERE budget_id = ? AND attempt_id = ? AND status = 'reserved'`,
			string(result.BudgetID), result.AttemptID,
		)
		return err
	case analysis.SettlementKnown:
		reason := ""
		if result.ActualMicros > row.amount {
			reason = "PRICING_MISMATCH"
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE budgets
			SET reserved_micros = reserved_micros - ?,
			    spent_micros = spent_micros + ?,
			    blocked_reason = CASE
			        WHEN ? != '' AND blocked_reason = '' THEN ?
			        ELSE blocked_reason
			    END
			WHERE id = ? AND reserved_micros >= ?`,
			row.amount, result.ActualMicros, reason, reason, string(result.BudgetID), row.amount,
		)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return analysis.ErrInvalidReservation
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE budget_reservations
			SET status = 'settled', actual_micros = ?
			WHERE budget_id = ? AND attempt_id = ? AND status = 'reserved'`,
			result.ActualMicros, string(result.BudgetID), result.AttemptID,
		)
		return err
	default:
		return analysis.ErrInvalidReservation
	}
}

func (s *Store) ensureBudgetSchema(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var version int
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version)
	if err != nil {
		return err
	}
	if version >= budgetSchemaVersion {
		return tx.Commit()
	}
	sqlBytes, err := fs.ReadFile(migrationFS, "migrations/002_budget.sql")
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, string(sqlBytes)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO schema_migrations (version) VALUES (?)`, budgetSchemaVersion); err != nil {
		return err
	}
	return tx.Commit()
}

func upsertBudget(ctx context.Context, tx *sql.Tx, req analysis.ReservationRequest) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO budgets (id, limit_micros, spent_micros, reserved_micros, blocked_reason, currency)
		VALUES (?, ?, 0, 0, '', 'USD')
		ON CONFLICT(id) DO NOTHING`,
		string(req.BudgetID), req.LimitMicros,
	)
	return err
}

func limitMatches(ctx context.Context, tx *sql.Tx, req analysis.ReservationRequest) error {
	var limit int64
	err := tx.QueryRowContext(ctx, `SELECT limit_micros FROM budgets WHERE id = ?`, string(req.BudgetID)).Scan(&limit)
	if err != nil {
		return err
	}
	if limit != req.LimitMicros {
		return analysis.ErrInvalidReservation
	}
	return nil
}

type reservationRow struct {
	hash     string
	amount   int64
	status   string
	analysis string
	model    string
	ceiling  int
	snapshot string
	actual   sql.NullInt64
}

func (r reservationRow) reservation(id analysis.BudgetID, attempt string) analysis.Reservation {
	return analysis.Reservation{
		BudgetID:      id,
		AnalysisID:    r.analysis,
		AttemptID:     attempt,
		AmountMicros:  r.amount,
		Model:         r.model,
		TokenCeiling:  r.ceiling,
		PriceSnapshot: r.snapshot,
	}
}

func loadReservation(ctx context.Context, tx *sql.Tx, id analysis.BudgetID, attempt string) (reservationRow, bool, error) {
	var row reservationRow
	err := tx.QueryRowContext(ctx, `
		SELECT payload_hash, amount_micros, status, analysis_id, model, token_ceiling, price_snapshot, actual_micros
		FROM budget_reservations
		WHERE budget_id = ? AND attempt_id = ?`,
		string(id), attempt,
	).Scan(&row.hash, &row.amount, &row.status, &row.analysis, &row.model, &row.ceiling, &row.snapshot, &row.actual)
	if errors.Is(err, sql.ErrNoRows) {
		return reservationRow{}, false, nil
	}
	if err != nil {
		return reservationRow{}, false, err
	}
	return row, true, nil
}

func reservationFrom(req analysis.ReservationRequest) analysis.Reservation {
	return analysis.Reservation{
		BudgetID:      req.BudgetID,
		AnalysisID:    req.AnalysisID,
		AttemptID:     req.AttemptID,
		AmountMicros:  req.AmountMicros,
		Model:         req.Model,
		TokenCeiling:  req.TokenCeiling,
		PriceSnapshot: req.PriceSnapshot,
	}
}

func validateReserve(req analysis.ReservationRequest) error {
	if req.BudgetID == "" || req.AnalysisID == "" || req.AttemptID == "" || req.Model == "" {
		return analysis.ErrInvalidReservation
	}
	if req.LimitMicros <= 0 || req.AmountMicros <= 0 || req.TokenCeiling < 0 {
		return analysis.ErrInvalidReservation
	}
	if req.PriceKnown && req.PriceSnapshot == "" {
		return analysis.ErrInvalidReservation
	}
	return nil
}

func validateSettlement(result analysis.Settlement) error {
	if result.BudgetID == "" || result.AttemptID == "" {
		return analysis.ErrInvalidReservation
	}
	switch result.Kind {
	case analysis.SettlementKnown:
		if result.ActualMicros < 0 {
			return analysis.ErrInvalidReservation
		}
	case analysis.SettlementUnknown, analysis.SettlementNotSent:
		return nil
	default:
		return analysis.ErrInvalidReservation
	}
	return nil
}

func reservationHash(req analysis.ReservationRequest) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf(
		"%s\n%s\n%s\n%d\n%d\n%s\n%d\n%s\n%t\n%t",
		req.BudgetID, req.AnalysisID, req.AttemptID, req.LimitMicros, req.AmountMicros,
		req.Model, req.TokenCeiling, req.PriceSnapshot, req.PriceKnown, req.HardCap,
	)))
	return hex.EncodeToString(sum[:])
}

var _ analysis.BudgetLedger = (*Store)(nil)
