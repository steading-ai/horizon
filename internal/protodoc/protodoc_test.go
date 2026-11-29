package protodoc_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/reflect/protoreflect"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/protodoc"
)

var _ = Describe("The contract's documentation", func() {
	service := horizonv1.File_horizon_v1_service_proto.Services().ByName("HorizonService")

	It("carries the comment above a procedure", func() {
		Expect(protodoc.Comment(service.Methods().ByName("ArchiveRecord").FullName())).
			To(Equal("ArchiveRecord hides a record from default navigation without changing its\nstate."))
	})

	It("carries the comment above a field, joined across lines without their leading spaces", func() {
		comment := protodoc.Comment("horizon.v1.Allocation.amount")
		Expect(comment).To(HavePrefix("amount is a finite, nonnegative decimal string."))
		Expect(comment).To(ContainSubstring("\n"))
		Expect(comment).NotTo(ContainSubstring("\n "))
	})

	It("carries the comment above an enum value, which proto scopes to the package", func() {
		Expect(protodoc.Comment("horizon.v1.OUTCOME_MODE_MAINTAIN")).To(HavePrefix("OUTCOME_MODE_MAINTAIN is a standing condition"))
	})

	It("is empty for a name that declares nothing", func() {
		Expect(protodoc.Comment("horizon.v1.NoSuchMessage")).To(BeEmpty())
	})

	It("documents every procedure, message, field, enum, and value the generated code declares", func() {
		var undocumented []protoreflect.FullName
		check := func(d protoreflect.Descriptor) {
			if protodoc.Comment(d.FullName()) == "" {
				undocumented = append(undocumented, d.FullName())
			}
		}
		var walkMessage func(protoreflect.MessageDescriptor)
		walkMessage = func(m protoreflect.MessageDescriptor) {
			if m.IsMapEntry() {
				return
			}
			check(m)
			for i := range m.Fields().Len() {
				check(m.Fields().Get(i))
			}
			for i := range m.Messages().Len() {
				walkMessage(m.Messages().Get(i))
			}
		}
		for _, file := range []protoreflect.FileDescriptor{
			horizonv1.File_horizon_v1_resources_proto,
			horizonv1.File_horizon_v1_errors_proto,
			horizonv1.File_horizon_v1_mutations_proto,
			horizonv1.File_horizon_v1_options_proto,
			horizonv1.File_horizon_v1_service_proto,
		} {
			for i := range file.Messages().Len() {
				walkMessage(file.Messages().Get(i))
			}
			for i := range file.Enums().Len() {
				enum := file.Enums().Get(i)
				check(enum)
				for j := range enum.Values().Len() {
					check(enum.Values().Get(j))
				}
			}
			for i := range file.Services().Len() {
				svc := file.Services().Get(i)
				check(svc)
				for j := range svc.Methods().Len() {
					check(svc.Methods().Get(j))
				}
			}
		}
		Expect(undocumented).To(BeEmpty(), "the embedded descriptor set lags proto/; run make generate")
	})
})
