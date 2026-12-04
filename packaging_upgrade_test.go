package horizon_test

import (
	"archive/zip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// specName is a name for something a spec creates in podman that no other
// run can be using: agents run the suite in parallel worktrees on one
// machine, and a fixed name would let one run adopt or tear down another's
// containers or image. The prefix marks leftovers as the specs'.
func specName(kind string) string {
	var b [4]byte
	_, err := rand.Read(b[:])
	Expect(err).NotTo(HaveOccurred())
	return "horizon-spec-" + kind + "-" + hex.EncodeToString(b[:])
}

// podmanIn runs podman in dir with the inherited environment, waits up to
// timeout for it, and returns how it went, whatever its exit.
func podmanIn(dir string, timeout time.Duration, args ...string) *gexec.Session {
	GinkgoHelper()
	return startIn(dir, "podman", args...).Wait(timeout)
}

// rpmIn is the one package for this machine's architecture with the given
// version in a directory.
func rpmIn(dist, version string) string {
	GinkgoHelper()
	found, err := filepath.Glob(filepath.Join(dist, "horizon-"+version+"-1.*.rpm"))
	Expect(err).NotTo(HaveOccurred())
	Expect(found).To(HaveLen(1))
	return found[0]
}

// snapshotlessRelease is the last release whose admin snapshot cannot skip,
// so the pre-install step has nothing to take a snapshot with.
const snapshotlessRelease = "v0.1.0"

// The database a spec's Fedora reaches. The password holds what a shell
// would expand, so a script that ran /etc/horizon/env, rather than reading
// it, would not reach the database.
const (
	podDatabasePassword = `s3cret$HOME`
	podDatabaseURL      = "postgres://horizon:" + podDatabasePassword + "@127.0.0.1:5432/horizon?sslmode=disable"
)

// The rpm's pre-install snapshot, upgrading between packages built here, on
// Fedora booted with systemd beside a PostgreSQL of its own in one pod.
// docs/adrs/012-releases-follow-the-suite.md, "Before an upgrade migrates".
// It needs podman, like the database specs, so it carries their label and
// stays out of `make test-unit`; Serial, because it compiles horizon three
// times and runs containers.
var _ = Describe("Upgrading the rpm", Label("db"), Serial, Ordered, func() {
	var (
		dir, base string
		schema    int64
		// installed carries this tree's migrations; same migrates nothing
		// further; migrating carries one migration more.
		installed, same, migrating string
		// snapshotless is the horizon snapshotlessRelease shipped, built
		// for the container.
		snapshotless string
	)

	BeforeAll(func() {
		dir = checkout()
		dist := filepath.Join(dir, "dist")
		schema = newestMigration(dir)
		build := func(version string) string {
			runIn(dir, 15*time.Minute, "make", "package", "VERSION="+version, "PACKAGE_ARCHES="+runtime.GOARCH)
			return rpmIn(dist, version)
		}
		installed = build("9.9.7")
		same = build("9.9.8")

		// The tree with one migration more, as the next release that
		// changes the schema would be.
		migration := fmt.Sprintf("internal/store/migrations/%05d_spec_upgrade.sql", schema+1)
		Expect(os.WriteFile(filepath.Join(dir, migration), []byte(
			"-- +goose Up\nCREATE TABLE spec_upgrade (id integer PRIMARY KEY);\n\n-- +goose Down\nDROP TABLE spec_upgrade;\n"), 0o644)).To(Succeed())
		migrating = build("9.9.9")

		// The release's own binary, from its own tree: what it lacks is the
		// point.
		old := GinkgoT().TempDir()
		archive := exec.Command("sh", "-c", `git archive "$1" | tar -x -C "$2"`, "sh", snapshotlessRelease, old)
		out, err := archive.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
		snapshotless = filepath.Join(GinkgoT().TempDir(), "horizon")
		compile := exec.Command("go", "build", "-trimpath", "-o", snapshotless, "./cmd/horizon")
		compile.Dir = old
		compile.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
		out, err = compile.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))

		// Fedora with what the package depends on, so a spec installs
		// horizon from its own files with every repository off.
		fedora := pinnedIn(".github/workflows/verify-release.yml", `(?m)^\s+image: (quay\.io/fedora/fedora:\S+)$`)
		base = specName("fedora")
		builder := specName("fedora-build")
		DeferCleanup(runIn, dir, time.Minute, "podman", "rm", "--force", "--ignore", builder)
		runIn(dir, 10*time.Minute, "podman", "run", "--name", builder, fedora, "dnf", "-y", "-q", "install", "systemd", "util-linux")
		runIn(dir, time.Minute, "podman", "commit", "--quiet", builder, base)
		DeferCleanup(runIn, dir, time.Minute, "podman", "rmi", "--force", "--ignore", base)
	})

	// sh runs a script in a container and returns its stdout, exactly.
	sh := func(container, script string) string {
		GinkgoHelper()
		session := podmanIn(dir, 2*time.Minute, "exec", container, "sh", "-c", script)
		Expect(session).To(gexec.Exit(0), script)
		return string(session.Out.Contents())
	}

	// host starts Fedora booted with systemd that has never had horizon
	// installed, beside an empty database in one pod, the PostgreSQL
	// compose.yaml runs. Both go when the spec ends. It returns their
	// names.
	host := func() (fedora, db string) {
		GinkgoHelper()
		pod := specName("pod")
		runIn(dir, time.Minute, "podman", "pod", "create", "--name", pod)
		DeferCleanup(runIn, dir, time.Minute, "podman", "pod", "rm", "--force", "--time", "0", pod)
		db, fedora = pod+"-db", pod+"-fedora"
		postgres := pinnedIn("compose.yaml", `(?m)^\s+image: (\S*/postgres:\S+)$`)
		runIn(dir, 5*time.Minute, "podman", "run", "--detach", "--pod", pod, "--name", db,
			"--env", "POSTGRES_USER=horizon", "--env", "POSTGRES_PASSWORD="+podDatabasePassword, "--env", "POSTGRES_DB=horizon", postgres)
		// horizon.service sandboxes itself, remounting parts of /proc and
		// /sys in a namespace of its own, which systemd can do in a
		// container only as it would on a host: with every capability and
		// nothing masked. Rootless, that is still only within the user's
		// own user namespace.
		runIn(dir, time.Minute, "podman", "run", "--detach", "--pod", pod, "--name", fedora, "--privileged", base, "/usr/sbin/init")
		Eventually(func() *gexec.Session {
			return podmanIn(dir, time.Minute, "exec", db, "pg_isready", "--quiet", "--host", "127.0.0.1", "--username", "horizon")
		}).WithTimeout(time.Minute).WithPolling(time.Second).Should(gexec.Exit(0))
		Eventually(func() string {
			return string(podmanIn(dir, time.Minute, "exec", fedora, "systemctl", "is-system-running").Out.Contents())
		}).WithTimeout(time.Minute).WithPolling(time.Second).Should(Or(Equal("running\n"), Equal("degraded\n")))
		return fedora, db
	}

	// dnf installs or upgrades a package from the host's disk with every
	// repository off, and returns how that went.
	dnf := func(container, verb, pkg string) *gexec.Session {
		GinkgoHelper()
		runIn(dir, time.Minute, "podman", "cp", pkg, container+":/tmp/")
		return podmanIn(dir, 3*time.Minute, "exec", container,
			"dnf", "-y", "--disablerepo=*", verb, "/tmp/"+filepath.Base(pkg))
	}

	// said is everything a dnf run printed.
	said := func(session *gexec.Session) string {
		return string(session.Out.Contents()) + string(session.Err.Contents())
	}

	// configure points /etc/horizon/env at the database beside it, quoted,
	// as an operator may write it.
	configure := func(fedora string) {
		GinkgoHelper()
		sh(fedora, `printf '%s\n' 'HORIZON_DATABASE_URL="`+podDatabaseURL+`"' >>/etc/horizon/env`)
	}

	// serve starts horizon.service, which is active once it has migrated
	// the database and is serving.
	serve := func(fedora string) {
		GinkgoHelper()
		session := podmanIn(dir, 3*time.Minute, "exec", fedora, "systemctl", "enable", "--now", "horizon.service")
		Expect(session).To(gexec.Exit(0), func() string {
			return string(podmanIn(dir, time.Minute, "exec", fedora, "journalctl", "--no-pager", "--unit", "horizon.service").Out.Contents())
		})
		Expect(sh(fedora, "systemctl is-active horizon.service")).To(Equal("active\n"))
	}

	schemaOf := func(db string) int64 {
		GinkgoHelper()
		session := podmanIn(dir, time.Minute, "exec", db, "psql", "--username", "horizon", "--dbname", "horizon",
			"--tuples-only", "--no-align", "--command", "SELECT max(version_id) FROM goose_db_version")
		Expect(session).To(gexec.Exit(0))
		v, err := strconv.ParseInt(strings.TrimSpace(string(session.Out.Contents())), 10, 64)
		Expect(err).NotTo(HaveOccurred())
		return v
	}

	// backups lists the snapshot directory, hidden files included.
	backups := func(fedora string) []string {
		GinkgoHelper()
		return strings.Fields(sh(fedora, "ls -A /var/lib/horizon/backups 2>/dev/null || :"))
	}

	// journal is what the pre-install step wrote to the journal.
	journal := func(fedora string) string {
		GinkgoHelper()
		return sh(fedora, "journalctl --no-pager --output cat --identifier horizon-upgrade")
	}

	It("An upgrade that migrates is snapshotted first", func() {
		By("given horizon is installed and serving a database")
		fedora, db := host()
		Expect(dnf(fedora, "install", installed)).To(gexec.Exit(0))
		configure(fedora)
		serve(fedora)
		Expect(schemaOf(db)).To(Equal(schema))

		By("when a package carrying a new migration is installed")
		session := dnf(fedora, "upgrade", migrating)
		Expect(session).To(gexec.Exit(0), said(session))

		By("then a snapshot at the old schema, taken by the old binary as the service's user, exists")
		files := backups(fedora)
		Expect(files).To(ConsistOf(MatchRegexp(`^horizon-snapshot-\S+-schema%d\.zip$`, schema)))
		path := "/var/lib/horizon/backups/" + files[0]
		Expect(sh(fedora, "stat -c '%U %G %a' "+path)).To(Equal("horizon horizon 600\n"))
		local := GinkgoT().TempDir()
		runIn(dir, time.Minute, "podman", "cp", fedora+":"+path, local)
		archive, err := zip.OpenReader(filepath.Join(local, files[0]))
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = archive.Close() }()
		f, err := archive.Open("manifest.json")
		Expect(err).NotTo(HaveOccurred())
		var manifest struct {
			HorizonVersion string `json:"horizon_version"`
			SchemaVersion  int64  `json:"schema_version"`
		}
		Expect(json.NewDecoder(f).Decode(&manifest)).To(Succeed())
		Expect(manifest.SchemaVersion).To(Equal(schema))
		Expect(manifest.HorizonVersion).To(Equal("9.9.7"), "the installed binary took it, before the new one ran")
		Expect(journal(fedora)).To(ContainSubstring("snapshot taken before installing 9.9.9: " + path))

		By("and the new release serves the migrated database")
		Expect(sh(fedora, "systemctl is-active horizon.service")).To(Equal("active\n"))
		Expect(sh(fedora, "horizon version")).To(Equal("9.9.9\n"))
		Expect(schemaOf(db)).To(Equal(schema + 1))
	})

	It("A failed snapshot means no upgrade", func() {
		By("given horizon is installed and the database cannot be reached")
		fedora, db := host()
		Expect(dnf(fedora, "install", installed)).To(gexec.Exit(0))
		configure(fedora)
		serve(fedora)
		runIn(dir, time.Minute, "podman", "stop", "--time", "2", db)

		By("when a newer package is installed")
		session := dnf(fedora, "upgrade", migrating)

		By("then the install fails, saying so to dnf and to the journal")
		Expect(session).NotTo(gexec.Exit(0))
		Expect(said(session)).To(ContainSubstring("snapshot before installing 9.9.9 failed"))
		Expect(said(session)).To(ContainSubstring("9.9.7 is still installed"))
		Expect(said(session)).To(MatchRegexp(`The snapshot said: .*connect to database: .*connection refused`), "the cause is the database, not the step")
		Expect(journal(fedora)).To(ContainSubstring("9.9.7 is still installed"), "dnf5-automatic's report leaves scriptlet output out")

		By("and the installed version is unchanged")
		Expect(sh(fedora, "rpm -q horizon")).To(HavePrefix("horizon-9.9.7-1."))
		Expect(sh(fedora, "/usr/bin/horizon version")).To(Equal("9.9.7\n"))
		Expect(backups(fedora)).To(BeEmpty())
	})

	It("Nothing to migrate means no snapshot", func() {
		By("given horizon is installed at the newest schema")
		fedora, db := host()
		Expect(dnf(fedora, "install", installed)).To(gexec.Exit(0))
		configure(fedora)
		serve(fedora)
		Expect(schemaOf(db)).To(Equal(schema))

		By("when a package with no new migration is installed")
		session := dnf(fedora, "upgrade", same)
		Expect(session).To(gexec.Exit(0), said(session))
		Expect(sh(fedora, "rpm -q horizon")).To(HavePrefix("horizon-9.9.8-1."))

		By("then no snapshot is written, and it says why")
		Expect(backups(fedora)).To(BeEmpty())
		Expect(said(session)).To(ContainSubstring(fmt.Sprintf("the database is at schema %d, not behind %d", schema, schema)))
	})

	It("A first install takes no snapshot, even of a configured database it would migrate", func() {
		By("given a database a removed horizon served, and the settings it left")
		fedora, db := host()
		Expect(dnf(fedora, "install", installed)).To(gexec.Exit(0))
		configure(fedora)
		serve(fedora)
		sh(fedora, "dnf -y -q --disablerepo='*' remove horizon")
		Expect(schemaOf(db)).To(Equal(schema))

		By("when a package carrying a new migration is installed")
		session := dnf(fedora, "install", migrating)
		Expect(session).To(gexec.Exit(0), said(session))

		By("then no snapshot is written")
		Expect(backups(fedora)).To(BeEmpty())
		Expect(said(session)).NotTo(ContainSubstring("snapshot"))
	})

	It("The pre-install step alone creates the account on a host that never had one", func() {
		By("given a host with no horizon account and no horizon package")
		fedora, _ := host()
		Expect(podmanIn(dir, time.Minute, "exec", fedora, "getent", "passwd", "horizon")).NotTo(gexec.Exit(0))

		By("when the package's own pre-install step runs as rpm runs it on a first install, before any file lands")
		runIn(dir, time.Minute, "podman", "cp", migrating, fedora+":/tmp/")
		sh(fedora, "rpm -qp --queryformat '%{PREIN}' /tmp/"+filepath.Base(migrating)+" >/tmp/preinstall.sh")
		Expect(sh(fedora, "sh /tmp/preinstall.sh 1")).To(BeEmpty(), "a first install takes no snapshot and says nothing")

		By("then the account exists, as packaging/sysusers.d/horizon.conf declares it, and nothing was installed")
		Expect(sh(fedora, "getent passwd horizon | cut -d: -f1,6,7")).To(Equal("horizon:/var/lib/horizon:/usr/sbin/nologin\n"))
		Expect(podmanIn(dir, time.Minute, "exec", fedora, "rpm", "-q", "horizon")).NotTo(gexec.Exit(0))
		Expect(podmanIn(dir, time.Minute, "exec", fedora, "test", "-e", "/usr/bin/horizon")).NotTo(gexec.Exit(0))
	})

	It("An upgrade from a release without admin snapshot --if-behind goes ahead and says no snapshot was taken", func() {
		By("given the installed binary is " + snapshotlessRelease + "'s, with /etc/horizon/env naming a database")
		fedora, _ := host()
		Expect(dnf(fedora, "install", installed)).To(gexec.Exit(0))
		configure(fedora)
		runIn(dir, time.Minute, "podman", "cp", snapshotless, fedora+":/usr/bin/horizon")

		By("when a package carrying a new migration is installed")
		session := dnf(fedora, "upgrade", migrating)

		By("then it is installed, and says why there is no snapshot")
		Expect(session).To(gexec.Exit(0), said(session))
		Expect(sh(fedora, "rpm -q horizon")).To(HavePrefix("horizon-9.9.9-1."))
		Expect(said(session)).To(ContainSubstring("no snapshot taken before installing 9.9.9: the installed horizon has no admin snapshot --if-behind"))
		Expect(journal(fedora)).To(ContainSubstring("no snapshot taken before installing 9.9.9"))
		Expect(backups(fedora)).To(BeEmpty())
	})

	It("An upgrade on a host whose settings name no database goes ahead and says no snapshot was taken", func() {
		By("given horizon is installed and /etc/horizon/env sets no HORIZON_DATABASE_URL")
		fedora, _ := host()
		Expect(dnf(fedora, "install", installed)).To(gexec.Exit(0))

		By("when a package carrying a new migration is installed")
		session := dnf(fedora, "upgrade", migrating)

		By("then it is installed, and says why there is no snapshot")
		Expect(session).To(gexec.Exit(0), said(session))
		Expect(sh(fedora, "rpm -q horizon")).To(HavePrefix("horizon-9.9.9-1."))
		Expect(said(session)).To(ContainSubstring("no snapshot taken before installing 9.9.9: /etc/horizon/env sets no HORIZON_DATABASE_URL"))
		Expect(journal(fedora)).To(ContainSubstring("sets no HORIZON_DATABASE_URL"))
		Expect(backups(fedora)).To(BeEmpty())
	})
})
