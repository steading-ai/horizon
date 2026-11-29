package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ErrRestoreMismatch is what [Store.Restore] fails with when the database
// or the rows copied into it do not match the snapshot it was given.
var ErrRestoreMismatch = errors.New("the database does not match the snapshot")

// SchemaContents is what the connection's current schema holds, leaving out
// the members of extensions.
type SchemaContents struct {
	// Tables names every table, in name order.
	Tables []string
	// Others counts the views, sequences, routines, and types beside them.
	Others int
}

// Empty reports whether the schema holds nothing a migration would make.
func (c SchemaContents) Empty() bool { return len(c.Tables) == 0 && c.Others == 0 }

// schemaObjects lists what [Store.DropSchemaContents] drops, dependents
// first, each with the DROP that removes it and its name as SQL spells it.
// A sequence a column owns goes with its column, and an array or row type
// with what it belongs to, so neither is listed on its own.
const schemaObjects = `
	SELECT drop, name FROM (
		SELECT CASE c.relkind WHEN 'v' THEN 1 WHEN 'm' THEN 2 WHEN 'S' THEN 4 ELSE 3 END AS step,
		       CASE c.relkind WHEN 'v' THEN 'VIEW' WHEN 'm' THEN 'MATERIALIZED VIEW' WHEN 'S' THEN 'SEQUENCE' ELSE 'TABLE' END AS drop,
		       c.oid::regclass::text AS name, c.oid AS oid, 'pg_class'::regclass AS catalog
		  FROM pg_class c
		 WHERE c.relnamespace = current_schema()::regnamespace
		   AND c.relkind IN ('r', 'p', 'v', 'm', 'S')
		   AND NOT c.relispartition
		   AND NOT (c.relkind = 'S' AND EXISTS (
		                SELECT 1 FROM pg_depend d
		                 WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid
		                   AND d.refobjsubid > 0 AND d.deptype IN ('a', 'i')))
		UNION ALL
		SELECT 5, 'ROUTINE', p.oid::regprocedure::text, p.oid, 'pg_proc'::regclass
		  FROM pg_proc p
		 WHERE p.pronamespace = current_schema()::regnamespace
		UNION ALL
		SELECT CASE t.typtype WHEN 'd' THEN 6 ELSE 7 END,
		       CASE t.typtype WHEN 'd' THEN 'DOMAIN' ELSE 'TYPE' END,
		       t.oid::regtype::text, t.oid, 'pg_type'::regclass
		  FROM pg_type t
		  LEFT JOIN pg_class r ON r.oid = t.typrelid
		 WHERE t.typnamespace = current_schema()::regnamespace
		   AND (t.typtype IN ('e', 'r', 'd') OR (t.typtype = 'c' AND r.relkind = 'c'))
	) o
	WHERE NOT EXISTS (SELECT 1 FROM pg_depend e
	                   WHERE e.classid = o.catalog AND e.objid = o.oid AND e.deptype = 'e')
	ORDER BY step, name`

// SchemaContents reads what the connection's current schema holds, without
// locking or creating anything.
func (s *Store) SchemaContents(ctx context.Context) (SchemaContents, error) {
	rows, err := s.pool.Query(ctx, schemaObjects)
	if err != nil {
		return SchemaContents{}, fmt.Errorf("list the schema's contents: %w", err)
	}
	var contents SchemaContents
	for rows.Next() {
		var drop, name string
		if err := rows.Scan(&drop, &name); err != nil {
			rows.Close()
			return SchemaContents{}, fmt.Errorf("list the schema's contents: %w", err)
		}
		if drop == "TABLE" {
			contents.Tables = append(contents.Tables, name)
		} else {
			contents.Others++
		}
	}
	if err := rows.Err(); err != nil {
		return SchemaContents{}, fmt.Errorf("list the schema's contents: %w", err)
	}
	return contents, nil
}

// SchemaVersion reads the newest migration applied, 0 when none is.
func (s *Store) SchemaVersion(ctx context.Context) (int64, error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return 0, fmt.Errorf("connect to database: %w", err)
	}
	defer conn.Release()
	return schemaVersion(ctx, conn.Conn())
}

// DropSchemaContents drops everything [Store.SchemaContents] lists, with
// every row in it, in one transaction: afterwards the schema is as empty as
// one horizon never migrated, its privileges and owner untouched.
func (s *Store) DropSchemaContents(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := setLocal(ctx, tx, sessionSettings()); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, schemaObjects)
	if err != nil {
		return fmt.Errorf("list the schema's contents: %w", err)
	}
	drops, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([2]string, error) {
		var d [2]string
		err := row.Scan(&d[0], &d[1])
		return d, err
	})
	if err != nil {
		return fmt.Errorf("list the schema's contents: %w", err)
	}
	// Each name is the catalogue's own rendering, quoted where SQL needs
	// it. IF EXISTS covers an object an earlier CASCADE already took.
	for _, d := range drops {
		if _, err := tx.Exec(ctx, `DROP `+d[0]+` IF EXISTS `+d[1]+` CASCADE`); err != nil {
			return fmt.Errorf("drop %s %s: %w", strings.ToLower(d[0]), d[1], err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// OtherSessions counts the client sessions connected to this database apart
// from the one asking.
func (s *Store) OtherSessions(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM pg_stat_activity
		 WHERE datname = current_database() AND pid <> pg_backend_pid()
		   AND backend_type = 'client backend'`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count the database's sessions: %w", err)
	}
	return n, nil
}

// Restore copies a snapshot's rows back into a database whose schema is at
// exactly the snapshot's version and holds only what its migrations wrote,
// inside one transaction:
//
//   - it sets snap.Settings, so the COPY text reads back as it was written;
//   - it checks the schema version and every table's columns against snap;
//   - it empties every table of the rows the migrations wrote, the
//     instance row among them, which the snapshot's replaces;
//   - for each table, in snap's order, it runs `COPY name (columns) FROM
//     STDIN` over what open returns for it, then closes it;
//   - it checks that every table holds exactly the rows snap counts, and
//     that every resource's revisions run 1, 2, 3, … with each one's
//     validity ending where the next begins and only the last open;
//   - it sets every sequence, the ChangeSet sequence among them, to its
//     position in snap.
//
// Only then does it commit, so a restore that fails at any step leaves the
// rows as they were. A mismatch with snap is an [ErrRestoreMismatch].
func (s *Store) Restore(ctx context.Context, snap Snapshot, open func(table string) (io.ReadCloser, error)) error {
	for _, setting := range snap.Settings {
		if !slices.ContainsFunc(snapshotSettings, func(known [2]string) bool { return strings.EqualFold(known[0], setting[0]) }) {
			return fmt.Errorf("the snapshot sets %s, which a snapshot is never written under", setting[0])
		}
	}
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer conn.Release()
	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := setLocal(ctx, tx, append(sessionSettings(), snap.Settings...)); err != nil {
		return err
	}

	version, err := schemaVersion(ctx, tx)
	if err != nil {
		return err
	}
	if version != snap.SchemaVersion {
		return fmt.Errorf("%w: the database is at schema %d, the snapshot at %d", ErrRestoreMismatch, version, snap.SchemaVersion)
	}
	present, err := snapshotTables(ctx, tx)
	if err != nil {
		return err
	}
	if err := sameTables(snap.Tables, present); err != nil {
		return err
	}

	names := make([]string, len(snap.Tables))
	for i, t := range snap.Tables {
		names[i] = pgx.Identifier{t.Name}.Sanitize()
	}
	// Emptying in reverse order leaves no row referencing one already gone.
	for i := range slices.Backward(names) {
		if _, err := tx.Exec(ctx, `DELETE FROM `+names[i]); err != nil {
			return fmt.Errorf("empty %s: %w", snap.Tables[i].Name, err)
		}
	}
	for i, t := range snap.Tables {
		if err := copyIn(ctx, tx, names[i], t, open); err != nil {
			return err
		}
	}
	for i, t := range snap.Tables {
		var n int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+names[i]).Scan(&n); err != nil {
			return fmt.Errorf("count %s: %w", t.Name, err)
		}
		if n != t.Rows {
			return fmt.Errorf("%w: %s holds %d rows after the copy, and the snapshot lists %d", ErrRestoreMismatch, t.Name, n, t.Rows)
		}
	}
	if err := continuous(ctx, tx, snap.Tables); err != nil {
		return err
	}
	// The snapshot sets only the sequences the schema has, and every one.
	sequences, err := snapshotSequences(ctx, tx)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, seq := range sequences {
		have[seq.Name] = true
	}
	for _, seq := range snap.Sequences {
		if !have[seq.Name] {
			return fmt.Errorf("%w: the snapshot sets sequence %s, which the schema does not have", ErrRestoreMismatch, seq.Name)
		}
		delete(have, seq.Name)
	}
	if len(have) > 0 {
		return fmt.Errorf("%w: the snapshot does not set every sequence the schema has", ErrRestoreMismatch)
	}
	for _, seq := range snap.Sequences {
		if _, err := tx.Exec(ctx, `SELECT setval($1::regclass, $2, $3)`, pgx.Identifier{seq.Name}.Sanitize(), seq.LastValue, seq.IsCalled); err != nil {
			return fmt.Errorf("set sequence %s: %w", seq.Name, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// continuous checks every version table, a table <name>_versions keyed by
// <name>_id, for what its exclusion constraints cannot say: that each
// resource's revisions are 1, 2, 3, … with no gap, that each revision's
// validity ends exactly where the next one's begins, and that only the last
// is still open (docs/adrs/001-versioned-tables-for-snapshot-reads.md).
func continuous(ctx context.Context, tx pgx.Tx, tables []SnapshotTable) error {
	for _, t := range tables {
		prefix, ok := strings.CutSuffix(t.Name, "_versions")
		if !ok || !slices.Contains(t.Columns, prefix+"_id") {
			continue
		}
		id := pgx.Identifier{prefix + "_id"}.Sanitize()
		var broken int64
		var example *string
		err := tx.QueryRow(ctx, `
			SELECT count(*), min(id) FROM (
				SELECT `+id+` AS id, revision, valid_to,
				       row_number() OVER w AS nth,
				       lead(valid_from) OVER w AS next_from
				  FROM `+pgx.Identifier{t.Name}.Sanitize()+`
				WINDOW w AS (PARTITION BY `+id+` ORDER BY revision)
			) v
			WHERE revision <> nth
			   OR (next_from IS NULL AND valid_to IS NOT NULL)
			   OR (next_from IS NOT NULL AND valid_to IS DISTINCT FROM next_from)`).Scan(&broken, &example)
		if err != nil {
			return fmt.Errorf("check %s: %w", t.Name, err)
		}
		if broken > 0 {
			return fmt.Errorf("%w: %d revisions in %s break their resource's history, %s's among them", ErrRestoreMismatch, broken, t.Name, *example)
		}
	}
	return nil
}

// sameTables checks that the schema holds exactly the tables the snapshot
// lists, each with the same columns in the same order.
func sameTables(want, present []SnapshotTable) error {
	find := func(tables []SnapshotTable, name string) *SnapshotTable {
		if i := slices.IndexFunc(tables, func(t SnapshotTable) bool { return t.Name == name }); i >= 0 {
			return &tables[i]
		}
		return nil
	}
	for _, w := range want {
		p := find(present, w.Name)
		if p == nil {
			return fmt.Errorf("%w: the snapshot holds table %s, which the schema does not", ErrRestoreMismatch, w.Name)
		}
		if !slices.Equal(w.Columns, p.Columns) {
			return fmt.Errorf("%w: the snapshot holds %s with columns (%s), and the schema's are (%s)",
				ErrRestoreMismatch, w.Name, strings.Join(w.Columns, ", "), strings.Join(p.Columns, ", "))
		}
	}
	for _, p := range present {
		if find(want, p.Name) == nil {
			return fmt.Errorf("%w: the schema has table %s, which the snapshot does not hold", ErrRestoreMismatch, p.Name)
		}
	}
	return nil
}

// copyIn copies one table's rows in from what open returns for it.
func copyIn(ctx context.Context, tx pgx.Tx, name string, t SnapshotTable, open func(table string) (io.ReadCloser, error)) error {
	r, err := open(t.Name)
	if err != nil {
		return err
	}
	_, err = tx.Conn().PgConn().CopyFrom(ctx, r, `COPY `+name+` (`+columnList(t.Columns)+`) FROM STDIN`)
	if err := errors.Join(err, r.Close()); err != nil {
		return fmt.Errorf("copy %s: %w", t.Name, err)
	}
	return nil
}
