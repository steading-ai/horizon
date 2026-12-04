package admin_test

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/steading-ai/horizon/internal/admin"
	"github.com/steading-ai/horizon/internal/store"
	"github.com/steading-ai/horizon/internal/testsupport"
)

// migrated is a database of the spec's own, migrated to this build, and
// the schema it is at. The suite's template is not migrated.
func migrated(ctx SpecContext) (string, int64) {
	GinkgoHelper()
	url := pg.EmptyDatabase(ctx)
	report, err := admin.Migrate(ctx, url)
	Expect(err).NotTo(HaveOccurred())
	Expect(report.Version).To(BeNumerically(">", 1))
	return url, report.Version
}

// snapshotsIn lists a directory, hidden files included, or nothing when it
// does not exist.
func snapshotsIn(dir string) []string {
	GinkgoHelper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	Expect(err).NotTo(HaveOccurred())
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// The snapshot an upgrade takes before it migrates: see
// docs/adrs/012-releases-follow-the-suite.md, "Before an upgrade migrates".
var _ = Describe("A snapshot only if behind", Label(testsupport.DBLabel), func() {
	var dir string

	BeforeEach(func() {
		dir = filepath.Join(GinkgoT().TempDir(), "backups")
	})

	It("is taken when the database's schema is behind the one named, into the directory, under a name of its own", func(ctx SpecContext) {
		url, schema := migrated(ctx)

		res, err := admin.TakeSnapshot(ctx, url, admin.SnapshotParams{Dir: dir, Keep: admin.DefaultSnapshotKeep, IfBehind: schema + 1})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Skipped).To(BeEmpty())
		Expect(res.SchemaVersion).To(Equal(schema))
		Expect(filepath.Dir(res.Path)).To(Equal(dir))
		Expect(filepath.Base(res.Path)).To(MatchRegexp(`^horizon-snapshot-\d{8}T\d{6}\.\d{3}Z-schema%d\.zip$`, schema))
		Expect(snapshotsIn(dir)).To(ConsistOf(filepath.Base(res.Path)), "the temporary file is gone")
		info, err := os.Stat(dir)
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Mode().Perm()).To(Equal(os.FileMode(0o700)))

		By("and it restores, so it is a backup and not just a file")
		restored, err := admin.Restore(ctx, pg.EmptyDatabase(ctx), admin.RestoreParams{Path: res.Path}, slog.New(slog.NewTextHandler(GinkgoWriter, nil)))
		Expect(err).NotTo(HaveOccurred())
		Expect(restored.SchemaVersion).To(Equal(schema))
	})

	It("is skipped, saying why, when the database is already at the schema named or past it", func(ctx SpecContext) {
		url, schema := migrated(ctx)
		for _, named := range []int64{schema, schema - 1} {
			res, err := admin.TakeSnapshot(ctx, url, admin.SnapshotParams{Dir: dir, Keep: 1, IfBehind: named})
			Expect(err).NotTo(HaveOccurred())
			Expect(res.Path).To(BeEmpty())
			Expect(res.SchemaVersion).To(Equal(schema))
			Expect(res.Skipped).To(Equal(fmtSkipped(schema, named)))
		}
		Expect(snapshotsIn(dir)).To(BeEmpty(), "nothing is written, not even the directory")
	})

	It("is skipped for a database horizon has never migrated, which has nothing to lose", func(ctx SpecContext) {
		res, err := admin.TakeSnapshot(ctx, pg.EmptyDatabase(ctx), admin.SnapshotParams{Dir: dir, Keep: 1, IfBehind: 1})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Path).To(BeEmpty())
		Expect(res.Skipped).To(ContainSubstring("nothing to lose"))
		Expect(snapshotsIn(dir)).To(BeEmpty())

		By("while without --if-behind such a database is refused")
		_, err = admin.TakeSnapshot(ctx, pg.EmptyDatabase(ctx), admin.SnapshotParams{Dir: dir, Keep: 1})
		Expect(err).To(MatchError(store.ErrNoSchema))
	})

	It("fails, leaving no file and every older snapshot, when it cannot be written", func(ctx SpecContext) {
		url, schema := migrated(ctx)
		first, err := admin.TakeSnapshot(ctx, url, admin.SnapshotParams{Dir: dir, Keep: 1})
		Expect(err).NotTo(HaveOccurred())

		Expect(os.Chmod(dir, 0o500)).To(Succeed())
		DeferCleanup(os.Chmod, dir, os.FileMode(0o700))
		_, err = admin.TakeSnapshot(ctx, url, admin.SnapshotParams{Dir: dir, Keep: 1, IfBehind: schema + 1})
		Expect(err).To(MatchError(ContainSubstring("create snapshot file")))
		Expect(snapshotsIn(dir)).To(ConsistOf(filepath.Base(first.Path)))
	})

	It("fails when the database cannot be reached, rather than skipping", func(ctx SpecContext) {
		_, err := admin.TakeSnapshot(ctx, "postgres://nobody@127.0.0.1:1/none?connect_timeout=2&sslmode=disable",
			admin.SnapshotParams{Dir: dir, Keep: 1, IfBehind: 1})
		Expect(err).To(HaveOccurred())
		Expect(snapshotsIn(dir)).To(BeEmpty())
	})
})

var _ = Describe("Snapshots in a directory", Label(testsupport.DBLabel), func() {
	It("keep the newest few, this one included, and leave every other file alone", func(ctx SpecContext) {
		url, _ := migrated(ctx)
		dir := GinkgoT().TempDir()
		// What an operator named by hand, and a temporary file a killed
		// snapshot left, are not snapshots this keeps count of.
		others := []string{"notes.txt", "horizon-snapshot-before.zip", ".horizon-snapshot-123.tmp"}
		for _, name := range others {
			Expect(os.WriteFile(filepath.Join(dir, name), []byte("the operator's\n"), 0o600)).To(Succeed())
		}

		var paths []string
		var removed []string
		for range 3 {
			res, err := admin.TakeSnapshot(ctx, url, admin.SnapshotParams{Dir: dir, Keep: 2})
			Expect(err).NotTo(HaveOccurred())
			paths = append(paths, res.Path)
			removed = append(removed, res.Removed...)
		}
		Expect(removed).To(ConsistOf(paths[0]))
		Expect(snapshotsIn(dir)).To(ConsistOf(append([]string{filepath.Base(paths[1]), filepath.Base(paths[2])}, others...)))
	})

	It("need exactly one of a file and a directory, and keep at least one", func(ctx SpecContext) {
		url, _ := migrated(ctx)
		dir := GinkgoT().TempDir()
		for _, params := range []admin.SnapshotParams{
			{},
			{File: filepath.Join(dir, "a.zip"), Dir: dir, Keep: 1},
			{Dir: dir, Keep: 0},
		} {
			_, err := admin.TakeSnapshot(ctx, url, params)
			Expect(err).To(HaveOccurred(), "%+v", params)
		}
		Expect(snapshotsIn(dir)).To(BeEmpty())
	})
})

// fmtSkipped is the reason a snapshot of a database at schema current is
// skipped when the schema named is named.
func fmtSkipped(current, named int64) string {
	return fmt.Sprintf("the database is at schema %d, not behind %d", current, named)
}
