package admin

import (
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/store/migrations"
	"github.com/steading-ai/horizon/internal/version"
)

// SnapshotFormat is the version of the snapshot file's layout, written in
// its manifest. A change a restore of an earlier layout cannot read raises
// it.
const SnapshotFormat = 1

// DefaultSnapshotKeep is how many snapshots [TakeSnapshot] leaves in a
// directory when the caller does not say.
const DefaultSnapshotKeep = 5

// Names inside a snapshot file, and of a file [TakeSnapshot] names itself.
const (
	snapshotPrefix   = "horizon-snapshot-"
	snapshotSuffix   = ".zip"
	snapshotTimeForm = "20060102T150405.000Z"
	manifestEntry    = "manifest.json"
	tableEntryDir    = "tables/"
	tableEntrySuffix = ".copy"
)

// ErrSchemaNotCarried refuses a snapshot whose schema version is not one of
// the migrations this build carries, so the build cannot rebuild the schema
// its rows were copied from: one taken by a newer horizon, for instance.
var ErrSchemaNotCarried = errors.New("this build does not carry the snapshot's schema")

// ErrDatabaseNotEmpty refuses a database whose schema already holds
// something, when the caller did not ask to drop it.
var ErrDatabaseNotEmpty = errors.New("the database is not empty")

// ErrSnapshotDamaged refuses a snapshot file that is not one
// [TakeSnapshot] could have written whole.
var ErrSnapshotDamaged = errors.New("the snapshot is damaged")

// SnapshotManifest is the manifest.json of a snapshot file, which is one
// zip archive holding:
//
//   - manifest.json, this manifest, as JSON;
//   - tables/<name>.copy for each table in Tables: the table's rows in
//     PostgreSQL's COPY text format (tab-separated, \N for NULL, one row per
//     line), written under Settings with the columns in Columns order.
//     Restoring one is `COPY name (columns) FROM STDIN` in a session with
//     the same Settings.
//
// Tables lists every table in horizon's schema, goose's among them, each
// after the tables its foreign keys reference. The entries are written in
// Tables order with the manifest last.
type SnapshotManifest struct {
	// Format is [SnapshotFormat].
	Format int `json:"format"`
	// HorizonVersion is the version of the horizon binary that took it.
	HorizonVersion string `json:"horizon_version"`
	// SchemaVersion is the newest migration applied when the copy began. A
	// restore migrates an empty database to exactly this version before
	// copying the rows back.
	SchemaVersion int64 `json:"schema_version"`
	// InstanceID is the instance the snapshot holds, which a restore keeps.
	InstanceID string `json:"instance_id"`
	// TakenAt is when the copy's transaction began, in UTC.
	TakenAt time.Time `json:"taken_at"`
	// PostgresVersion is the version of the server it was taken from.
	PostgresVersion string `json:"postgres_version"`
	// Settings are the session settings the COPY text was written under, as
	// [name, value] pairs, to set before reading it back.
	Settings [][2]string `json:"settings"`
	// Tables is every table, in an order a restore can copy them back in.
	Tables []SnapshotTable `json:"tables"`
	// Sequences is every sequence with its position, to set with setval
	// once the rows are back.
	Sequences []SnapshotSequence `json:"sequences"`
}

// SnapshotTable is one table in a [SnapshotManifest].
type SnapshotTable struct {
	Name    string   `json:"name"`
	Entry   string   `json:"entry"`
	Columns []string `json:"columns"`
	// Rows is how many rows the table held, and how many lines its entry
	// has.
	Rows int64 `json:"rows"`
}

// SnapshotSequence is one sequence in a [SnapshotManifest].
type SnapshotSequence struct {
	Name      string `json:"name"`
	LastValue int64  `json:"last_value"`
	IsCalled  bool   `json:"is_called"`
}

// SnapshotParams is what one [TakeSnapshot] does. Exactly one of File and
// Dir is set.
type SnapshotParams struct {
	// File is the path the snapshot is written to.
	File string
	// Dir is a directory the snapshot is written into, created with mode
	// 0700 when missing, under a name that sorts in the order snapshots
	// were taken: horizon-snapshot-<UTC time>-schema<version>.zip.
	Dir string
	// Keep is how many snapshots, this one included, are left in Dir
	// afterwards; older ones are removed. At least 1 with Dir, and unused
	// with File.
	Keep int
	// IfBehind, when positive, takes a snapshot only if the database's
	// schema version is below it.
	IfBehind int64
}

// SnapshotResult is what [TakeSnapshot] did.
type SnapshotResult struct {
	// Path is the snapshot file written; empty when none was.
	Path string `json:"path,omitempty"`
	// Skipped says why no snapshot was taken; empty when one was.
	Skipped       string          `json:"skipped,omitempty"`
	SchemaVersion int64           `json:"schema_version"`
	InstanceID    string          `json:"instance_id,omitempty"`
	Tables        []RestoredTable `json:"tables,omitempty"`
	// Removed lists the older snapshots removed from Dir to keep Keep.
	Removed  []string         `json:"removed,omitempty"`
	Manifest SnapshotManifest `json:"-"`
}

// RestoredTable is one table and its rows, in a result.
type RestoredTable struct {
	Name string `json:"name"`
	Rows int64  `json:"rows"`
}

// TakeSnapshot writes a snapshot of the database at databaseURL to
// params.File, or into params.Dir and then prunes that directory down to
// params.Keep snapshots: every table, the revisions, ChangeSets, external
// keys, idempotency receipts, and the instance among them, copied in one
// transaction while the service goes on writing. See [SnapshotManifest]
// for the file.
//
// It neither checks the schema against this build nor needs it current: a
// snapshot is of whatever schema the database is at, labelled with it.
// With params.IfBehind it first reads only the schema version, and when
// that is already at or above IfBehind, or is 0 because horizon has never
// migrated the database, returns with Skipped set, having written and
// removed nothing. Without IfBehind, a database horizon has never migrated
// fails with [store.ErrNoSchema].
//
// The file is written under a temporary name beside where it goes, synced,
// and renamed into place only once complete, so a snapshot that fails
// leaves no file under a snapshot's name and removes no older one. A
// failure to remove an older snapshot once the new one is in place is not
// an error: it is left for the next run, and Removed lists only what went.
func TakeSnapshot(ctx context.Context, databaseURL string, params SnapshotParams) (SnapshotResult, error) {
	switch {
	case (params.File == "") == (params.Dir == ""):
		return SnapshotResult{}, errors.New("name exactly one of a snapshot file and a snapshot directory")
	case params.Dir != "" && params.Keep < 1:
		return SnapshotResult{}, fmt.Errorf("keep must be at least 1, not %d", params.Keep)
	case params.IfBehind < 0:
		return SnapshotResult{}, fmt.Errorf("a schema version is positive, not %d", params.IfBehind)
	}
	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	if params.IfBehind > 0 {
		current, err := db.SchemaVersion(ctx)
		if err != nil {
			return SnapshotResult{}, err
		}
		if current == 0 {
			return SnapshotResult{Skipped: "the database has no horizon schema yet, so there is nothing to lose"}, nil
		}
		if current >= params.IfBehind {
			return SnapshotResult{
				SchemaVersion: current,
				Skipped:       fmt.Sprintf("the database is at schema %d, not behind %d", current, params.IfBehind),
			}, nil
		}
	}

	dir := filepath.Dir(params.File)
	if params.Dir != "" {
		dir = params.Dir
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return SnapshotResult{}, fmt.Errorf("create snapshot directory: %w", err)
		}
	}
	tmp, err := os.CreateTemp(dir, "."+snapshotPrefix+"*.tmp")
	if err != nil {
		return SnapshotResult{}, fmt.Errorf("create snapshot file: %w", err)
	}
	manifest, err := writeSnapshot(ctx, db, tmp)
	if err != nil {
		_ = tmp.Close()
		return SnapshotResult{}, errors.Join(err, removeTemp(tmp.Name()))
	}
	path := params.File
	if params.Dir != "" {
		path = filepath.Join(dir, snapshotName(manifest))
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return SnapshotResult{}, errors.Join(fmt.Errorf("name snapshot file: %w", err), removeTemp(tmp.Name()))
	}
	if err := syncDir(dir); err != nil {
		return SnapshotResult{}, errors.Join(fmt.Errorf("sync snapshot directory: %w", err), os.Remove(path))
	}
	res := SnapshotResult{Path: path, SchemaVersion: manifest.SchemaVersion, InstanceID: manifest.InstanceID, Manifest: manifest}
	for _, t := range manifest.Tables {
		res.Tables = append(res.Tables, RestoredTable{Name: t.Name, Rows: t.Rows})
	}
	if params.Dir != "" {
		res.Removed = pruneSnapshots(dir, filepath.Base(path), params.Keep)
	}
	return res, nil
}

// snapshotNamed matches the names [snapshotName] gives, and nothing else:
// a file an operator named by hand is not one pruning counts or removes.
var snapshotNamed = regexp.MustCompile(`^horizon-snapshot-\d{8}T\d{6}\.\d{3}Z-schema\d+\.zip$`)

// snapshotName is the name a snapshot taken into a directory gets, which
// sorts in the order snapshots were taken.
func snapshotName(m SnapshotManifest) string {
	return fmt.Sprintf("%s%s-schema%d%s", snapshotPrefix, m.TakenAt.UTC().Format(snapshotTimeForm), m.SchemaVersion, snapshotSuffix)
}

// pruneSnapshots removes all but the keep newest snapshots in dir, newest
// by name, and returns the paths it removed. Only files named as
// [snapshotName] names them count, so nothing else in dir is touched, a
// temporary file or one an operator named included. The
// snapshot named latest, the one just taken, is always kept, even if a
// clock set back has put a later name beside it.
func pruneSnapshots(dir, latest string, keep int) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		name := e.Name()
		if e.Type().IsRegular() && name != latest && snapshotNamed.MatchString(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	slices.Reverse(names)
	var removed []string
	for _, name := range names[min(keep-1, len(names)):] {
		path := filepath.Join(dir, name)
		if os.Remove(path) == nil {
			removed = append(removed, path)
		}
	}
	return removed
}

// writeSnapshot copies the database into f as a snapshot archive, then
// syncs and closes f.
func writeSnapshot(ctx context.Context, db *store.Store, f *os.File) (SnapshotManifest, error) {
	archive := zip.NewWriter(f)
	snap, err := db.Snapshot(ctx, func(table string) (io.Writer, error) {
		return archive.CreateHeader(&zip.FileHeader{Name: tableEntry(table), Method: zip.Deflate, Modified: time.Now()})
	})
	if err != nil {
		return SnapshotManifest{}, fmt.Errorf("copy database: %w", err)
	}
	m := SnapshotManifest{
		Format: SnapshotFormat, HorizonVersion: version.String(), SchemaVersion: snap.SchemaVersion, InstanceID: snap.InstanceID,
		TakenAt: snap.TakenAt.UTC(), PostgresVersion: snap.ServerVersion, Settings: snap.Settings,
	}
	for _, t := range snap.Tables {
		m.Tables = append(m.Tables, SnapshotTable{Name: t.Name, Entry: tableEntry(t.Name), Columns: t.Columns, Rows: t.Rows})
	}
	for _, s := range snap.Sequences {
		m.Sequences = append(m.Sequences, SnapshotSequence(s))
	}
	w, err := archive.CreateHeader(&zip.FileHeader{Name: manifestEntry, Method: zip.Deflate, Modified: m.TakenAt})
	if err != nil {
		return SnapshotManifest{}, err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return SnapshotManifest{}, err
	}
	if err := archive.Close(); err != nil {
		return SnapshotManifest{}, err
	}
	if err := f.Sync(); err != nil {
		return SnapshotManifest{}, err
	}
	return m, f.Close()
}

func tableEntry(table string) string { return tableEntryDir + table + tableEntrySuffix }

func removeTemp(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	return nil
}

// syncDir makes a rename into dir durable.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// RestoreParams is what one [Restore] does.
type RestoreParams struct {
	// Path is the snapshot file to restore.
	Path string
	// Clean drops everything in the database's schema first. Without it, a
	// database whose schema holds anything is refused.
	Clean bool
}

// RestoreResult is what one [Restore] did.
type RestoreResult struct {
	Path          string          `json:"path"`
	SchemaVersion int64           `json:"schema_version"`
	InstanceID    string          `json:"instance_id"`
	TakenAt       time.Time       `json:"taken_at"`
	TakenBy       string          `json:"taken_by"`
	Cleaned       bool            `json:"cleaned"`
	Tables        []RestoredTable `json:"tables"`
}

// Restore brings the database at databaseURL back to exactly the snapshot at
// params.Path: every ID, the instance, the revisions and ChangeSets, and the
// idempotency receipts, so a retried request replays as it did before. Only
// an operator runs it.
//
// Before it changes anything it reads the whole snapshot, refusing one whose
// entries do not match its manifest; refuses a snapshot whose schema version
// this build does not carry; and refuses a database whose schema holds
// anything, unless params.Clean, when it drops all of it. It warns on log
// when other sessions are connected, since the service should be stopped.
// It then migrates the empty database to exactly the snapshot's schema and
// copies the rows back in one transaction ([store.Store.Restore]). If either
// fails, it drops what it migrated, so the database is left empty; with
// params.Clean, what it held before is not brought back. Every check a file
// can answer, its entries, its row counts, and each resource's history,
// runs before anything is dropped, so what --clean can still lose to is a
// failure of the database itself while copying.
func Restore(ctx context.Context, databaseURL string, params RestoreParams, log *slog.Logger) (RestoreResult, error) {
	archive, err := zip.OpenReader(params.Path)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("open snapshot: %w", err)
	}
	defer func() { _ = archive.Close() }()
	manifest, err := readManifest(&archive.Reader)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("%w: %s: %w", ErrSnapshotDamaged, params.Path, err)
	}
	if err := checkSnapshot(&archive.Reader, manifest); err != nil {
		return RestoreResult{}, fmt.Errorf("%w: %s: %w", ErrSnapshotDamaged, params.Path, err)
	}

	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("open database: %w", err)
	}
	defer db.Close()
	others, err := db.OtherSessions(ctx)
	if err != nil {
		return RestoreResult{}, err
	}
	if others > 0 {
		log.Warn("other sessions are connected to the database; stop horizon serve before restoring, or what it writes is lost", "sessions", others)
	}

	m, err := migrations.Open(ctx, databaseURL)
	if err != nil {
		return RestoreResult{}, err
	}
	defer func() { _ = m.Close() }()
	if !slices.Contains(m.Versions(), manifest.SchemaVersion) {
		return RestoreResult{}, fmt.Errorf("%w: the snapshot is at schema %d, and this build carries schemas up to %d; restore it with a horizon whose migrations reach %d",
			ErrSchemaNotCarried, manifest.SchemaVersion, m.Latest(), manifest.SchemaVersion)
	}

	contents, err := db.SchemaContents(ctx)
	if err != nil {
		return RestoreResult{}, err
	}
	if !contents.Empty() {
		if !params.Clean {
			return RestoreResult{}, fmt.Errorf("%w: it holds %d tables; restore into an empty database, or pass --clean to drop everything it holds first", ErrDatabaseNotEmpty, len(contents.Tables))
		}
		if err := db.DropSchemaContents(ctx); err != nil {
			return RestoreResult{}, fmt.Errorf("clean the database: %w", err)
		}
		log.Info("dropped what the database held", "tables", len(contents.Tables))
	}

	if err := restoreInto(ctx, db, m, &archive.Reader, manifest); err != nil {
		if derr := db.DropSchemaContents(context.WithoutCancel(ctx)); derr != nil {
			return RestoreResult{}, errors.Join(err, fmt.Errorf("and dropping what the restore migrated: %w", derr))
		}
		return RestoreResult{}, err
	}
	res := RestoreResult{
		Path: params.Path, SchemaVersion: manifest.SchemaVersion, InstanceID: manifest.InstanceID,
		TakenAt: manifest.TakenAt, TakenBy: manifest.HorizonVersion, Cleaned: !contents.Empty(),
	}
	for _, t := range manifest.Tables {
		res.Tables = append(res.Tables, RestoredTable{Name: t.Name, Rows: t.Rows})
	}
	return res, nil
}

func restoreInto(ctx context.Context, db *store.Store, m *migrations.Migrator, archive *zip.Reader, manifest SnapshotManifest) error {
	if err := m.UpTo(ctx, manifest.SchemaVersion); err != nil {
		return fmt.Errorf("migrate to schema %d: %w", manifest.SchemaVersion, err)
	}
	snap := store.Snapshot{SchemaVersion: manifest.SchemaVersion, InstanceID: manifest.InstanceID, Settings: manifest.Settings}
	entries := map[string]string{}
	for _, t := range manifest.Tables {
		snap.Tables = append(snap.Tables, store.SnapshotTable{Name: t.Name, Columns: t.Columns, Rows: t.Rows})
		entries[t.Name] = t.Entry
	}
	for _, s := range manifest.Sequences {
		snap.Sequences = append(snap.Sequences, store.SnapshotSequence(s))
	}
	err := db.Restore(ctx, snap, func(table string) (io.ReadCloser, error) {
		f, err := archive.Open(entries[table])
		if err != nil {
			return nil, fmt.Errorf("open %s: %w", entries[table], err)
		}
		return f, nil
	})
	if err != nil {
		return fmt.Errorf("copy the rows back: %w", err)
	}
	return nil
}

func readManifest(archive *zip.Reader) (SnapshotManifest, error) {
	f, err := archive.Open(manifestEntry)
	if err != nil {
		return SnapshotManifest{}, fmt.Errorf("open its manifest: %w", err)
	}
	defer func() { _ = f.Close() }()
	var m SnapshotManifest
	if err := json.NewDecoder(f).Decode(&m); err != nil {
		return SnapshotManifest{}, fmt.Errorf("read its manifest: %w", err)
	}
	return m, nil
}

// checkSnapshot reads every table's entry through, so the archive's
// checksums are verified, and checks it against the manifest: the format is
// one this build reads, each table is listed once with columns, and each
// entry holds as many lines as the table has rows, the last one ended. COPY
// text escapes a newline within a value, so a line is a row.
func checkSnapshot(archive *zip.Reader, m SnapshotManifest) error {
	if m.Format != SnapshotFormat {
		return fmt.Errorf("its format is %d, and this build reads format %d", m.Format, SnapshotFormat)
	}
	if m.SchemaVersion <= 0 || len(m.Tables) == 0 || m.InstanceID == "" {
		return errors.New("its manifest names no schema version, instance, or tables")
	}
	seen := map[string]bool{}
	for _, t := range m.Tables {
		switch {
		case t.Name == "" || seen[t.Name]:
			return fmt.Errorf("its manifest lists table %q more than once, or without a name", t.Name)
		case len(t.Columns) == 0:
			return fmt.Errorf("its manifest lists no columns for %s", t.Name)
		}
		seen[t.Name] = true
		lines, err := countLines(archive, t.Entry)
		if err != nil {
			return err
		}
		if lines != t.Rows {
			return fmt.Errorf("%s holds %d rows, and its manifest lists %d", t.Entry, lines, t.Rows)
		}
		if err := checkHistory(archive, t); err != nil {
			return err
		}
	}
	return nil
}

// checkHistory reads a version table's entry, one <name>_versions keyed by
// <name>_id, and checks each resource's revisions as the restore will once
// the rows are in: 1, 2, 3, … with no gap, each one's validity ending
// where the next begins, and only the last open. Checking the file first
// means a restore with --clean refuses such a snapshot before it drops
// anything. A table of another shape is not read.
func checkHistory(archive *zip.Reader, t SnapshotTable) error {
	prefix, ok := strings.CutSuffix(t.Name, "_versions")
	if !ok {
		return nil
	}
	col := func(name string) int { return slices.Index(t.Columns, name) }
	id, rev, from, to := col(prefix+"_id"), col("revision"), col("valid_from"), col("valid_to")
	if id < 0 || rev < 0 || from < 0 || to < 0 {
		return nil
	}
	type version struct {
		revision int64
		from, to string
	}
	f, err := archive.Open(t.Entry)
	if err != nil {
		return fmt.Errorf("open %s: %w", t.Entry, err)
	}
	defer func() { _ = f.Close() }()
	versions := map[string][]version{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<16), 1<<28)
	for scanner.Scan() {
		// COPY text escapes a tab within a value, so a tab separates
		// columns; IDs, revisions, and sequences need no unescaping.
		fields := strings.Split(scanner.Text(), "\t")
		if len(fields) != len(t.Columns) {
			return fmt.Errorf("%s has a row of %d columns, and its manifest lists %d", t.Entry, len(fields), len(t.Columns))
		}
		n, err := strconv.ParseInt(fields[rev], 10, 64)
		if err != nil {
			return fmt.Errorf("%s has a revision %q that is not a number", t.Entry, fields[rev])
		}
		versions[fields[id]] = append(versions[fields[id]], version{revision: n, from: fields[from], to: fields[to]})
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read %s: %w", t.Entry, err)
	}
	for _, resource := range slices.Sorted(maps.Keys(versions)) {
		vs := versions[resource]
		slices.SortFunc(vs, func(a, b version) int { return cmp.Compare(a.revision, b.revision) })
		for i, v := range vs {
			last := i == len(vs)-1
			switch {
			case v.revision != int64(i+1):
				return fmt.Errorf("%s: %s's revisions skip from %d to %d", t.Entry, resource, i, v.revision)
			case last && v.to != `\N`:
				return fmt.Errorf("%s: %s's latest revision, %d, is closed at %s", t.Entry, resource, v.revision, v.to)
			case !last && v.to != vs[i+1].from:
				return fmt.Errorf("%s: %s's revision %d ends at %s, and revision %d begins at %s", t.Entry, resource, v.revision, v.to, vs[i+1].revision, vs[i+1].from)
			}
		}
	}
	return nil
}

func countLines(archive *zip.Reader, entry string) (int64, error) {
	if !strings.HasPrefix(entry, tableEntryDir) {
		return 0, fmt.Errorf("its manifest names %q, which is not a table's entry", entry)
	}
	f, err := archive.Open(entry)
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", entry, err)
	}
	defer func() { _ = f.Close() }()
	var (
		lines int64
		last  byte = '\n'
		buf        = make([]byte, 1<<16)
	)
	for {
		n, err := f.Read(buf)
		lines += int64(bytes.Count(buf[:n], []byte{'\n'}))
		if n > 0 {
			last = buf[n-1]
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("read %s: %w", entry, err)
		}
	}
	if last != '\n' {
		return 0, fmt.Errorf("%s ends partway through a row", entry)
	}
	return lines, nil
}
