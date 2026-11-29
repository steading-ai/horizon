package surface_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/surface"
)

var _ = Describe("Setting a request from a command line", func() {
	It("sets nested scalars, enums by their short names, lists, and presence fields", func() {
		req := &horizonv1.ListRecordsRequest{}
		m := req.ProtoReflect()
		Expect(surface.Set(m, "scope.area.area_id", []string{"01JDW4Z9X8Y7W6V5T4S3R2Q1P0"})).To(Succeed())
		Expect(surface.Set(m, "kinds", []string{"inquiry", "outcome"})).To(Succeed())
		Expect(surface.Set(m, "page_size", []string{"5"})).To(Succeed())
		Expect(req.GetScope().GetArea().GetAreaId()).To(Equal("01JDW4Z9X8Y7W6V5T4S3R2Q1P0"))
		Expect(req.GetKinds()).To(Equal([]horizonv1.RecordKind{horizonv1.RecordKind_RECORD_KIND_INQUIRY, horizonv1.RecordKind_RECORD_KIND_OUTCOME}))
		Expect(req.GetPageSize()).To(BeEquivalentTo(5))

		other := &horizonv1.ListRecordsRequest{}
		Expect(surface.Set(other.ProtoReflect(), "scope.unassigned", []string{"false"})).To(Succeed())
		Expect(other.GetScope().GetUnassigned()).To(BeNil(), "a presence flag left false sets nothing")
		Expect(surface.Set(other.ProtoReflect(), "scope.unassigned", []string{"true"})).To(Succeed())
		Expect(other.GetScope().GetUnassigned()).NotTo(BeNil())
	})

	It("refuses what it cannot set, rather than panicking", func() {
		m := (&horizonv1.ListRecordsRequest{}).ProtoReflect()
		Expect(surface.Set(m, "kinds", []string{"nonsense"})).To(MatchError(ContainSubstring(`"nonsense" is not one of`)))
		Expect(surface.Set(m, "page_size", []string{"abc"})).To(HaveOccurred())
		Expect(surface.Set(m, "page_size", nil)).To(MatchError(ContainSubstring("needs a value")))
		Expect(surface.Set(m, "no_such_field", []string{"x"})).To(HaveOccurred())
		apply := (&horizonv1.ApplyChangeSetRequest{}).ProtoReflect()
		Expect(surface.Set(apply, "mutations.create_area.name", []string{"x"})).To(MatchError(ContainSubstring("not a path through single fields")))
	})

	It("adds a fixed value to a list once, keeping what is already there", func() {
		req := &horizonv1.ListRecordsRequest{Kinds: []horizonv1.RecordKind{horizonv1.RecordKind_RECORD_KIND_OUTCOME}}
		Expect(surface.SetFixed(req.ProtoReflect(), "kinds", "inquiry")).To(Succeed())
		Expect(surface.SetFixed(req.ProtoReflect(), "kinds", "inquiry")).To(Succeed())
		Expect(req.GetKinds()).To(Equal([]horizonv1.RecordKind{horizonv1.RecordKind_RECORD_KIND_OUTCOME, horizonv1.RecordKind_RECORD_KIND_INQUIRY}))
	})
})

var _ = Describe("A mutation's idempotency key", func() {
	p := surface.Procedure{KeyField: "idempotency_key"}

	It("is minted when the request carries none, and kept when it does", func() {
		req := &horizonv1.CreateAreaRequest{}
		key, minted := p.Key(req)
		Expect(minted).To(BeTrue())
		Expect(key).To(HaveLen(26))
		Expect(req.GetIdempotencyKey()).To(Equal(key))

		again, minted := p.Key(req)
		Expect(minted).To(BeFalse())
		Expect(again).To(Equal(key))
	})

	It("is nothing for a read", func() {
		key, minted := surface.Procedure{}.Key(proto.Clone(&horizonv1.ListAreasRequest{}))
		Expect(key).To(BeEmpty())
		Expect(minted).To(BeFalse())
	})
})
