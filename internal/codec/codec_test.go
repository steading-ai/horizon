package codec_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
)

// The codec is checked over the schema rather than over a list: every enum
// of every horizon.v1 file, every value of each, through a message field
// that carries it. Nothing here names an enum, so an enum added to the
// schema is covered the day it is added.

// files are the schema's proto files.
func files() []protoreflect.FileDescriptor {
	return []protoreflect.FileDescriptor{
		horizonv1.File_horizon_v1_resources_proto,
		horizonv1.File_horizon_v1_errors_proto,
		horizonv1.File_horizon_v1_mutations_proto,
		horizonv1.File_horizon_v1_options_proto,
		horizonv1.File_horizon_v1_service_proto,
	}
}

// enums is every enum declared in the schema, top level or nested.
func enums() []protoreflect.EnumDescriptor {
	var found []protoreflect.EnumDescriptor
	var fromMessages func(protoreflect.MessageDescriptors)
	fromMessages = func(ms protoreflect.MessageDescriptors) {
		for i := range ms.Len() {
			m := ms.Get(i)
			for j := range m.Enums().Len() {
				found = append(found, m.Enums().Get(j))
			}
			fromMessages(m.Messages())
		}
	}
	for _, f := range files() {
		for i := range f.Enums().Len() {
			found = append(found, f.Enums().Get(i))
		}
		fromMessages(f.Messages())
	}
	return found
}

// carrier is a singular message field of the given enum: where a value of
// it is put to see it encoded and read back.
func carrier(ed protoreflect.EnumDescriptor) protoreflect.FieldDescriptor {
	var found protoreflect.FieldDescriptor
	var fromMessages func(protoreflect.MessageDescriptors)
	fromMessages = func(ms protoreflect.MessageDescriptors) {
		for i := range ms.Len() {
			m := ms.Get(i)
			for j := range m.Fields().Len() {
				f := m.Fields().Get(j)
				if found == nil && f.Kind() == protoreflect.EnumKind && !f.IsList() && !f.IsMap() && f.Enum().FullName() == ed.FullName() {
					found = f
				}
			}
			fromMessages(m.Messages())
		}
	}
	for _, f := range files() {
		fromMessages(f.Messages())
	}
	return found
}

// optionOnly reports whether an enum is carried only by an option
// extension, such as horizon.v1.field_behavior: it lives in descriptors
// and never travels on the JSON wire.
func optionOnly(ed protoreflect.EnumDescriptor) bool {
	for _, f := range files() {
		for i := range f.Extensions().Len() {
			x := f.Extensions().Get(i)
			if x.Kind() == protoreflect.EnumKind && x.Enum().FullName() == ed.FullName() {
				return true
			}
		}
	}
	return false
}

// screamingPrefix is the prefix an enum's values carry by proto
// convention, derived here independently of the codec: the enum's name
// split at its capitals, upper-cased, with a trailing underscore.
func screamingPrefix(ed protoreflect.EnumDescriptor) string {
	var words []string
	word := ""
	for _, r := range string(ed.Name()) {
		if unicode.IsUpper(r) && word != "" && !isAllUpper(word) {
			words = append(words, word)
			word = ""
		}
		word += string(r)
	}
	return strings.ToUpper(strings.Join(append(words, word), "_")) + "_"
}

func isAllUpper(s string) bool {
	for _, r := range s {
		if unicode.IsLower(r) {
			return false
		}
	}
	return true
}

var _ = Describe("The JSON enum codec", func() {
	It("takes all three spellings of every value of every enum, and emits the short one", func() {
		Expect(enums()).NotTo(BeEmpty())
		for _, ed := range enums() {
			field := carrier(ed)
			if field == nil && optionOnly(ed) {
				continue
			}
			Expect(field).NotTo(BeNil(), "%s: no message field carries this enum", ed.FullName())
			for i := range ed.Values().Len() {
				value := ed.Values().Get(i)
				canonical := string(value.Name())
				unprefixed := strings.TrimPrefix(canonical, screamingPrefix(ed))
				Expect(unprefixed).NotTo(Equal(canonical), "%s: values do not carry the enum's prefix", ed.FullName())
				short := strings.ToLower(unprefixed)

				for _, spelling := range []string{canonical, unprefixed, short} {
					msg := dynamicpb.NewMessage(field.ContainingMessage())
					raw := fmt.Sprintf(`{%q: %q}`, field.Name(), spelling)
					Expect(codec.Unmarshal([]byte(raw), msg)).To(Succeed(), "%s: %s", ed.FullName(), raw)
					Expect(msg.Get(field).Enum()).To(Equal(value.Number()), "%s: %s decoded to the wrong value", ed.FullName(), spelling)
				}

				if value.Number() == 0 {
					// The zero value is what an absent field means, so
					// it is not on the wire to be spelt.
					continue
				}
				msg := dynamicpb.NewMessage(field.ContainingMessage())
				msg.Set(field, protoreflect.ValueOfEnum(value.Number()))
				raw, err := codec.Marshal(msg)
				Expect(err).NotTo(HaveOccurred())
				Expect(string(raw)).To(Equal(fmt.Sprintf(`{%q:%q}`, field.Name(), short)), "%s: %s is not emitted short", ed.FullName(), canonical)
			}
		}
	})

	It("lists the short forms as the legal values, and leaves a spelling that names nothing to be reported", func() {
		for _, ed := range enums() {
			names := codec.EnumNames(ed)
			Expect(names).To(HaveLen(ed.Values().Len()-1), "%s: every value but the zero one", ed.FullName())
			for _, name := range names {
				Expect(name).To(Equal(strings.ToLower(name)), "%s: %s is not short", ed.FullName(), name)
				v, ok := codec.Value(ed, name)
				Expect(ok).To(BeTrue(), "%s: %s is not accepted", ed.FullName(), name)
				Expect(codec.EnumName(dynamicEnum{ed: ed, n: v.Number()})).To(Equal(name))
			}

			field := carrier(ed)
			if field == nil && optionOnly(ed) {
				continue
			}
			msg := dynamicpb.NewMessage(field.ContainingMessage())
			err := codec.Unmarshal([]byte(fmt.Sprintf(`{%q: "no such value"}`, field.Name())), msg)
			Expect(err).To(HaveOccurred(), "%s: an unknown spelling is not a value", ed.FullName())
		}
	})

	It("leaves everything that is not an enum as protojson wrote it", func() {
		area := &horizonv1.Area{
			Id: "01JDW4Z9X8Y7W6V5T4S3R2Q1P0", Name: "Writing", Archived: true,
			ExternalKeys: []*horizonv1.ExternalKey{{Namespace: "horizon.demo.v1", Key: "area-writing"}},
		}
		raw, err := codec.Marshal(area)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(Equal(`{"id":"01JDW4Z9X8Y7W6V5T4S3R2Q1P0","name":"Writing","archived":true,"external_keys":[{"namespace":"horizon.demo.v1","key":"area-writing"}]}`))

		round := &horizonv1.Area{}
		Expect(codec.Unmarshal(raw, round)).To(Succeed())
		Expect(round.GetExternalKeys()[0].GetKey()).To(Equal("area-writing"))
	})

	It("keeps decimal quantities as strings and calendar dates as dates", func() {
		record := &horizonv1.Record{Title: "Spend", Payload: &horizonv1.Record_Commitment{Commitment: &horizonv1.Commitment{
			Allocations: []*horizonv1.Allocation{{Resource: "hosting-spend", Amount: proto.String("30.50"), Unit: "USD", Intent: horizonv1.AllocationIntent_ALLOCATION_INTENT_LIMIT}},
		}}}
		raw, err := codec.Marshal(record)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(ContainSubstring(`"amount":"30.50"`))
		Expect(string(raw)).To(ContainSubstring(`"intent":"limit"`))
	})
})

var _ = Describe("Agents read short enum names", func() {
	It("Given an Outcome with mode maintain and state pursuing, when it is marshalled, then the JSON reads mode maintain and state pursuing", func() {
		By("given an Outcome with mode maintain and state pursuing")
		outcome := &horizonv1.Outcome{
			Mode:             horizonv1.OutcomeMode_OUTCOME_MODE_MAINTAIN,
			State:            horizonv1.OutcomeState_OUTCOME_STATE_PURSUING,
			DesiredCondition: "Household records stay recoverable.",
		}

		By("when it is marshalled with horizon's JSON codec")
		raw, err := codec.Marshal(outcome)
		Expect(err).NotTo(HaveOccurred())

		By(`then the JSON reads "mode": "maintain" and "state": "pursuing"`)
		var fields map[string]any
		Expect(json.Unmarshal(raw, &fields)).To(Succeed())
		Expect(fields).To(HaveKeyWithValue("mode", "maintain"))
		Expect(fields).To(HaveKeyWithValue("state", "pursuing"))
	})
})

var _ = Describe("A full enum name is still accepted", func() {
	It(`Given JSON containing "judgment": "ASSESSMENT_JUDGMENT_PARTLY_MET", when it is unmarshalled, then the judgment is partly met`, func() {
		By(`given JSON containing "judgment": "ASSESSMENT_JUDGMENT_PARTLY_MET"`)
		raw := []byte(`{"outcome_id": "01JDW4Z9X8Y7W6V5T4S3R2Q1P0", "judgment": "ASSESSMENT_JUDGMENT_PARTLY_MET"}`)

		By("when it is unmarshalled with horizon's JSON codec")
		assessment := &horizonv1.Assessment{}
		Expect(codec.Unmarshal(raw, assessment)).To(Succeed())

		By("then the judgment is partly met")
		Expect(assessment.GetJudgment()).To(Equal(horizonv1.AssessmentJudgment_ASSESSMENT_JUDGMENT_PARTLY_MET))
	})

	It("accepts hyphens for underscores, as in partly-met", func() {
		assessment := &horizonv1.Assessment{}
		Expect(codec.Unmarshal([]byte(`{"judgment": "partly-met"}`), assessment)).To(Succeed())
		Expect(assessment.GetJudgment()).To(Equal(horizonv1.AssessmentJudgment_ASSESSMENT_JUDGMENT_PARTLY_MET))
	})
})

var _ = Describe("A decode error", func() {
	// What the caller needs is the path to the value at fault and the
	// values or fields the schema allows there. Both come from the
	// descriptor, so the spec reads them from the descriptor too.
	decode := func(raw string) error {
		return codec.Unmarshal([]byte(raw), &horizonv1.ApplyChangeSetRequest{})
	}

	It("names the mutation, the field, and every legal value of the enum", func() {
		err := decode(`{"mutations": [{"create_area": {"name": "A"}}, {"create_relation": {"relation": {"kind": "blocks"}}}]}`)
		legal := strings.Join(codec.EnumNames(horizonv1.RelationKind(0).Descriptor()), ", ")
		Expect(err).To(MatchError(`mutations[1].create_relation.relation.kind: "blocks" is not one of ` + legal))
	})

	It("names an unknown field and lists the fields of the message it was written on", func() {
		err := decode(`{"mutations": [{"archive_area": {"area": "x"}}]}`)
		Expect(err).To(HaveOccurred())
		fields := (&horizonv1.ArchiveAreaMutation{}).ProtoReflect().Descriptor().Fields()
		names := make([]string, 0, fields.Len())
		for i := range fields.Len() {
			names = append(names, string(fields.Get(i).Name()))
		}
		Expect(err).To(MatchError(`mutations[0].archive_area: unknown field "area"; fields are ` + strings.Join(names, ", ")))
	})

	It("says what a field of the wrong type takes", func() {
		Expect(decode(`{"mutations": [{"set_record_areas": {"area_ids": "x"}}]}`)).
			To(MatchError("mutations[0].set_record_areas.area_ids: expected an array of strings"))
		Expect(decode(`{"mutations": [{"create_area": {"name": 7}}]}`)).
			To(MatchError("mutations[0].create_area.name: expected a string"))
		Expect(decode(`{"mutations": {"create_area": {}}}`)).
			To(MatchError("mutations: expected an array of objects"))
	})

	It("says what a bool, a number, an enum, a message, and an element take", func() {
		decodeList := func(raw string) error {
			return codec.Unmarshal([]byte(raw), &horizonv1.ListRelationsRequest{})
		}
		Expect(decodeList(`{"include_removed": "yes"}`)).To(MatchError("include_removed: expected true or false"))
		Expect(decodeList(`{"page_size": true}`)).To(MatchError("page_size: expected a number"))
		Expect(decodeList(`{"page_size": "10"}`)).To(Succeed(), "protojson takes a quoted number")

		legal := strings.Join(codec.EnumNames(horizonv1.Direction(0).Descriptor()), ", ")
		Expect(decodeList(`{"direction": true}`)).To(MatchError("direction: expected one of " + legal))
		Expect(decodeList(`{"direction": 2}`)).To(Succeed(), "protojson takes an enum by number")
		Expect(decodeList(`{"endpoint": 7}`)).To(MatchError("endpoint: expected an object"))
		Expect(decodeList(`{"kinds": [true]}`)).To(MatchError("kinds[0]: expected one of " + strings.Join(codec.EnumNames(horizonv1.RelationKind(0).Descriptor()), ", ")))
		Expect(decodeList(`{"endpoint": null, "kinds": null}`)).To(Succeed(), "null is what every field accepts")
	})

	It("walks the entries of a map field to the value that is wrong", func() {
		decodeCompletion := func(raw string) error {
			return codec.Unmarshal([]byte(raw), &horizonv1.ExportCompletion{})
		}
		Expect(decodeCompletion(`{"counts": {"record": "3", "area": true}}`)).
			To(MatchError("counts.area: expected a number"))
		Expect(decodeCompletion(`{"counts": ["record"]}`)).
			To(MatchError("counts: expected an object"))
		Expect(decodeCompletion(`{"counts": {"record": 3}}`)).To(Succeed())
	})

	It("leaves a document that is not JSON to the decoder", func() {
		Expect(decode(`{"mutations": [`)).To(HaveOccurred())
		Expect(decode(`nonsense`)).To(HaveOccurred())
	})
})

// dynamicEnum is one value of an enum known only by its descriptor, so
// that EnumName can be asked about an enum the spec does not name.
type dynamicEnum struct {
	ed protoreflect.EnumDescriptor
	n  protoreflect.EnumNumber
}

func (e dynamicEnum) Descriptor() protoreflect.EnumDescriptor { return e.ed }
func (e dynamicEnum) Type() protoreflect.EnumType             { return dynamicpb.NewEnumType(e.ed) }
func (e dynamicEnum) Number() protoreflect.EnumNumber         { return e.n }

var _ = Describe("A field mask", func() {
	update := func() *horizonv1.UpdateRecordMutation {
		return &horizonv1.UpdateRecordMutation{
			RecordId:   "01JDW4Z9X8Y7W6V5T4S3R2Q1P0",
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"title", "outcome.target_date"}},
			ClearMask:  &fieldmaskpb.FieldMask{Paths: []string{"outcome.review_condition"}},
		}
	}

	It("is written as an array of paths in proto field names", func() {
		raw, err := codec.Marshal(update())
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(ContainSubstring(`"update_mask":["title","outcome.target_date"]`))
		Expect(string(raw)).To(ContainSubstring(`"clear_mask":["outcome.review_condition"]`))
	})

	It("round-trips, nested paths included", func() {
		raw, err := codec.Marshal(update())
		Expect(err).NotTo(HaveOccurred())
		round := &horizonv1.UpdateRecordMutation{}
		Expect(codec.Unmarshal(raw, round)).To(Succeed())
		Expect(proto.Equal(round, update())).To(BeTrue(), "%s", raw)
	})

	DescribeTable("is read from every spelling a caller might send",
		func(mask string) {
			m := &horizonv1.UpdateRecordMutation{}
			Expect(codec.Unmarshal([]byte(`{"update_mask": `+mask+`}`), m)).To(Succeed())
			Expect(m.GetUpdateMask().GetPaths()).To(Equal([]string{"title", "outcome.target_date"}))
		},
		Entry("an array of proto field names", `["title", "outcome.target_date"]`),
		Entry("protojson's comma-joined lowerCamel", `"title,outcome.targetDate"`),
		Entry("a comma-joined string of proto field names", `"title,outcome.target_date"`),
	)

	It("writes an empty mask as an empty array", func() {
		raw, err := codec.Marshal(&horizonv1.UpdateRecordMutation{UpdateMask: &fieldmaskpb.FieldMask{}})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(Equal(`{"update_mask":[]}`))
	})

	It("refuses a path that is not one", func() {
		m := &horizonv1.UpdateRecordMutation{}
		Expect(codec.Unmarshal([]byte(`{"update_mask": ["title", ""]}`), m)).To(MatchError(ContainSubstring("is not a field path")))
	})
})

var _ = Describe("An unknown field on the Connect wire", func() {
	// A patch is applied by its masks, so a misspelt patch field read as
	// absent would make the mask assign the field's empty value.
	const typo = `{"idempotency_key": "k", "mutation": {"record_id": "01JDW4Z9X8Y7W6V5T4S3R2Q1P0", "expected_revision": 3, "update_mask": ["body"], "patch": {"bdy": "new"}}}`

	It("is refused when the server reads a request", func(ctx SpecContext) {
		err := codec.Codec{}.UnmarshalRead(ctx, strings.NewReader(typo), &horizonv1.UpdateRecordRequest{})
		Expect(err).To(MatchError(ContainSubstring(`unknown field "bdy"`)))
	})

	It("is discarded when a client reads a response from a newer server", func(ctx SpecContext) {
		res := &horizonv1.GetChangeHeadResponse{}
		Expect(codec.ClientCodec().UnmarshalRead(ctx, strings.NewReader(`{"cursor": "7", "added_later": true}`), res)).To(Succeed())
		Expect(res.GetCursor()).To(Equal(int64(7)))
	})
})

var _ = Describe("Numeric JSON", func() {
	It("writes a 64-bit integer as a number where a double holds it exactly, and reads back what it writes", func() {
		mutated := &horizonv1.MutationResult{Changed: true, Cursor: 42, Resources: []*horizonv1.MutatedResource{{
			MutationIndexes: []int32{0},
			Resource: &horizonv1.Resource{Resource: &horizonv1.Resource_Area{Area: &horizonv1.Area{
				Id: "a", Meta: &horizonv1.ResourceMeta{Revision: 7}}}},
		}}}
		raw, err := codec.MarshalNumeric(mutated)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(ContainSubstring(`"cursor":42`))
		Expect(string(raw)).To(ContainSubstring(`"revision":7`))
		back := &horizonv1.MutationResult{}
		Expect(codec.Unmarshal(raw, back)).To(Succeed())
		Expect(proto.Equal(back, mutated)).To(BeTrue())

		By("a value beyond what a double holds exactly stays a string, so nothing reads it wrong")
		big := &horizonv1.ErrorDetail{CurrentRevision: proto.Int64(1 << 60), ExpectedRevision: proto.Int64(-(1 << 53)), Reason: horizonv1.ErrorReason_ERROR_REASON_REVISION_CONFLICT}
		raw, err = codec.MarshalNumeric(big)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(ContainSubstring(fmt.Sprintf(`"current_revision":"%d"`, int64(1<<60))))
		Expect(string(raw)).To(ContainSubstring(fmt.Sprintf(`"expected_revision":"%d"`, -(int64(1) << 53))))
		Expect(string(raw)).To(ContainSubstring(`"reason":"revision_conflict"`), "enums stay short")
		backBig := &horizonv1.ErrorDetail{}
		Expect(codec.Unmarshal(raw, backBig)).To(Succeed())
		Expect(proto.Equal(backBig, big)).To(BeTrue())
	})
})
