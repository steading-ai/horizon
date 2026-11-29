package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"
)

// snapshotLockTimeout bounds how long a snapshot or restore waits for a
// table's lock, so one blocked behind a migration fails rather than hangs.
const snapshotLockTimeout = 30 * time.Second

// snapshotSettings fix the text COPY writes, so that what one session
// writes another reads back the same whatever the server's defaults: dates
// in ISO order, timestamps in UTC, floats exact. A restore sets them before
// its COPY FROM. These are pg_dump's choices; see
// https://www.postgresql.org/docs/current/runtime-config-client.html.
var snapshotSettings = [][2]string{
	{"DateStyle", "ISO, MDY"},
	{"IntervalStyle", "postgres"},
	{"TimeZone", "UTC"},
	{"extra_float_digits", "3"},
	{"bytea_output", "hex"},
}

// sessionSettings lift the timeouts every pool session carries, since a
// large table may take long to copy, and bound the wait for a lock.
func sessionSettings() [][2]string {
	return [][2]string{
		{"statement_timeout", "0"},
		{"idle_in_transaction_session_timeout", "0"},
		{"lock_timeout", fmt.Sprint(snapshotLockTimeout.Milliseconds())},
	}
}

// Snapshot describes one consistent copy of every table in horizon's
// schema, as [Store.Snapshot] took it.
type Snapshot struct {
	// SchemaVersion is the newest migration applied when the copy began.
	SchemaVersion int64
	// InstanceID is the instance the database holds.
	InstanceID string
	// TakenAt is when the copy's transaction began.
	TakenAt time.Time
	// ServerVersion is the PostgreSQL server's version string.
	ServerVersion string
	// Settings are the session settings the COPY text was written under,
	// in the order they were set.
	Settings [][2]string
	// Tables is every table copied, each after the tables its foreign keys
	// reference.
	Tables []SnapshotTable
	// Sequences is every sequence in the schema, by name.
	Sequences []SnapshotSequence
}

// SnapshotTable is one table as [Store.Snapshot] copied it.
type SnapshotTable struct {
	// Name is the table's name, unqualified.
	Name string
	// Columns names the columns copied, in the order each row holds them:
	// every stored column in table order, leaving out generated ones, such
	// as the search vectors, which COPY FROM does not take.
	Columns []string
	// Rows is how many rows the COPY wrote.
	Rows int64
}

// SnapshotSequence is one sequence's position when the copy was taken.
// Sequences are not transactional, so it may be ahead of every row the
// copy holds, never behind; a restore sets it with setval.
type SnapshotSequence struct {
	Name      string
	LastValue int64
	IsCalled  bool
}

// ErrNoSchema is what [Store.Snapshot] fails with on a database horizon has
// never migrated: there is nothing of horizon's in it to copy.
var ErrNoSchema = errors.New("the database has no horizon schema: no migration has been applied")

// querier is what both a connection and a transaction run a query on.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// schemaVersion is goose's version: the greatest version_id in its table,
// 0 when the table does not exist.
func schemaVersion(ctx context.Context, q querier) (int64, error) {
	var exists bool
	if err := q.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, goose.DefaultTablename).Scan(&exists); err != nil {
		return 0, fmt.Errorf("look for the migration table: %w", err)
	}
	if !exists {
		return 0, nil
	}
	var version int64
	err := q.QueryRow(ctx, `SELECT coalesce(max(version_id), 0) FROM `+pgx.Identifier{goose.DefaultTablename}.Sanitize()).Scan(&version)
	if err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return version, nil
}

// Snapshot copies every table in horizon's schema out with COPY, inside one
// REPEATABLE READ READ ONLY transaction, so the copy is of one moment while
// the service goes on writing. The tables are found in the catalogue, not
// listed by hand, so a table a migration adds is never left out: every
// ordinary table in the connection's current schema, goose's included, so
// the revisions, ChangeSets, external keys, idempotency receipts, and the
// instance are all copied.
//
// For each table, in [Snapshot.Tables] order, Snapshot calls open with the
// table's name and writes the table's rows to what it returns, in COPY's
// text format under [Snapshot.Settings]. A database horizon has never
// migrated fails with [ErrNoSchema].
func (s *Store) Snapshot(ctx context.Context, open func(table string) (io.Writer, error)) (Snapshot, error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("connect to database: %w", err)
	}
	defer conn.Release()
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Snapshot{}, fmt.Errorf("begin transaction: %w", err)
	}
	// The transaction only reads, so ending it without a commit loses
	// nothing.
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := setLocal(ctx, tx, append(sessionSettings(), snapshotSettings...)); err != nil {
		return Snapshot{}, err
	}

	// set_config runs as a query, so the snapshot every later read sees is
	// fixed by the first of these, before any table is read.
	snap := Snapshot{Settings: slices.Clone(snapshotSettings)}
	if err := tx.QueryRow(ctx, `SELECT transaction_timestamp(), current_setting('server_version')`).Scan(&snap.TakenAt, &snap.ServerVersion); err != nil {
		return Snapshot{}, fmt.Errorf("begin the snapshot: %w", err)
	}
	if snap.SchemaVersion, err = schemaVersion(ctx, tx); err != nil {
		return Snapshot{}, err
	}
	if snap.SchemaVersion == 0 {
		return Snapshot{}, ErrNoSchema
	}
	if err := tx.QueryRow(ctx, `SELECT id FROM instance`).Scan(&snap.InstanceID); err != nil {
		return Snapshot{}, fmt.Errorf("read the instance: %w", err)
	}

	tables, err := snapshotTables(ctx, tx)
	if err != nil {
		return Snapshot{}, err
	}
	names := make([]string, len(tables))
	for i, t := range tables {
		names[i] = pgx.Identifier{t.Name}.Sanitize()
	}
	// Holding every table's lock from here keeps a migration from changing
	// one the copy has yet to reach.
	if _, err := tx.Exec(ctx, `LOCK TABLE `+strings.Join(names, ", ")+` IN ACCESS SHARE MODE`); err != nil {
		return Snapshot{}, fmt.Errorf("lock the tables: %w", err)
	}
	for i := range tables {
		t := &tables[i]
		w, err := open(t.Name)
		if err != nil {
			return Snapshot{}, err
		}
		tag, err := tx.Conn().PgConn().CopyTo(ctx, w, `COPY `+names[i]+` (`+columnList(t.Columns)+`) TO STDOUT`)
		if err != nil {
			return Snapshot{}, fmt.Errorf("copy %s: %w", t.Name, err)
		}
		t.Rows = tag.RowsAffected()
	}
	snap.Tables = tables
	if snap.Sequences, err = snapshotSequences(ctx, tx); err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

func columnList(columns []string) string {
	quoted := make([]string, len(columns))
	for i, c := range columns {
		quoted[i] = pgx.Identifier{c}.Sanitize()
	}
	return strings.Join(quoted, ", ")
}

// snapshotTables finds every table to copy with its stored columns, ordered
// so that each follows the tables it references.
func snapshotTables(ctx context.Context, tx pgx.Tx) ([]SnapshotTable, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.relname::text,
		       array(SELECT a.attname::text FROM pg_attribute a
		              WHERE a.attrelid = c.oid AND a.attnum > 0
		                AND NOT a.attisdropped AND a.attgenerated = ''
		              ORDER BY a.attnum),
		       array(SELECT DISTINCT r.relname::text FROM pg_constraint f JOIN pg_class r ON r.oid = f.confrelid
		              WHERE f.conrelid = c.oid AND f.contype = 'f' AND f.confrelid <> c.oid)
		  FROM pg_class c
		 WHERE c.relnamespace = current_schema()::regnamespace
		   AND c.relkind IN ('r', 'p')
		   AND NOT c.relispartition
		 ORDER BY c.relname`)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	var (
		tables     []SnapshotTable
		references = map[string][]string{}
	)
	for rows.Next() {
		var (
			t    SnapshotTable
			refs []string
		)
		if err := rows.Scan(&t.Name, &t.Columns, &refs); err != nil {
			rows.Close()
			return nil, fmt.Errorf("list tables: %w", err)
		}
		references[t.Name] = refs
		tables = append(tables, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}
	return referencedFirst(tables, references), nil
}

// referencedFirst orders tables so that each comes after every table it
// references, taking the first in name order whenever several are free. A
// reference to itself, such as a contribution's supersession, places
// nothing. Tables caught in a cycle follow the rest, in name order.
func referencedFirst(tables []SnapshotTable, references map[string][]string) []SnapshotTable {
	remaining := slices.Clone(tables)
	slices.SortFunc(remaining, func(a, b SnapshotTable) int { return cmp.Compare(a.Name, b.Name) })
	placed, listed := map[string]bool{}, map[string]bool{}
	for _, t := range tables {
		listed[t.Name] = true
	}
	ordered := make([]SnapshotTable, 0, len(tables))
	for len(remaining) > 0 {
		next := slices.IndexFunc(remaining, func(t SnapshotTable) bool {
			for _, r := range references[t.Name] {
				if listed[r] && !placed[r] {
					return false
				}
			}
			return true
		})
		if next < 0 {
			return append(ordered, remaining...)
		}
		placed[remaining[next].Name] = true
		ordered = append(ordered, remaining[next])
		remaining = slices.Delete(remaining, next, next+1)
	}
	return ordered
}

// snapshotSequences reads the position of every sequence in the schema.
func snapshotSequences(ctx context.Context, tx pgx.Tx) ([]SnapshotSequence, error) {
	rows, err := tx.Query(ctx, `
		SELECT relname::text FROM pg_class
		 WHERE relnamespace = current_schema()::regnamespace AND relkind = 'S'
		 ORDER BY relname`)
	if err != nil {
		return nil, fmt.Errorf("list sequences: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("list sequences: %w", err)
	}
	sequences := make([]SnapshotSequence, len(names))
	for i, name := range names {
		sequences[i].Name = name
		err := tx.QueryRow(ctx, `SELECT last_value, is_called FROM `+pgx.Identifier{name}.Sanitize()).
			Scan(&sequences[i].LastValue, &sequences[i].IsCalled)
		if err != nil {
			return nil, fmt.Errorf("read sequence %s: %w", name, err)
		}
	}
	return sequences, nil
}

// setLocal sets each [name, value] for the rest of tx.
func setLocal(ctx context.Context, tx pgx.Tx, settings [][2]string) error {
	for _, setting := range settings {
		if _, err := tx.Exec(ctx, `SELECT set_config($1, $2, true)`, setting[0], setting[1]); err != nil {
			return fmt.Errorf("set %s: %w", setting[0], err)
		}
	}
	return nil
}
