package surface_test

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1surface"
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

var _ = Describe("Turning a tool's arguments into its request", func() {
	tool := func(name string) surface.Tool {
		for _, t := range horizonv1surface.HorizonServiceTools {
			if t.Name == name {
				return t
			}
		}
		Fail("no tool " + name)
		return surface.Tool{}
	}
	request := func(name, args string) map[string]any {
		GinkgoHelper()
		raw, err := tool(name).Arguments(json.RawMessage(args), horizonv1surface.HorizonServiceMasks)
		Expect(err).NotTo(HaveOccurred())
		var out map[string]any
		Expect(json.Unmarshal(raw, &out)).To(Succeed())
		return out
	}

	It("moves the mutation's fields under it, and derives the mask from the patch", func() {
		Expect(request("update_record", `{"idempotency_key":"k","rationale":"why","record_id":"r","expected_revision":3,
			"patch":{"title":"T","tags":[],"outcome":{"criteria":[],"target_date":"2027-01-01"}}}`)).To(Equal(map[string]any{
			"idempotency_key": "k", "rationale": "why",
			"mutation": map[string]any{"record_id": "r", "expected_revision": float64(3),
				"patch":       map[string]any{"title": "T", "tags": []any{}, "outcome": map[string]any{"criteria": []any{}, "target_date": "2027-01-01"}},
				"update_mask": []any{"outcome.criteria", "outcome.target_date", "tags", "title"}},
		}))
	})

	It("derives no path from a null, and no mask from a patch that gives nothing", func() {
		req := request("update_record", `{"record_id":"r","patch":{"title":"T","body":null,"outcome":{"scale":null}}}`)
		Expect(req["mutation"]).To(HaveKeyWithValue("update_mask", []any{"title"}))
		empty := request("update_record", `{"record_id":"r","patch":{"outcome":{}},"clear_mask":["body"]}`)
		Expect(empty["mutation"]).NotTo(HaveKey("update_mask"))
		Expect(empty["mutation"]).To(HaveKeyWithValue("clear_mask", []any{"body"}))
	})

	It("keeps a mask the call gives, in either spelling", func() {
		for _, key := range []string{"update_mask", "updateMask"} {
			req := request("update_area", `{"area_id":"a","patch":{"name":"N","description":"D"},"`+key+`":["name"]}`)
			Expect(req["mutation"]).To(HaveKeyWithValue(key, []any{"name"}))
			Expect(req["mutation"]).To(HaveLen(3))
		}
	})

	It("derives each update's mask inside a ChangeSet, whose mutations are not inlined", func() {
		req := request("apply_change_set", `{"mutations":[{"update_reference":{"reference_id":"x","patch":{"label":"L"}}},{"archive_record":{"record_id":"r"}}]}`)
		Expect(req["mutations"]).To(Equal([]any{
			map[string]any{"update_reference": map[string]any{"reference_id": "x", "patch": map[string]any{"label": "L"}, "update_mask": []any{"label"}}},
			map[string]any{"archive_record": map[string]any{"record_id": "r"}},
		}))
	})

	It("refuses a nested mutation and an unknown argument, naming the tool's arguments", func() {
		_, err := tool("create_area").Arguments(json.RawMessage(`{"mutation":{"name":"x"}}`), nil)
		Expect(err).To(MatchError(ContainSubstring("beside the others")))
		_, err = tool("create_area").Arguments(json.RawMessage(`{"label":"x"}`), nil)
		Expect(err).To(MatchError(SatisfyAll(ContainSubstring(`"label"`), ContainSubstring("idempotency_key, name, parent_id"))))
		_, err = tool("create_area").Arguments(json.RawMessage(`[1]`), nil)
		Expect(err).To(MatchError(ContainSubstring("not a JSON object")))
	})

	It("takes no arguments at all as an empty request", func() {
		Expect(request("get_change_head", ``)).To(BeEmpty())
		Expect(request("get_change_head", `null`)).To(BeEmpty())
	})
})
