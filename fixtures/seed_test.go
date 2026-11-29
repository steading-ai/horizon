package fixtures_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"connectrpc.com/connect/v2"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	"github.com/steading-ai/horizon/fixtures"
	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1connect"
	"github.com/steading-ai/horizon/internal/admin"
	"github.com/steading-ai/horizon/internal/client"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/config"
	"github.com/steading-ai/horizon/internal/domain"
	"github.com/steading-ai/horizon/internal/server"
	"github.com/steading-ai/horizon/internal/server/interceptor"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("Seeding the demo into an empty instance", Label(testsupport.DBLabel), func() {
	It("matches the fixture's expected baseline", func(ctx SpecContext) {
		f, err := fixtures.Demo()
		Expect(err).NotTo(HaveOccurred())
		svc := startHorizon(ctx)
		caps, err := svc.GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
		Expect(err).NotTo(HaveOccurred())
		Expect(caps.GetDemoContent()).To(BeFalse(), "an empty instance holds no demo content")
		sum, err := fixtures.Seed(ctx, f, svc)
		Expect(err).NotTo(HaveOccurred())
		Expect(sum.Diverged).To(BeEmpty())
		Expect(sum.AlreadyPresent).To(BeEmpty())
		caps, err = svc.GetCapabilities(ctx, &horizonv1.GetCapabilitiesRequest{})
		Expect(err).NotTo(HaveOccurred())
		Expect(caps.GetDemoContent()).To(BeTrue(), "a seeded instance says it holds demo content")
		b := f.ExpectedBaseline

		By("the unique records")
		records := listRecords(ctx, svc, &horizonv1.ListRecordsRequest{Archive: horizonv1.ArchiveFilter_ARCHIVE_FILTER_INCLUDE})
		Expect(records).To(HaveLen(b.UniqueRecords))
		alias := map[string]string{}
		for _, r := range records {
			alias[r.GetId()] = r.GetExternalKeys()[0].GetKey()
		}

		By("the active and paused commitments")
		byState := func(state string) []string {
			st := &horizonv1.RecordState{}
			v, _ := codec.Value(horizonv1.CommitmentState(0).Descriptor(), state)
			st.State = &horizonv1.RecordState_Commitment{Commitment: horizonv1.CommitmentState(v.Number())}
			out := []string{}
			for _, r := range listRecords(ctx, svc, &horizonv1.ListRecordsRequest{States: []*horizonv1.RecordState{st}, Archive: horizonv1.ArchiveFilter_ARCHIVE_FILTER_INCLUDE}) {
				out = append(out, alias[r.GetId()])
			}
			return out
		}
		Expect(byState("active")).To(ConsistOf(b.ActiveCommitmentIDs))
		Expect(byState("paused")).To(ConsistOf(b.PausedCommitmentIDs))

		By("the active declared allocations, which the proposed and paused ones stay out of")
		p, err := svc.GetPortfolio(ctx, &horizonv1.GetPortfolioRequest{States: []horizonv1.CommitmentState{horizonv1.CommitmentState_COMMITMENT_STATE_ACTIVE}})
		Expect(err).NotTo(HaveOccurred())
		var totals []fixtures.DeclaredBaseline
		for _, t := range p.GetTotals() {
			totals = append(totals, fixtures.DeclaredBaseline{Resource: t.GetResource(), Unit: t.GetUnit(), Intent: codec.EnumName(t.GetIntent()), Amount: t.GetAmount()})
		}
		Expect(totals).To(ConsistOf(b.ActiveDeclaredAllocations))

		idOf := func(a string) string {
			for id, x := range alias {
				if x == a {
					return id
				}
			}
			Fail("no record " + a)
			return ""
		}
		areaID := func(a string) string {
			res, err := svc.LookupExternalKey(ctx, &horizonv1.LookupExternalKeyRequest{Type: horizonv1.ResourceType_RESOURCE_TYPE_AREA, Namespace: f.Namespace, Key: a})
			Expect(err).NotTo(HaveOccurred())
			return res.GetResource().GetArea().GetId()
		}

		By("a cross-area outcome appears once in a global or ancestor union")
		union := listRecords(ctx, svc, &horizonv1.ListRecordsRequest{Scope: &horizonv1.Scope{Scope: &horizonv1.Scope_Area{Area: &horizonv1.AreaScope{AreaId: areaID("area-steading"), IncludeDescendants: true}}}})
		count := 0
		for _, r := range union {
			if r.GetId() == idOf("outcome-adoption") {
				count++
			}
		}
		Expect(count).To(Equal(1))

		By("Writing shows the narrative in Now, Steading in Next, and the global view in Later")
		horizonIn := func(scope *horizonv1.Scope) string {
			res, err := svc.GetRoadmap(ctx, &horizonv1.GetRoadmapRequest{Scope: scope, PageSize: 200})
			Expect(err).NotTo(HaveOccurred())
			for _, e := range res.GetEntries() {
				if e.GetSubject().GetId() == idOf("outcome-narrative") {
					return e.GetPlacement().GetHorizon()
				}
			}
			return ""
		}
		Expect(horizonIn(&horizonv1.Scope{Scope: &horizonv1.Scope_Area{Area: &horizonv1.AreaScope{AreaId: areaID("area-writing")}}})).To(Equal("Now"))
		Expect(horizonIn(&horizonv1.Scope{Scope: &horizonv1.Scope_Area{Area: &horizonv1.AreaScope{AreaId: areaID("area-steading"), IncludeDescendants: true}}})).To(Equal("Next"))
		Expect(horizonIn(nil)).To(Equal("Later"))

		By("the maintenance outcome remains pursuing though its earlier assessment was met, and its latest is partly met")
		rec := getRecord(ctx, svc, idOf("outcome-recoverability"))
		Expect(rec.GetOutcome().GetState()).To(Equal(horizonv1.OutcomeState_OUTCOME_STATE_PURSUING))
		as, err := svc.ListAssessments(ctx, &horizonv1.ListAssessmentsRequest{OutcomeId: idOf("outcome-recoverability")})
		Expect(err).NotTo(HaveOccurred())
		Expect(as.GetAssessments()).To(HaveLen(2), "the earlier one stays visible")
		Expect(as.GetAssessments()[0].GetJudgment()).To(Equal(horizonv1.AssessmentJudgment_ASSESSMENT_JUDGMENT_PARTLY_MET))
		Expect(as.GetAssessments()[1].GetJudgment()).To(Equal(horizonv1.AssessmentJudgment_ASSESSMENT_JUDGMENT_MET))

		By("no active commitment targets the digest or the board-game possibility")
		for _, c := range listRecords(ctx, svc, &horizonv1.ListRecordsRequest{Kinds: []horizonv1.RecordKind{horizonv1.RecordKind_RECORD_KIND_COMMITMENT}}) {
			if c.GetCommitment().GetState() == horizonv1.CommitmentState_COMMITMENT_STATE_ACTIVE {
				Expect(alias[c.GetCommitment().GetTargetId()]).NotTo(BeElementOf("possibility-digest", "possibility-boardgame"))
			}
		}
		Expect(getRecord(ctx, svc, idOf("possibility-boardgame")).GetAreaIds()).To(BeEmpty(), "the board-game possibility is unassigned")

		By("the three revision stories leave real history, written as the seed")
		for _, st := range f.RevisionStories {
			h, err := svc.GetResourceHistory(ctx, &horizonv1.GetResourceHistoryRequest{Ref: &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_RECORD, Id: idOf(st.RecordID)}})
			Expect(err).NotTo(HaveOccurred())
			Expect(len(h.GetEntries())).To(BeNumerically(">", 1), st.RecordID)
		}
		Expect(sum.Created).To(ContainElements("story-strategy-concierge", "story-inquiry-practice", "story-commitment-research"))
		changes, err := svc.ListChanges(ctx, &horizonv1.ListChangesRequest{PageSize: 200})
		Expect(err).NotTo(HaveOccurred())
		Expect(changes.GetChangesets()).NotTo(BeEmpty())
		for _, cs := range changes.GetChangesets() {
			Expect(cs.GetClient().GetKind()).To(Equal(horizonv1.ClientKind_CLIENT_KIND_SEED), "every ChangeSet the seed made")
		}
		Expect(getRecord(ctx, svc, idOf("strategy-concierge")).GetStrategy().GetState()).To(Equal(horizonv1.StrategyState_STRATEGY_STATE_SUPERSEDED))
	})
})

var _ = Describe("Rerunning the seed", Label(testsupport.DBLabel), func() {
	It("creates nothing and makes no ChangeSet", func(ctx SpecContext) {
		f, err := fixtures.Demo()
		Expect(err).NotTo(HaveOccurred())
		svc := startHorizon(ctx)
		first, err := fixtures.Seed(ctx, f, svc)
		Expect(err).NotTo(HaveOccurred())
		head, err := svc.GetChangeHead(ctx, &horizonv1.GetChangeHeadRequest{})
		Expect(err).NotTo(HaveOccurred())

		again, err := fixtures.Seed(ctx, f, svc)
		Expect(err).NotTo(HaveOccurred())
		Expect(again.Created).To(BeEmpty())
		Expect(again.Diverged).To(BeEmpty())
		Expect(again.AlreadyPresent).To(ConsistOf(first.Created))
		after, err := svc.GetChangeHead(ctx, &horizonv1.GetChangeHeadRequest{})
		Expect(err).NotTo(HaveOccurred())
		Expect(after.GetCursor()).To(Equal(head.GetCursor()))
	})

	It("reports an edited demo record as diverged and leaves the edit in place", func(ctx SpecContext) {
		f, err := fixtures.Demo()
		Expect(err).NotTo(HaveOccurred())
		svc := startHorizon(ctx)
		_, err = fixtures.Seed(ctx, f, svc)
		Expect(err).NotTo(HaveOccurred())
		found, err := svc.LookupExternalKey(ctx, &horizonv1.LookupExternalKeyRequest{Type: horizonv1.ResourceType_RESOURCE_TYPE_RECORD, Namespace: f.Namespace, Key: "outcome-ecosystem"})
		Expect(err).NotTo(HaveOccurred())
		rec := found.GetResource().GetRecord()
		_, err = svc.UpdateRecord(ctx, &horizonv1.UpdateRecordRequest{IdempotencyKey: "edit", Mutation: &horizonv1.UpdateRecordMutation{
			RecordId: rec.GetId(), ExpectedRevision: rec.GetMeta().GetRevision(), Patch: &horizonv1.RecordPatch{Title: "Renamed by a person"}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title"}}}})
		Expect(err).NotTo(HaveOccurred())

		again, err := fixtures.Seed(ctx, f, svc)
		Expect(err).NotTo(HaveOccurred())
		Expect(again.Diverged).To(Equal([]string{"outcome-ecosystem"}))
		Expect(again.Created).To(BeEmpty())
		Expect(getRecord(ctx, svc, rec.GetId()).GetTitle()).To(Equal("Renamed by a person"))
	})
})

var _ = Describe("Rerunning after people changed demo content", Label(testsupport.DBLabel), func() {
	It("reports each change, including zero values and archiving, and finishes the seed", func(ctx SpecContext) {
		f, err := fixtures.Demo()
		Expect(err).NotTo(HaveOccurred())
		svc := startHorizon(ctx)
		_, err = fixtures.Seed(ctx, f, svc)
		Expect(err).NotTo(HaveOccurred())
		lookup := func(a string) *horizonv1.Record {
			found, err := svc.LookupExternalKey(ctx, &horizonv1.LookupExternalKeyRequest{Type: horizonv1.ResourceType_RESOURCE_TYPE_RECORD, Namespace: f.Namespace, Key: a})
			Expect(err).NotTo(HaveOccurred())
			return found.GetResource().GetRecord()
		}
		patch := func(a string, p *horizonv1.RecordPatch, path string) {
			rec := lookup(a)
			_, err := svc.UpdateRecord(ctx, &horizonv1.UpdateRecordRequest{IdempotencyKey: "edit-" + a, Mutation: &horizonv1.UpdateRecordMutation{
				RecordId: rec.GetId(), ExpectedRevision: rec.GetMeta().GetRevision(), Patch: p, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{path}}}})
			Expect(err).NotTo(HaveOccurred())
		}
		patch("interest-reading", &horizonv1.RecordPatch{Tags: []string{"added"}}, "tags")
		patch("outcome-ecosystem", &horizonv1.RecordPatch{Body: "A body the fixture leaves empty"}, "body")
		sketch := lookup("interest-sketching")
		_, err = svc.ArchiveRecord(ctx, &horizonv1.ArchiveRecordRequest{IdempotencyKey: "archive", Mutation: &horizonv1.ArchiveRecordMutation{RecordId: sketch.GetId(), ExpectedRevision: sketch.GetMeta().GetRevision()}})
		Expect(err).NotTo(HaveOccurred())

		By("a person resumes the paused research commitment")
		research := lookup("commitment-research")
		_, err = svc.TransitionRecord(ctx, &horizonv1.TransitionRecordRequest{IdempotencyKey: "resume", Mutation: &horizonv1.TransitionRecordMutation{
			RecordId: research.GetId(), ExpectedRevision: research.GetMeta().GetRevision(), To: &horizonv1.RecordState{State: &horizonv1.RecordState_Commitment{Commitment: horizonv1.CommitmentState_COMMITMENT_STATE_ACTIVE}}}})
		Expect(err).NotTo(HaveOccurred())

		again, err := fixtures.Seed(ctx, f, svc)
		Expect(err).NotTo(HaveOccurred())
		Expect(again.Diverged).To(Equal([]string{"commitment-research", "interest-reading", "interest-sketching", "outcome-ecosystem"}))
		Expect(again.Created).To(BeEmpty())
		Expect(lookup("commitment-research").GetCommitment().GetState()).To(Equal(horizonv1.CommitmentState_COMMITMENT_STATE_ACTIVE), "the change stays")
		Expect(lookup("interest-sketching").GetArchived()).To(BeTrue())
	})
})

var _ = Describe("Seeding an instance that holds real records", Label(testsupport.DBLabel), func() {
	It("changes none of them", func(ctx SpecContext) {
		f, err := fixtures.Demo()
		Expect(err).NotTo(HaveOccurred())
		svc := startHorizon(ctx)
		mine, err := svc.CreateRecord(ctx, &horizonv1.CreateRecordRequest{IdempotencyKey: "mine", Mutation: &horizonv1.CreateRecordMutation{Record: &horizonv1.Record{
			Title: "A real interest", Payload: &horizonv1.Record_Interest{Interest: &horizonv1.Interest{}}}}})
		Expect(err).NotTo(HaveOccurred())
		before := mine.GetResult().GetResources()[0].GetResource().GetRecord()
		real := func() int {
			n := 0
			for _, r := range listRecords(ctx, svc, &horizonv1.ListRecordsRequest{Archive: horizonv1.ArchiveFilter_ARCHIVE_FILTER_INCLUDE}) {
				if len(r.GetExternalKeys()) == 0 {
					n++
				}
			}
			return n
		}
		Expect(real()).To(Equal(1))

		_, err = fixtures.Seed(ctx, f, svc)
		Expect(err).NotTo(HaveOccurred())
		after := getRecord(ctx, svc, before.GetId())
		Expect(after.GetMeta().GetRevision()).To(Equal(before.GetMeta().GetRevision()))
		Expect(after.GetTitle()).To(Equal("A real interest"))
		Expect(after.GetExternalKeys()).To(BeEmpty())
		Expect(real()).To(Equal(1), "no other record lost its place as real")
	})
})

var _ = Describe("Resetting a demo database", Label(testsupport.DBLabel), func() {
	It("refuses a database whose name does not end in _demo, and recreates one that does", func(ctx SpecContext) {
		real := pg.DatabaseURL(ctx)
		_, err := admin.DemoReset(ctx, real)
		Expect(errors.Is(err, admin.ErrNotDemo)).To(BeTrue(), "%v", err)
		st, err := admin.Open(ctx, real)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(st.Close)
		Expect(st.Ping(ctx)).To(Succeed(), "the refused database is untouched")

		name := "spec_" + strconv.FormatInt(time.Now().UnixNano(), 36) + "_demo"
		demo, err := pg.CreateDatabase(ctx, name)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func(ctx context.Context) { _ = pg.DropDatabase(ctx, name) })
		report, err := admin.DemoReset(ctx, demo)
		Expect(err).NotTo(HaveOccurred())
		Expect(report.Version).To(BeNumerically(">", 0))

		By("a seeded demo database is emptied by the next reset")
		f, err := fixtures.Demo()
		Expect(err).NotTo(HaveOccurred())
		svc, stop := startHorizonOn(ctx, demo)
		_, err = fixtures.Seed(ctx, f, svc)
		Expect(err).NotTo(HaveOccurred())
		Expect(listRecords(ctx, svc, &horizonv1.ListRecordsRequest{})).NotTo(BeEmpty())
		stop()
		_, err = admin.DemoReset(ctx, demo)
		Expect(err).NotTo(HaveOccurred())
		svc, _ = startHorizonOn(ctx, demo)
		Expect(listRecords(ctx, svc, &horizonv1.ListRecordsRequest{})).To(BeEmpty())

		By("a connection string that leaves the database to a default is refused")
		_, err = admin.DemoReset(ctx, "host=127.0.0.1 user=nobody")
		Expect(errors.Is(err, admin.ErrNotDemo)).To(BeTrue(), "%v", err)
	})
})

func listRecords(ctx context.Context, svc horizonv1connect.HorizonServiceClient, req *horizonv1.ListRecordsRequest) []*horizonv1.Record {
	GinkgoHelper()
	var out []*horizonv1.Record
	req.PageSize = 200
	for {
		res, err := svc.ListRecords(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		out = append(out, res.GetRecords()...)
		if res.GetNextPageToken() == "" {
			return out
		}
		req.PageToken = res.GetNextPageToken()
	}
}

func getRecord(ctx context.Context, svc horizonv1connect.HorizonServiceClient, id string) *horizonv1.Record {
	GinkgoHelper()
	res, err := svc.GetResource(ctx, &horizonv1.GetResourceRequest{Selector: &horizonv1.GetResourceRequest_Ref{Ref: &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_RECORD, Id: id}}})
	Expect(err).NotTo(HaveOccurred())
	return res.GetResource().GetRecord()
}

// startHorizon runs a server over a fresh database, maps this process's
// uid to a principal, and returns a client of it that calls as the seed.
func startHorizon(ctx context.Context) horizonv1connect.HorizonServiceClient {
	GinkgoHelper()
	svc, _ := startHorizonOn(ctx, pg.DatabaseURL(ctx))
	return svc
}

// startHorizonOn runs a server over the database at url, and returns a
// client of it and what stops it.
func startHorizonOn(ctx context.Context, url string) (horizonv1connect.HorizonServiceClient, func()) {
	GinkgoHelper()
	_, err := admin.Bootstrap(ctx, url, admin.Mapping{Scheme: "unix", Value: strconv.Itoa(os.Getuid()), DisplayName: "Spec person"})
	Expect(err).NotTo(HaveOccurred())
	dir, err := os.MkdirTemp("", "hzf")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(os.RemoveAll, dir)
	st, err := admin.Open(ctx, url)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(st.Close)
	d := domain.New(st, "0.0.0-spec")
	socket := filepath.Join(dir, "h.sock")
	srv := server.New(server.Config{
		SocketPath: socket, ShutdownTimeout: 10 * time.Second, Logger: slog.New(slog.DiscardHandler),
		Interceptors: []connect.ServerInterceptor{interceptor.NewClient(), interceptor.NewPrincipal(server.NewIdentityLookup(d), interceptor.UnixResolver{})},
	}, server.NewService(d), d)
	Expect(srv.Listen()).To(Succeed())
	serveCtx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = srv.Serve(serveCtx)
	}()
	stop := func() {
		cancel()
		Eventually(stopped, "15s").Should(BeClosed())
		_ = st.Close
	}
	DeferCleanup(stop)
	cl, err := client.New(config.Settings{Socket: socket}, client.Identity{Kind: horizonv1.ClientKind_CLIENT_KIND_SEED, Label: "spec"})
	Expect(err).NotTo(HaveOccurred())
	return cl.Service, stop
}
