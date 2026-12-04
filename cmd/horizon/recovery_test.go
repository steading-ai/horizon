package main_test

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"io"
	neturl "net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"
	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1connect"
	"github.com/steading-ai/horizon/internal/client"
	"github.com/steading-ai/horizon/internal/config"
	"github.com/steading-ai/horizon/internal/testsupport"
	"github.com/steading-ai/horizon/internal/ulid"
)

// service is a Connect client of the instance's running server.
func (in instance) service() horizonv1connect.HorizonServiceClient {
	GinkgoHelper()
	cl, err := client.New(config.Settings{Socket: in.socket}, client.Identity{Kind: horizonv1.ClientKind_CLIENT_KIND_CLI, Label: "spec"})
	Expect(err).NotTo(HaveOccurred())
	return cl.Service
}

// populated is an instance with the demo seeded, a write made under a known
// idempotency key, and an instance ID of its own, so a restore that kept the
// template's would show.
type populated struct {
	instance
	instanceID string
	retry      *horizonv1.CreateAreaRequest
	first      *horizonv1.CreateAreaResponse
}

func populate(ctx context.Context) populated {
	GinkgoHelper()
	url := pg.DatabaseURL(ctx)
	id := ulid.New()
	Expect(testsupport.Exec(ctx, url, `UPDATE instance SET id = $1`, id)).To(Succeed())
	in := newInstance(url)
	in.serve()
	Expect(in.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))
	Expect(in.run("demo", "seed")).To(gexec.Exit(0))
	p := populated{instance: in, instanceID: id}
	p.retry = &horizonv1.CreateAreaRequest{IdempotencyKey: "keep-this-receipt", Mutation: &horizonv1.CreateAreaMutation{Name: "Made before the snapshot"}}
	var err error
	p.first, err = in.service().CreateArea(ctx, p.retry)
	Expect(err).NotTo(HaveOccurred())
	return p
}

// allChanges is every ChangeSet the service lists.
func allChanges(ctx context.Context, svc horizonv1connect.HorizonServiceClient) []*horizonv1.ChangeSet {
	GinkgoHelper()
	var out []*horizonv1.ChangeSet
	after := int64(0)
	for {
		res, err := svc.ListChanges(ctx, &horizonv1.ListChangesRequest{AfterCursor: after, PageSize: 200})
		Expect(err).NotTo(HaveOccurred())
		out = append(out, res.GetChangesets()...)
		after = res.GetNextCursor()
		if !res.GetHasMore() {
			return out
		}
	}
}

func historyOf(ctx context.Context, svc horizonv1connect.HorizonServiceClient, key string) *horizonv1.GetResourceHistoryResponse {
	GinkgoHelper()
	found, err := svc.LookupExternalKey(ctx, &horizonv1.LookupExternalKeyRequest{Type: horizonv1.ResourceType_RESOURCE_TYPE_RECORD, Namespace: "horizon.demo.v1", Key: key})
	Expect(err).NotTo(HaveOccurred())
	h, err := svc.GetResourceHistory(ctx, &horizonv1.GetResourceHistoryRequest{Ref: &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_RECORD, Id: found.GetResource().GetRecord().GetId()}})
	Expect(err).NotTo(HaveOccurred())
	h.Snapshot = nil
	return h
}

var _ = Describe("Restoring an operator snapshot into a new database", Label(testsupport.DBLabel), func() {
	It("answers history, changes, and a retried request exactly as before", func(ctx SpecContext) {
		p := populate(ctx)
		before := p.service()
		changes := allChanges(ctx, before)
		history := historyOf(ctx, before, "strategy-concierge")
		Expect(history.GetEntries()).To(HaveLen(2))

		By("taking a snapshot while the service runs")
		file := filepath.Join(GinkgoT().TempDir(), "horizon.snapshot")
		taken := p.run("admin", "snapshot", "--file", file)
		Expect(taken).To(gexec.Exit(0))
		Expect(jsonOut(taken)["instance_id"]).To(Equal(p.instanceID))

		By("restoring it into an empty database, which needs no bootstrap")
		restored := newInstance(pg.EmptyDatabase(ctx))
		r := restored.run("admin", "restore", "--file", file)
		Expect(r).To(gexec.Exit(0))
		Expect(jsonOut(r)["instance_id"]).To(Equal(p.instanceID))
		restored.serve()
		after := restored.service()

		By("every resource, revision, and ChangeSet exports as it did from the original")
		exportOf := func(in instance) []string {
			file := filepath.Join(GinkgoT().TempDir(), "export.jsonl")
			Expect(in.run("export", "--file", file)).To(gexec.Exit(0))
			raw, err := os.ReadFile(file)
			Expect(err).NotTo(HaveOccurred())
			lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
			return lines[1:] // the manifest names its own export
		}
		Expect(exportOf(restored)).To(Equal(exportOf(p.instance)))

		caps, err := after.GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
		Expect(err).NotTo(HaveOccurred())
		Expect(caps.GetInstanceId()).To(Equal(p.instanceID))
		got := allChanges(ctx, after)
		Expect(got).To(HaveLen(len(changes)))
		for i := range changes {
			Expect(proto.Equal(got[i], changes[i])).To(BeTrue(), "changeset %d", changes[i].GetSequence())
		}
		Expect(proto.Equal(historyOf(ctx, after, "strategy-concierge"), history)).To(BeTrue())

		By("replaying the request made before the snapshot, which writes nothing")
		replay, err := after.CreateArea(ctx, p.retry)
		Expect(err).NotTo(HaveOccurred())
		Expect(proto.Equal(replay, p.first)).To(BeTrue(), "%v", replay)
		Expect(allChanges(ctx, after)).To(HaveLen(len(changes)))

		By("and a new write follows every ChangeSet restored, the sequence never behind them")
		made, err := after.CreateArea(ctx, &horizonv1.CreateAreaRequest{IdempotencyKey: "after-restore", Mutation: &horizonv1.CreateAreaMutation{Name: "Made after the restore"}})
		Expect(err).NotTo(HaveOccurred())
		Expect(made.GetResult().GetCursor()).To(BeNumerically(">", changes[len(changes)-1].GetSequence()))
	})

	It("refuses a database that is not empty unless told to clean it, and a snapshot from a newer schema", func(ctx SpecContext) {
		p := populate(ctx)
		file := filepath.Join(GinkgoT().TempDir(), "horizon.snapshot")
		Expect(p.run("admin", "snapshot", "--file", file)).To(gexec.Exit(0))

		By("a migrated database, though it holds no records, is not empty")
		target := newInstance(pg.DatabaseURL(ctx))
		refused := target.run("admin", "restore", "--file", file)
		Expect(refused).To(gexec.Exit(1))
		Expect(errorOf(refused).Message).To(ContainSubstring("not empty"))
		cleaned := target.run("admin", "restore", "--file", file, "--clean")
		Expect(cleaned).To(gexec.Exit(0))
		Expect(jsonOut(cleaned)["cleaned"]).To(BeTrue())

		By("a snapshot whose schema this build does not carry is refused before anything changes")
		newer := filepath.Join(GinkgoT().TempDir(), "newer.snapshot")
		rewriteManifest(file, newer, func(m map[string]any) { m["schema_version"] = 99999 })
		empty := newInstance(pg.EmptyDatabase(ctx))
		refused = empty.run("admin", "restore", "--file", newer)
		Expect(refused).To(gexec.Exit(1))
		Expect(errorOf(refused).Message).To(ContainSubstring("does not carry the snapshot's schema"))
		Expect(empty.run("admin", "restore", "--file", file)).To(gexec.Exit(0), "the refusal changed nothing")
	})
})

// rewriteManifest copies the snapshot at from to to with its manifest
// edited.
func rewriteManifest(from, to string, edit func(map[string]any)) {
	GinkgoHelper()
	src, err := zip.OpenReader(from)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = src.Close() }()
	out, err := os.Create(to)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = out.Close() }()
	dst := zip.NewWriter(out)
	for _, f := range src.File {
		r, err := f.Open()
		Expect(err).NotTo(HaveOccurred())
		raw, err := io.ReadAll(r)
		Expect(err).NotTo(HaveOccurred())
		if f.Name == "manifest.json" {
			var m map[string]any
			Expect(json.Unmarshal(raw, &m)).To(Succeed())
			edit(m)
			raw, err = json.Marshal(m)
			Expect(err).NotTo(HaveOccurred())
		}
		w, err := dst.Create(f.Name)
		Expect(err).NotTo(HaveOccurred())
		_, err = w.Write(raw)
		Expect(err).NotTo(HaveOccurred())
	}
	Expect(dst.Close()).To(Succeed())
}

var _ = Describe("The logical export through the CLI", Label(testsupport.DBLabel), func() {
	It("writes a manifest, every item, and a completion whose counts match, with no receipt", func(ctx SpecContext) {
		p := populate(ctx)
		file := filepath.Join(GinkgoT().TempDir(), "export.jsonl")
		done := p.run("export", "--file", file, "--page-size", "7")
		Expect(done).To(gexec.Exit(0))
		summary := jsonOut(done)

		f, err := os.Open(file)
		Expect(err).NotTo(HaveOccurred())
		defer func() { _ = f.Close() }()
		var lines []map[string]json.RawMessage
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 1<<20), 1<<24)
		raw := strings.Builder{}
		for scanner.Scan() {
			raw.WriteString(scanner.Text())
			var line map[string]json.RawMessage
			Expect(json.Unmarshal(scanner.Bytes(), &line)).To(Succeed())
			Expect(line).To(HaveLen(1))
			lines = append(lines, line)
		}
		Expect(scanner.Err()).NotTo(HaveOccurred())
		Expect(lines[0]).To(HaveKey("manifest"))
		Expect(lines[len(lines)-1]).To(HaveKey("completion"))

		counted := map[string]int64{}
		for _, line := range lines[1 : len(lines)-1] {
			if c, ok := line["changeset"]; ok {
				Expect(c).NotTo(BeEmpty())
				counted["changesets"]++
				continue
			}
			var res map[string]json.RawMessage
			Expect(json.Unmarshal(line["resource"], &res)).To(Succeed())
			Expect(res).To(HaveLen(1))
			for k := range res {
				counted[map[string]string{"area": "areas", "reference": "references", "record": "records", "relation": "relations",
					"contribution": "contributions", "decision": "decisions", "assessment": "assessments", "placement": "placements"}[k]]++
			}
		}
		var completion struct {
			Counts map[string]string `json:"counts"`
			Total  string            `json:"total"`
		}
		Expect(json.Unmarshal(lines[len(lines)-1]["completion"], &completion)).To(Succeed())
		for name, n := range counted {
			Expect(completion.Counts[name]).To(Equal(itoa(n)), name)
		}
		Expect(completion.Counts).To(HaveLen(len(counted)))
		Expect(completion.Total).To(Equal(itoa(int64(len(lines) - 2))))
		Expect(summary["lines"]).To(BeEquivalentTo(len(lines)))
		Expect(counted["records"]).To(BeNumerically(">", 29), "the story records' earlier revisions are there too")

		By("and nothing of the idempotency receipts")
		Expect(raw.String()).NotTo(ContainSubstring("keep-this-receipt"))
		Expect(raw.String()).NotTo(ContainSubstring(`"idempotency_key"`))
	})
})

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

var _ = Describe("A snapshot whose history has a gap", Label(testsupport.DBLabel), func() {
	It("is refused by the restore before it changes anything", func(ctx SpecContext) {
		p := populate(ctx)
		file := filepath.Join(GinkgoT().TempDir(), "horizon.snapshot")
		Expect(p.run("admin", "snapshot", "--file", file)).To(gexec.Exit(0))

		By("ending one record revision's validity before the next begins, which no constraint forbids")
		broken := filepath.Join(GinkgoT().TempDir(), "broken.snapshot")
		rewriteEntry(file, broken, "tables/record_versions.copy", func(columns []string, rows [][]string) {
			from, to := slicesIndex(columns, "valid_from"), slicesIndex(columns, "valid_to")
			for _, row := range rows {
				if row[to] == `\N` {
					continue
				}
				f, t := atoi(row[from]), atoi(row[to])
				if t-f >= 2 {
					row[to] = itoa(t - 1)
					return
				}
			}
			Fail("the demo has no record revision long enough to shorten")
		})
		empty := newInstance(pg.EmptyDatabase(ctx))
		refused := empty.run("admin", "restore", "--file", broken)
		Expect(refused).To(gexec.Exit(1))
		Expect(errorOf(refused).Message).To(SatisfyAll(ContainSubstring("the snapshot is damaged"), ContainSubstring("record_versions")))
		Expect(empty.run("admin", "restore", "--file", file)).To(gexec.Exit(0), "the refusal changed nothing")

		By("and with --clean onto the populated database, it is refused before anything is dropped")
		records := len(jsonOut(p.run("record", "list", "-o", "json"))["records"].([]any))
		refused = p.run("admin", "restore", "--file", broken, "--clean")
		Expect(refused).To(gexec.Exit(1))
		Expect(errorOf(refused).Message).To(ContainSubstring("the snapshot is damaged"))
		Expect(jsonOut(p.run("record", "list", "-o", "json"))["records"]).To(HaveLen(records))
	})
})

// rewriteEntry copies the snapshot at from to to with one table's COPY rows
// edited; the manifest names the columns.
func rewriteEntry(from, to, entry string, edit func(columns []string, rows [][]string)) {
	GinkgoHelper()
	src, err := zip.OpenReader(from)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = src.Close() }()
	var manifest struct {
		Tables []struct {
			Entry   string   `json:"entry"`
			Columns []string `json:"columns"`
		} `json:"tables"`
	}
	mf, err := src.Open("manifest.json")
	Expect(err).NotTo(HaveOccurred())
	Expect(json.NewDecoder(mf).Decode(&manifest)).To(Succeed())
	var columns []string
	for _, t := range manifest.Tables {
		if t.Entry == entry {
			columns = t.Columns
		}
	}
	Expect(columns).NotTo(BeEmpty(), entry)
	out, err := os.Create(to)
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = out.Close() }()
	dst := zip.NewWriter(out)
	for _, f := range src.File {
		r, err := f.Open()
		Expect(err).NotTo(HaveOccurred())
		raw, err := io.ReadAll(r)
		Expect(err).NotTo(HaveOccurred())
		if f.Name == entry {
			var rows [][]string
			for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
				rows = append(rows, strings.Split(line, "\t"))
			}
			edit(columns, rows)
			var b strings.Builder
			for _, row := range rows {
				b.WriteString(strings.Join(row, "\t") + "\n")
			}
			raw = []byte(b.String())
		}
		w, err := dst.Create(f.Name)
		Expect(err).NotTo(HaveOccurred())
		_, err = w.Write(raw)
		Expect(err).NotTo(HaveOccurred())
	}
	Expect(dst.Close()).To(Succeed())
}

func slicesIndex(ss []string, s string) int {
	for i, x := range ss {
		if x == s {
			return i
		}
	}
	Fail("no column " + s)
	return -1
}

func atoi(s string) int64 {
	var n int64
	Expect(json.Unmarshal([]byte(s), &n)).To(Succeed())
	return n
}

var _ = Describe("doctor and the schema", Label(testsupport.DBLabel), func() {
	It("tells a migration pending apart from a schema this build cannot serve", func(ctx SpecContext) {
		By("a schema one migration behind is pending, with migrate as the fix")
		url := pg.DatabaseURL(ctx)
		Expect(testsupport.Exec(ctx, url, `DELETE FROM goose_db_version WHERE version_id = (SELECT max(version_id) FROM goose_db_version)`)).To(Succeed())
		in := newInstance(url)
		checks := checksOf(in.run("doctor", "-o", "json"))
		Expect(checks["schema"].Status).To(Equal("fail"))
		Expect(checks["schema"].Detail).To(ContainSubstring("migration pending"))
		Expect(checks["schema"].Fix).To(ContainSubstring("horizon admin migrate"))

		By("a schema whose floor is above this build is incompatible, with no migrate to offer")
		url = pg.DatabaseURL(ctx)
		Expect(testsupport.Exec(ctx, url, `UPDATE schema_floor SET version = 99999`)).To(Succeed())
		in = newInstance(url)
		checks = checksOf(in.run("doctor", "-o", "json"))
		Expect(checks["schema"].Status).To(Equal("fail"))
		Expect(checks["schema"].Detail).To(ContainSubstring("incompatible schema"))
		Expect(checks["schema"].Fix).NotTo(ContainSubstring("admin migrate"))
		Expect(checks["schema"].Fix).To(ContainSubstring("99999"))

		By("a current schema is ok, and a doctor with no database URL says how to check it")
		in = newInstance(pg.DatabaseURL(ctx))
		Expect(checksOf(in.run("doctor", "-o", "json"))["schema"].Status).To(Equal("ok"))
		bare := newInstance("")
		Expect(checksOf(bare.run("doctor", "-o", "json"))["schema"].Status).To(Equal("skip"))

		By("a database that does not exist is named as such, with nothing of its URL printed")
		u, err := neturl.Parse(pg.DatabaseURL(ctx))
		Expect(err).NotTo(HaveOccurred())
		u.Path = "/no_such_database_for_doctor"
		missing := newInstance(u.String())
		out := missing.run("doctor", "-o", "json")
		schema := checksOf(out)["schema"]
		Expect(schema.Status).To(Equal("fail"))
		Expect(schema.Detail).To(Equal("the database does not exist"))
		Expect(string(out.Out.Contents())).NotTo(ContainSubstring(u.Host))
		Expect(string(out.Out.Contents())).NotTo(ContainSubstring("no_such_database_for_doctor"))
	})
})

// The rpm's pre-install step runs this before an upgrade migrates, and
// journals what it prints. docs/adrs/012-releases-follow-the-suite.md,
// "Before an upgrade migrates".
var _ = Describe("admin snapshot --if-behind", Label(testsupport.DBLabel), func() {
	It("says whether it took a snapshot, and why not when it did not", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		dir := filepath.Join(GinkgoT().TempDir(), "backups")
		status := jsonOut(in.run("admin", "migrate"))
		schema := int64(status["version"].(float64))

		skipped := jsonOut(in.run("admin", "snapshot", "--dir", dir, "--if-behind", strconv.FormatInt(schema, 10)))
		Expect(skipped).To(HaveKeyWithValue("skipped", ContainSubstring("not behind")))
		Expect(skipped).NotTo(HaveKey("path"))
		Expect(dir).NotTo(BeADirectory())

		taken := jsonOut(in.run("admin", "snapshot", "--dir", dir, "--if-behind", strconv.FormatInt(schema+1, 10)))
		Expect(taken).NotTo(HaveKey("skipped"))
		Expect(taken).To(HaveKeyWithValue("path", HavePrefix(dir+"/horizon-snapshot-")))
		Expect(taken["path"]).To(BeARegularFile())
	})

	It("refuses an ambiguous or meaningless request as a usage mistake", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		dir := GinkgoT().TempDir()
		for _, args := range [][]string{
			{},
			{"--file", filepath.Join(dir, "a.zip"), "--dir", dir},
			{"--file", filepath.Join(dir, "a.zip"), "--keep", "2"},
			{"--dir", dir, "--keep", "0"},
			{"--dir", dir, "--if-behind", "-1"},
			{"--dir", dir, "--if-behind", "0"},
		} {
			Expect(in.run(append([]string{"admin", "snapshot"}, args...)...)).To(gexec.Exit(2), "%v", args)
		}
		Expect(os.ReadDir(dir)).To(BeEmpty())
	})
})
