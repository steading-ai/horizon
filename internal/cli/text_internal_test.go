package cli

import (
	"bytes"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/timestamppb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1surface"
)

func rendered(msg proto.Message) string {
	GinkgoHelper()
	var b bytes.Buffer
	Expect(writeText(&b, msg)).To(Succeed())
	return b.String()
}

var _ = Describe("Text output", func() {
	at := timestamppb.New(time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC))
	BeforeEach(func() {
		was := time.Local
		time.Local = time.UTC
		DeferCleanup(func() { time.Local = was })
	})
	meta := &horizonv1.ResourceMeta{Revision: 3, UpdatedAt: at}

	It("reads a resource as its kind, title, ID, state, revision, and time with its zone", func() {
		out := rendered(&horizonv1.ListRecordsResponse{Records: []*horizonv1.Record{{
			Id: "01JDW4Z9X8Y7W6V5T4S3R2Q1P0", Kind: horizonv1.RecordKind_RECORD_KIND_OUTCOME, Title: "Keep the archive recoverable", Meta: meta,
			Payload: &horizonv1.Record_Outcome{Outcome: &horizonv1.Outcome{State: horizonv1.OutcomeState_OUTCOME_STATE_PURSUING}},
		}}})
		Expect(out).To(Equal("records:\n  outcome  Keep the archive recoverable  01JDW4Z9X8Y7W6V5T4S3R2Q1P0  pursuing  rev 3  2026-11-26 08:00:00 UTC\n"))
	})

	It("says none for an empty list, rather than printing nothing", func() {
		Expect(rendered(&horizonv1.ListRecordsResponse{})).To(Equal("records: none\n"))
	})

	It("dates an assessment by when it judges", func() {
		out := rendered(&horizonv1.ListAssessmentsResponse{Assessments: []*horizonv1.Assessment{{
			Id: "01JDW4Z9X8Y7W6V5T4S3R2Q1P1", OutcomeId: "01JDW4Z9X8Y7W6V5T4S3R2Q1P0", AsOf: at, Meta: meta,
			Judgment: horizonv1.AssessmentJudgment_ASSESSMENT_JUDGMENT_PARTLY_MET,
		}}})
		Expect(out).To(ContainSubstring("assessment  of 01JDW4Z9X8Y7W6V5T4S3R2Q1P0 as of 2026-11-26 08:00:00 UTC  01JDW4Z9X8Y7W6V5T4S3R2Q1P1  partly_met"))
	})

	It("shows a search hit's excerpts beneath it", func() {
		out := rendered(&horizonv1.SearchResponse{Hits: []*horizonv1.SearchHit{{
			Resource: &horizonv1.ResourceRef{Type: horizonv1.ResourceType_RESOURCE_TYPE_DECISION, Id: "01JDW4Z9X8Y7W6V5T4S3R2Q1P2"},
			Title:    "Choose the hosted path",
			Matches:  []*horizonv1.SearchMatch{{Field: "rationale", Excerpt: "the <b>restore</b>\nrehearsal"}},
		}}})
		Expect(out).To(Equal("hits:\n  decision  Choose the hosted path  01JDW4Z9X8Y7W6V5T4S3R2Q1P2\n      rationale: the <b>restore</b> rehearsal\n"))
	})

	It("writes a list of blocks YAML's way, each beginning on its bullet's line", func() {
		out := rendered(&horizonv1.GetContextResponse{Sections: []*horizonv1.ContextSectionResult{{
			Section: horizonv1.ContextSection_CONTEXT_SECTION_OUTCOMES,
			Items: []*horizonv1.ContextItem{{Resource: &horizonv1.Resource{Resource: &horizonv1.Resource_Record{Record: &horizonv1.Record{
				Id: "01JDW4Z9X8Y7W6V5T4S3R2Q1P0", Kind: horizonv1.RecordKind_RECORD_KIND_OUTCOME, Title: "Keep", Meta: meta,
			}}}}},
		}}})
		Expect(out).To(ContainSubstring("sections:\n  - section: outcomes\n    items:\n      - resource: outcome  Keep  01JDW4Z9X8Y7W6V5T4S3R2Q1P0"))
	})

	It("lays out every response message, however little of it is set, without failing", func() {
		for _, c := range horizonv1surface.HorizonServiceCommands {
			res := c.NewResponse()
			Expect(func() { rendered(res) }).NotTo(Panic(), c.Path)
			fill(res.ProtoReflect(), 4)
			Expect(func() { rendered(res) }).NotTo(Panic(), c.Path)
		}
		Expect(func() { rendered(&horizonv1.MutationResult{Resources: []*horizonv1.MutatedResource{{}}}) }).NotTo(Panic())
		Expect(func() { rendered(&horizonv1.ListAreasResponse{Areas: []*horizonv1.AreaEntry{{Depth: 1}}}) }).NotTo(Panic())
	})
})

// fill sets one member of every message field, and of every oneof, to a
// depth, leaving the messages beneath empty: the half-built shapes a printer
// must still survive.
func fill(m protoreflect.Message, depth int) {
	if depth == 0 {
		return
	}
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if o := f.ContainingOneof(); o != nil && !o.IsSynthetic() && m.WhichOneof(o) != nil {
			continue
		}
		switch {
		case f.IsMap():
		case f.IsList() && f.Message() != nil:
			fill(m.Mutable(f).List().AppendMutable().Message(), depth-1)
		case f.IsList():
		case f.Message() != nil:
			fill(m.Mutable(f).Message(), depth-1)
		case f.Kind() == protoreflect.StringKind:
			m.Set(f, protoreflect.ValueOfString(strings.Repeat("x", depth)))
		}
	}
}
