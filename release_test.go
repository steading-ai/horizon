package horizon_test

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/cavaliergopher/rpm"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
)

// releasePlatforms are the platforms a release is built for, as they
// appear in asset names.
var releasePlatforms = []string{"linux_amd64", "linux_arm64", "darwin_amd64", "darwin_arm64"}

// releaseVersion is the version the specs build a release as. A plain
// version, as every release's is, and one the stamp can be found by in a
// binary that cannot run here: no dependency carries this string by
// chance.
const releaseVersion = "9.87.65"

// rpmArches maps each linux platform a release is built for to the
// architecture its rpm is named for.
var rpmArches = map[string]string{"linux_amd64": "x86_64", "linux_arm64": "aarch64"}

// archiveEntry is one member of a release archive: its header and bytes.
type archiveEntry struct {
	header *tar.Header
	body   []byte
}

// readArchive returns every member of a .tar.gz, in archive order.
func readArchive(path string) []archiveEntry {
	GinkgoHelper()
	f, err := os.Open(path)
	Expect(err).NotTo(HaveOccurred())
	defer func() { Expect(f.Close()).To(Succeed()) }()
	gz, err := gzip.NewReader(f)
	Expect(err).NotTo(HaveOccurred())

	var entries []archiveEntry
	for r := tar.NewReader(gz); ; {
		header, err := r.Next()
		if err == io.EOF {
			return entries
		}
		Expect(err).NotTo(HaveOccurred())
		body, err := io.ReadAll(r)
		Expect(err).NotTo(HaveOccurred())
		entries = append(entries, archiveEntry{header: header, body: body})
	}
}

// archivedBinary is the horizon binary inside a release archive.
func archivedBinary(path string) []byte {
	GinkgoHelper()
	for _, e := range readArchive(path) {
		if e.header.Name == "horizon" {
			return e.body
		}
	}
	Fail(path + " holds no horizon")
	return nil
}

// sha256File is the hex sha256 of a file's contents.
func sha256File(path string) string {
	GinkgoHelper()
	raw, err := os.ReadFile(path)
	Expect(err).NotTo(HaveOccurred())
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// archiveName is the name of a platform's archive in a release.
func archiveName(platform string) string {
	return "horizon_" + releaseVersion + "_" + platform + ".tar.gz"
}

// sbomName is the name of a platform's SBOM in a release.
func sbomName(platform string) string {
	return "horizon_" + releaseVersion + "_" + platform + ".cdx.json"
}

// newestMigration is the greatest version among goose's NNNNN_name.sql
// files in a tree, which is the schema a binary built from it migrates to.
func newestMigration(dir string) int64 {
	GinkgoHelper()
	files, err := filepath.Glob(filepath.Join(dir, "internal/store/migrations/*_*.sql"))
	Expect(err).NotTo(HaveOccurred())
	var newest int64
	for _, file := range files {
		prefix, _, _ := strings.Cut(filepath.Base(file), "_")
		v, err := strconv.ParseInt(prefix, 10, 64)
		Expect(err).NotTo(HaveOccurred(), file)
		newest = max(newest, v)
	}
	Expect(newest).To(BeNumerically(">", 0))
	return newest
}

// rpmName is the name of an architecture's rpm in a release, which
// pkgs.stead.ing relies on: the name horizon, the release's version, and
// the package release 1.
func rpmName(arch string) string {
	return "horizon-" + releaseVersion + "-1." + arch + ".rpm"
}

// packageSums maps each release archive and rpm to its sha256.
func packageSums(release string) map[string]string {
	GinkgoHelper()
	sums := map[string]string{}
	for _, platform := range releasePlatforms {
		sums[archiveName(platform)] = sha256File(filepath.Join(release, archiveName(platform)))
	}
	for _, arch := range rpmArches {
		sums[rpmName(arch)] = sha256File(filepath.Join(release, rpmName(arch)))
	}
	return sums
}

// commitEpoch is the time of the copy's one commit, which every timestamp
// in a release takes.
func commitEpoch(dir string) int64 {
	GinkgoHelper()
	cmd := exec.Command("git", "log", "-1", "--format=%ct")
	cmd.Dir = dir
	out, err := cmd.Output()
	Expect(err).NotTo(HaveOccurred())
	epoch, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	Expect(err).NotTo(HaveOccurred())
	return epoch
}

// What `make release` leaves in dist/release, which is what the release
// workflow uploads. docs/adrs/012-releases-follow-the-suite.md fixes the
// names.
//
// Serial, because each build compiles for four platforms: beside the
// suite's other specs it starves the ones that run `make lint` against
// their time budget.
var _ = Describe("The release", Serial, Ordered, func() {
	var dir, release string

	// The copy gets a commit of its own: the archives take every mtime
	// from it. One build serves every spec but the last, which rebuilds.
	BeforeAll(func() {
		dir = checkout()
		git(dir, "init", "-q")
		git(dir, "add", "-A")
		git(dir, "commit", "-q", "--no-verify", "-m", "initial")
		runIn(dir, 15*time.Minute, "make", "release", "VERSION="+releaseVersion)
		release = filepath.Join(dir, "dist", "release")
	})

	It("builds every platform's archive and SBOM, each linux architecture's rpm, and nothing else", func() {
		want := []string{"SHA256SUMS"}
		for _, platform := range releasePlatforms {
			want = append(want, archiveName(platform), sbomName(platform))
		}
		for _, arch := range rpmArches {
			want = append(want, rpmName(arch))
		}

		entries, err := os.ReadDir(release)
		Expect(err).NotTo(HaveOccurred())
		var got []string
		for _, e := range entries {
			got = append(got, e.Name())
		}
		Expect(got).To(ConsistOf(want))
	})

	It("puts the binary, the readme and the licence in each archive, owned by root, at the commit's time", func() {
		epoch := commitEpoch(dir)
		for _, platform := range releasePlatforms {
			var names []string
			for _, e := range readArchive(filepath.Join(release, archiveName(platform))) {
				names = append(names, e.header.Name)
				Expect(e.header.Uid).To(BeZero(), "%s in %s", e.header.Name, platform)
				Expect(e.header.Gid).To(BeZero(), "%s in %s", e.header.Name, platform)
				Expect(e.header.ModTime.Unix()).To(Equal(epoch), "%s in %s", e.header.Name, platform)
			}
			Expect(names).To(Equal([]string{"LICENSE.md", "README.md", "horizon"}), platform)
		}
	})

	It("stamps the archived binary with the version it was built as, and builds the web UI into it", func() {
		bin := filepath.Join(GinkgoT().TempDir(), "horizon")
		Expect(os.WriteFile(bin,
			archivedBinary(filepath.Join(release, archiveName("linux_"+runtime.GOARCH))), 0o755)).To(Succeed())
		out, err := exec.Command(bin, "version").Output()
		Expect(err).NotTo(HaveOccurred())
		Expect(strings.TrimSpace(string(out))).To(Equal(releaseVersion))

		doctor := exec.Command(bin, "doctor", "-o", "json", "--socket", filepath.Join(GinkgoT().TempDir(), "none.sock"))
		raw, _ := doctor.Output()
		var checks []struct{ Name, Status, Detail string }
		Expect(json.Unmarshal(raw, &checks)).To(Succeed(), string(raw))
		Expect(checks).To(ContainElement(SatisfyAll(
			HaveField("Name", "web_ui"),
			HaveField("Status", "ok"),
		)), "doctor finds the built web UI in the release binary")
	})

	// The darwin binaries cannot run here, so the stamp and the UI are
	// looked for in their bytes: the version, and the name of every asset
	// the web UI's build produced, which carries a hash of its content.
	It("stamps the darwin binaries too, and builds the web UI into them", func() {
		assets, err := os.ReadDir(filepath.Join(dir, "web", "dist", "assets"))
		Expect(err).NotTo(HaveOccurred())
		Expect(assets).NotTo(BeEmpty())
		for _, platform := range []string{"darwin_amd64", "darwin_arm64"} {
			darwin := archivedBinary(filepath.Join(release, archiveName(platform)))
			Expect(bytes.Contains(darwin, []byte(releaseVersion))).To(BeTrue(), platform)
			for _, asset := range assets {
				Expect(bytes.Contains(darwin, []byte(asset.Name()))).To(BeTrue(), "%s carries %s", platform, asset.Name())
			}
		}
	})

	It("lifts the linux archives' binaries to where the rpm build reads them", func() {
		for _, arch := range []string{"amd64", "arm64"} {
			staged, err := os.ReadFile(filepath.Join(dir, "dist", "horizon-linux-"+arch))
			Expect(err).NotTo(HaveOccurred())
			archived := archivedBinary(filepath.Join(release, archiveName("linux_"+arch)))
			Expect(bytes.Equal(staged, archived)).To(BeTrue(), arch)
		}
	})

	It("packs each linux archive's binary into the rpm for its architecture, at the release's version", func() {
		for platform, arch := range rpmArches {
			pkg, err := rpm.Open(filepath.Join(release, rpmName(arch)))
			Expect(err).NotTo(HaveOccurred(), arch)
			Expect(pkg.Name()).To(Equal("horizon"), arch)
			Expect(pkg.Version()).To(Equal(releaseVersion), arch)
			Expect(pkg.Release()).To(Equal("1"), arch)
			Expect(pkg.Architecture()).To(Equal(arch))
			Expect(pkg.License()).To(Equal("ISC"), arch)

			archived := sha256.Sum256(archivedBinary(filepath.Join(release, archiveName(platform))))
			var packed string
			for _, f := range pkg.Files() {
				if f.Name() == "/usr/bin/horizon" {
					packed = f.Digest()
				}
			}
			Expect(packed).To(Equal(hex.EncodeToString(archived[:])), "the header's digest of /usr/bin/horizon in %s", arch)
		}
	})

	// docs/adrs/012-releases-follow-the-suite.md, "Before an upgrade
	// migrates": the step the installed release runs needs both.
	It("gives each rpm a pre-install step that names the release's version and its newest migration", func() {
		for _, arch := range rpmArches {
			pkg, err := rpm.Open(filepath.Join(release, rpmName(arch)))
			Expect(err).NotTo(HaveOccurred(), arch)
			script := pkg.PreInstallScript()
			Expect(script).To(ContainSubstring("admin snapshot"), arch)
			Expect(script).To(ContainSubstring("\nversion="+releaseVersion+"\n"), arch)
			Expect(script).To(ContainSubstring(fmt.Sprintf("\nschema=%d\n", newestMigration(dir))), arch)
			Expect(script).NotTo(MatchRegexp(`@[A-Z_]+@`), arch)

			By("creating the account before any file lands, as the installed fragment declares it")
			fragment, err := os.ReadFile(filepath.Join(dir, "packaging/sysusers.d/horizon.conf"))
			Expect(err).NotTo(HaveOccurred())
			declared := regexp.MustCompile(`(?m)^u horizon .*$`).Find(fragment)
			Expect(declared).NotTo(BeNil())
			Expect(script).To(ContainSubstring("'"+string(declared)+"' |\n  systemd-sysusers --replace=/usr/lib/sysusers.d/horizon.conf -"), arch)
		}
	})

	// What a package records of when and where it was built is the
	// commit's time and no machine's name.
	It("stamps each rpm with the commit's time and no host's name", func() {
		epoch := commitEpoch(dir)
		host, err := os.Hostname()
		Expect(err).NotTo(HaveOccurred())
		for _, arch := range rpmArches {
			pkg, err := rpm.Open(filepath.Join(release, rpmName(arch)))
			Expect(err).NotTo(HaveOccurred(), arch)
			Expect(pkg.BuildTime().Unix()).To(Equal(epoch), arch)
			Expect(pkg.BuildHost()).To(Equal("reproducible"), arch)
			Expect(pkg.BuildHost()).NotTo(Equal(host), arch)
			for _, f := range pkg.Files() {
				Expect(f.ModTime().Unix()).To(Equal(epoch), "%s in %s", f.Name(), arch)
			}
		}
	})

	It("catalogues each archive as a CycloneDX SBOM naming its modules", func() {
		for _, platform := range releasePlatforms {
			raw, err := os.ReadFile(filepath.Join(release, sbomName(platform)))
			Expect(err).NotTo(HaveOccurred())
			var bom struct {
				BomFormat  string `json:"bomFormat"`
				Components []struct {
					Name string `json:"name"`
				} `json:"components"`
			}
			Expect(json.Unmarshal(raw, &bom)).To(Succeed(), platform)
			Expect(bom.BomFormat).To(Equal("CycloneDX"), platform)

			var names []string
			for _, c := range bom.Components {
				names = append(names, c.Name)
			}
			Expect(names).To(ContainElements("github.com/spf13/cobra", "tailscale.com"), platform)
		}
	})

	It("checksums every archive, SBOM and rpm in SHA256SUMS", func() {
		f, err := os.Open(filepath.Join(release, "SHA256SUMS"))
		Expect(err).NotTo(HaveOccurred())
		defer func() { Expect(f.Close()).To(Succeed()) }()

		var listed []string
		for lines := bufio.NewScanner(f); lines.Scan(); {
			sum, name, found := strings.Cut(lines.Text(), "  ")
			Expect(found).To(BeTrue(), "sha256sum format: %q", lines.Text())
			Expect(sha256File(filepath.Join(release, name))).To(Equal(sum), name)
			listed = append(listed, name)
		}

		var want []string
		for _, platform := range releasePlatforms {
			want = append(want, archiveName(platform), sbomName(platform))
		}
		for _, arch := range rpmArches {
			want = append(want, rpmName(arch))
		}
		Expect(listed).To(ConsistOf(want))
	})

	// The second build is of the same commit somewhere else: another path,
	// another umask, time zone and locale, and an empty Go build cache, so
	// neither the machine's state nor a cached compile can make two builds
	// agree that would otherwise differ.
	It("builds the same archives and rpms from the same commit, wherever and however it is built", func() {
		before := packageSums(release)

		other := filepath.Join(GinkgoT().TempDir(), "elsewhere")
		runIn(dir, time.Minute, "cp", "-a", dir, other)
		Expect(os.RemoveAll(filepath.Join(other, "dist"))).To(Succeed())
		Expect(os.RemoveAll(filepath.Join(other, "web", "dist"))).To(Succeed())

		build := exec.Command("sh", "-c", `umask 077 && exec make release VERSION="$0"`, releaseVersion)
		build.Dir = other
		build.Env = append(os.Environ(), "TZ=Pacific/Kiritimati", "LC_ALL=C", "LANG=C", "GOCACHE="+GinkgoT().TempDir())
		session, err := gexec.Start(build, GinkgoWriter, GinkgoWriter)
		Expect(err).NotTo(HaveOccurred())
		Expect(session.Wait(20 * time.Minute)).To(gexec.Exit(0))

		Expect(packageSums(filepath.Join(other, "dist", "release"))).To(Equal(before))
	})
})
