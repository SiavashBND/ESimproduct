package operations

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/siavashbnd/esimproduct/backend/internal/platform/dbgen"
	"github.com/siavashbnd/esimproduct/backend/internal/platform/httpx"
)

// Errors for idempotent execution.
var (
	ErrKeyReused  = httpx.Conflict("IDEMPOTENCY_KEY_REUSED", "This Idempotency-Key was already used for a different operation")
	ErrInProgress = httpx.Conflict("OPERATION_IN_PROGRESS", "An operation with this Idempotency-Key is still running")
)

// Store runs operations against external systems with idempotency and bookkeeping.
type Store struct{ q *dbgen.Queries }

// NewStore creates a Store.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{q: dbgen.New(pool)} }

// Run executes fn as an operation of the given kind/target.
//
// With a non-empty key the operation runs at most once: a repeat call with the same key
// returns the stored operation without calling fn (replayed=true). Without a key it always runs.
// fn's result is stored as JSON; a non-nil error from fn marks the operation failed and is
// returned together with the stored operation.
func (s *Store) Run(ctx context.Context, kind, target, key string, fn func(context.Context) (any, error)) (op dbgen.Operation, replayed bool, err error) {
	var k pgtype.Text
	if key != "" {
		if len(key) > 128 {
			return op, false, httpx.BadRequest("Idempotency-Key must be at most 128 characters")
		}
		k = pgtype.Text{String: key, Valid: true}
	}
	op, err = s.q.BeginOperation(ctx, dbgen.BeginOperationParams{Kind: kind, Target: target, IdempotencyKey: k})
	if errors.Is(err, pgx.ErrNoRows) { // key already exists
		prev, gerr := s.q.GetOperationByKey(ctx, k)
		if gerr != nil {
			return op, false, gerr
		}
		if prev.Kind != kind || prev.Target != target {
			return op, false, ErrKeyReused
		}
		if prev.Status == "pending" || prev.Status == "running" {
			return prev, true, ErrInProgress
		}
		return prev, true, nil
	}
	if err != nil {
		return op, false, err
	}

	res, runErr := fn(ctx)
	status, errText := "succeeded", pgtype.Text{}
	var result []byte
	if res != nil {
		result, _ = json.Marshal(res)
	}
	if runErr != nil {
		status, errText = "failed", pgtype.Text{String: runErr.Error(), Valid: true}
	}
	// Finish even if the request context was cancelled, otherwise the row would stay "running".
	fin, ferr := s.q.FinishOperation(context.WithoutCancel(ctx), dbgen.FinishOperationParams{ID: op.ID, Status: status, Result: result, Error: errText})
	if ferr != nil {
		return op, false, ferr
	}
	return fin, false, runErr
}
