// Package store is horizon's data layer: sqlc-generated queries over the
// schema in migrations, the statements sqlc cannot represent, and the
// [Store] that owns the connection pool and the transactions those run in.
//
// Only internal/domain, internal/admin, and the spec harness import this
// package, and only this package reaches PostgreSQL: depguard enforces
// both, and forbidigo keeps [Raw] and [Store.Pool] to specs. The domain
// decides what to write; the store knows only how. See
// docs/architecture.md §3 and
// docs/adrs/007-following-the-wiki-where-skift-differs.md.
package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DefaultStatementTimeout is how long one statement may run before the
// server cancels it, until [Store.SetStatementTimeout] changes it.
const DefaultStatementTimeout = 30 * time.Second

// idleInTransactionTimeout ends a session left idle inside a transaction,
// which would otherwise hold the writer lock and block every other writer.
const idleInTransactionTimeout = time.Minute

// writerLock is the transaction-scoped advisory lock every mutation holds
// from before it reads what it validates until it commits, so writers run
// one at a time and in sequence order (docs/adrs/002-one-writer-at-a-time.md).
// It is horizon's own key, the bytes of "hz-write", and never the
// migration lock's.
const writerLock int64 = 0x687a2d7772697465

// Store wraps a pgx pool and hands out transactions.
type Store struct {
	pool             *pgxpool.Pool
	statementTimeout time.Duration
}

// NewPool opens a pool on databaseURL that scans timestamptz in UTC, so a
// value read from the database equals the same value after a JSON round
// trip. Every session runs under [DefaultStatementTimeout], reads outside a
// transaction included, and ends if left idle inside a transaction. The
// pool connects lazily, so a database that is down is reported by a ping,
// not here.
func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	params := config.ConnConfig.RuntimeParams
	if _, set := params["statement_timeout"]; !set {
		params["statement_timeout"] = strconv.FormatInt(DefaultStatementTimeout.Milliseconds(), 10)
	}
	if _, set := params["idle_in_transaction_session_timeout"]; !set {
		params["idle_in_transaction_session_timeout"] = strconv.FormatInt(idleInTransactionTimeout.Milliseconds(), 10)
	}
	config.AfterConnect = func(_ context.Context, conn *pgx.Conn) error {
		conn.TypeMap().RegisterType(&pgtype.Type{
			Name:  "timestamptz",
			OID:   pgtype.TimestamptzOID,
			Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC},
		})
		return nil
	}
	return pgxpool.NewWithConfig(ctx, config)
}

// FromPool wraps a pool the caller owns, and closes.
func FromPool(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, statementTimeout: DefaultStatementTimeout}
}

// Open opens a pool on databaseURL and wraps it. The store owns that pool:
// the caller closes it with [Store.Close].
func Open(ctx context.Context, databaseURL string) (*Store, error) {
	pool, err := NewPool(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	return FromPool(pool), nil
}

// Close closes the pool, waiting for every connection to be returned.
func (s *Store) Close() {
	s.pool.Close()
}

// Ping reports whether the database answers.
func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// SetStatementTimeout sets how long one statement may run in any
// transaction the store opens from now on. Zero or less disables it. Call
// it before the store is shared; it is not synchronized.
func (s *Store) SetStatementTimeout(d time.Duration) {
	s.statementTimeout = d
}

// Pool exposes the underlying pool, for specs that lay fixtures from
// outside a transaction. Code outside the store never calls it: forbidigo
// rejects it outside _test.go files.
func (s *Store) Pool() *pgxpool.Pool {
	return s.pool
}

// Queries returns the generated query set bound to the pool, for reads that
// need no transaction.
func (s *Store) Queries() *Queries {
	return New(s.pool)
}

// Tx is what a transactional operation receives: the generated queries bound
// to the transaction, and the store's hand-written statements as methods.
// The transaction itself stays inside the store, so a caller cannot send it
// SQL of its own.
type Tx struct {
	*Queries
	tx pgx.Tx
}

// Raw is the transaction under tx, for specs that write fixtures no query
// covers. Code outside the store never calls it: forbidigo rejects it
// outside _test.go files.
func Raw(tx Tx) pgx.Tx {
	return tx.tx
}

// WithTx runs fn in one read-committed transaction, for reads that need one
// coherent snapshot. Mutations use [Store.WithWriteTx], which takes the
// writer lock first; writing through WithTx would bypass it. A nil return commits;
// an error or a panic rolls back and propagates. Every statement runs under
// the store's statement timeout, set locally to the transaction so a pooled
// connection carries nothing over.
func (s *Store) WithTx(ctx context.Context, fn func(ctx context.Context, tx Tx) error) (err error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() {
		if r := recover(); r != nil {
			_ = tx.Rollback(ctx)
			panic(r)
		}
		if err != nil {
			if rerr := tx.Rollback(ctx); rerr != nil && !errors.Is(rerr, pgx.ErrTxClosed) {
				err = errors.Join(err, fmt.Errorf("rollback: %w", rerr))
			}
		}
	}()
	if s.statementTimeout > 0 {
		// SET takes no bind parameters; the value is an integer of
		// milliseconds, never client text.
		if _, err = tx.Exec(ctx, fmt.Sprintf("SET LOCAL statement_timeout = %d", s.statementTimeout.Milliseconds())); err != nil {
			return fmt.Errorf("set statement timeout: %w", err)
		}
	}
	if err = fn(ctx, Tx{Queries: New(tx), tx: tx}); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// WithWriteTx runs fn as a mutation: in one transaction that first takes
// the writer lock and draws the next changeset sequence under it, which is
// therefore commit order (docs/adrs/002-one-writer-at-a-time.md). fn
// receives the sequence before it reads anything it validates, so a
// mutation cannot read ahead of the lock. Reads use [Store.WithTx] or
// [Store.Queries] and never take the lock.
func (s *Store) WithWriteTx(ctx context.Context, fn func(ctx context.Context, tx Tx, seq int64) error) error {
	return s.WithTx(ctx, func(ctx context.Context, tx Tx) error {
		seq, err := tx.acquireWriter(ctx)
		if err != nil {
			return err
		}
		return fn(ctx, tx, seq)
	})
}

// acquireWriter takes the writer lock for the rest of the transaction and
// draws the next changeset sequence under it.
func (tx Tx) acquireWriter(ctx context.Context) (int64, error) {
	if _, err := tx.tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, writerLock); err != nil {
		return 0, fmt.Errorf("take writer lock: %w", err)
	}
	var seq int64
	if err := tx.tx.QueryRow(ctx, `SELECT nextval('changeset_seq')`).Scan(&seq); err != nil {
		return 0, fmt.Errorf("draw changeset sequence: %w", err)
	}
	return seq, nil
}
