package horizonv1_test

import (
	"os"
	"regexp"
	"strconv"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/protodoc"
)

// files are the contract's proto files, as compiled into gen/.
var files = []protoreflect.FileDescriptor{
	horizonv1.File_horizon_v1_resources_proto,
	horizonv1.File_horizon_v1_errors_proto,
	horizonv1.File_horizon_v1_mutations_proto,
	horizonv1.File_horizon_v1_options_proto,
	horizonv1.File_horizon_v1_service_proto,
}

var service = horizonv1.File_horizon_v1_service_proto.Services().ByName("HorizonService")

// methods is every procedure of the service, in declaration order.
func methods() []protoreflect.MethodDescriptor {
	var out []protoreflect.MethodDescriptor
	for i := range service.Methods().Len() {
		out = append(out, service.Methods().Get(i))
	}
	return out
}

// eachMessage calls visit for every message the contract declares, nested
// ones included.
func eachMessage(visit func(protoreflect.MessageDescriptor)) {
	var walk func(protoreflect.MessageDescriptors)
	walk = func(ms protoreflect.MessageDescriptors) {
		for i := range ms.Len() {
			visit(ms.Get(i))
			walk(ms.Get(i).Messages())
		}
	}
	for _, f := range files {
		walk(f.Messages())
	}
}

// eachEnum calls visit for every enum the contract declares.
func eachEnum(visit func(protoreflect.EnumDescriptor)) {
	for _, f := range files {
		for i := range f.Enums().Len() {
			visit(f.Enums().Get(i))
		}
	}
	eachMessage(func(m protoreflect.MessageDescriptor) {
		for i := range m.Enums().Len() {
			visit(m.Enums().Get(i))
		}
	})
}

// surface is a procedure's horizon.v1.surface option.
func surface(m protoreflect.MethodDescriptor) *horizonv1.MethodSurface {
	s, _ := proto.GetExtension(m.Options(), horizonv1.E_Surface).(*horizonv1.MethodSurface)
	return s
}

// readOnly reports whether a procedure is marked as having no side effects.
func readOnly(m protoreflect.MethodDescriptor) bool {
	opts, _ := m.Options().(*descriptorpb.MethodOptions)
	return opts.GetIdempotencyLevel() == descriptorpb.MethodOptions_NO_SIDE_EFFECTS
}

// fieldAt resolves a dotted field path, such as scope.area.area_id,
// against a message, through nested messages and oneof members.
func fieldAt(m protoreflect.MessageDescriptor, path string) protoreflect.FieldDescriptor {
	var f protoreflect.FieldDescriptor
	for _, name := range strings.Split(path, ".") {
		if m == nil {
			return nil
		}
		f = m.Fields().ByName(protoreflect.Name(name))
		if f == nil {
			return nil
		}
		m = f.Message()
	}
	return f
}

// docSection is the text of a Markdown file from one heading to the next
// heading of the same or a higher level.
func docSection(file, heading string) string {
	GinkgoHelper()
	raw, err := os.ReadFile("../../../" + file)
	Expect(err).NotTo(HaveOccurred())
	text := string(raw)
	start := strings.Index(text, "\n"+heading+"\n")
	Expect(start).To(BeNumerically(">=", 0), "%s has no heading %q", file, heading)
	level := strings.Index(heading, " ")
	rest := text[start+len(heading)+2:]
	next := regexp.MustCompile(`(?m)^#{1,` + strconv.Itoa(level) + `} `).FindStringIndex(rest)
	if next != nil {
		rest = rest[:next[0]]
	}
	return rest
}

var _ = Describe("The horizon.v1 contract", func() {
	It("gives every enum an unspecified zero value", func() {
		eachEnum(func(e protoreflect.EnumDescriptor) {
			zero := e.Values().ByNumber(0)
			Expect(zero).NotTo(BeNil(), "%s has no zero value", e.FullName())
			Expect(string(zero.Name())).To(HaveSuffix("_UNSPECIFIED"), "%s", e.FullName())
			Expect(codec.Short(e, string(zero.Name()))).To(Equal("unspecified"), "%s: the zero value carries the enum's prefix", e.FullName())
		})
	})

	It("declares every procedure docs/api.md §2 names", func() {
		inventory := docSection("docs/api.md", "## 2. Procedure inventory")
		named := regexp.MustCompile("`([A-Z][A-Za-z]+)`").FindAllStringSubmatch(inventory, -1)
		Expect(named).NotTo(BeEmpty())
		for _, n := range named {
			Expect(service.Methods().ByName(protoreflect.Name(n[1]))).NotTo(BeNil(), "docs/api.md §2 names %s", n[1])
		}
	})

	// Each section of the domain model that names fields is checked
	// against the messages it describes, so a field one message drops is
	// not excused because another message has a field of that name.
	DescribeTable("declares every field and value a section of docs/domain-model.md names, on the messages it describes",
		func(heading string, messages ...string) {
			text := docSection("docs/domain-model.md", heading)
			known := map[string]bool{}
			for _, name := range messages {
				d, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName("horizon.v1." + name))
				Expect(err).NotTo(HaveOccurred(), name)
				m := d.(protoreflect.MessageDescriptor)
				for i := range m.Fields().Len() {
					f := m.Fields().Get(i)
					known[string(f.Name())] = true
					if f.Kind() == protoreflect.EnumKind {
						for j := range f.Enum().Values().Len() {
							known[codec.Short(f.Enum(), string(f.Enum().Values().Get(j).Name()))] = true
						}
					}
				}
			}
			// The domain model calls these "explicit transition intents":
			// each is a TransitionRecord back to an earlier state, not a
			// field.
			intents := map[string]bool{"reopen": true, "reconsider": true}
			names := regexp.MustCompile("`([a-z][a-z0-9_]*(?:\\.[a-z_]+)?)`").FindAllStringSubmatch(text, -1)
			Expect(names).NotTo(BeEmpty(), "%s names no fields", heading)
			for _, n := range names {
				if intents[n[1]] {
					continue
				}
				last := n[1][strings.LastIndex(n[1], ".")+1:]
				Expect(known).To(HaveKey(last), "docs/domain-model.md %q names %s, which %v do not declare", heading, n[1], messages)
			}
		},
		Entry(nil, "## 3. Areas and the common record envelope", "Area", "Record", "Provenance", "ResourceMeta", "ExternalKey"),
		Entry(nil, "### Interest", "Interest"),
		Entry(nil, "### Inquiry", "Inquiry", "OpenQuestion"),
		Entry(nil, "### Possibility", "Possibility"),
		Entry(nil, "### Outcome", "Outcome", "Criterion", "NumericTarget"),
		Entry(nil, "### Strategy", "Strategy", "Assumption", "Relation"),
		Entry(nil, "### Commitment", "Commitment", "AuthorityBasis", "Allocation"),
		Entry(nil, "## 5. Lifecycle rules", "RecordState", "Interest", "Inquiry", "Possibility", "Outcome", "Strategy", "Commitment"),
		Entry(nil, "## 6. Allocations and assessments", "Allocation", "Assessment", "Observation", "Period"),
		Entry(nil, "## 7. Supporting reasoning and source records", "Reference", "Contribution", "Decision", "SourceAssociation"),
		Entry(nil, "## 8. Semantic relations", "Relation", "Contribution", "Decision", "Assessment"),
		Entry(nil, "## 9. Roadmaps as editable projections", "PlanningPlacement", "PlacementScope"),
	)

	It("annotates exactly the fields its comments call required or output only", func() {
		eachMessage(func(m protoreflect.MessageDescriptor) {
			for i := range m.Fields().Len() {
				f := m.Fields().Get(i)
				comment := protodoc.Comment(f.FullName())
				behavior := proto.GetExtension(f.Options(), horizonv1.E_FieldBehavior).(horizonv1.FieldBehavior)
				Expect(behavior == horizonv1.FieldBehavior_FIELD_BEHAVIOR_OUTPUT_ONLY).
					To(Equal(strings.Contains(comment, "Output only.")), "%s: comment and field_behavior disagree about output only", f.FullName())
				if behavior != horizonv1.FieldBehavior_FIELD_BEHAVIOR_OUTPUT_ONLY {
					Expect(behavior == horizonv1.FieldBehavior_FIELD_BEHAVIOR_REQUIRED).
						To(Equal(regexp.MustCompile(`\bRequired\b`).MatchString(comment)), "%s: comment and field_behavior disagree about required", f.FullName())
				}
			}
		})
	})

	It("marks exactly the oneofs its comments call required", func() {
		marked := 0
		eachMessage(func(m protoreflect.MessageDescriptor) {
			for i := range m.Oneofs().Len() {
				o := m.Oneofs().Get(i)
				if o.IsSynthetic() {
					continue
				}
				comment := protodoc.Comment(o.FullName())
				Expect(comment).NotTo(BeEmpty(), "%s has a comment", o.FullName())
				required := proto.GetExtension(o.Options(), horizonv1.E_OneofRequired).(bool)
				if required {
					marked++
				}
				Expect(required).To(Equal(regexp.MustCompile(`\bRequired\b`).MatchString(comment)), "%s: comment and oneof_required disagree", o.FullName())
			}
		})
		Expect(marked).To(BeNumerically(">", 0))
	})

	It("says what every update mask addresses, so a client can derive it", func() {
		eachMessage(func(m protoreflect.MessageDescriptor) {
			for i := range m.Fields().Len() {
				f := m.Fields().Get(i)
				of := proto.GetExtension(f.Options(), horizonv1.E_MaskOf).(string)
				isMask := f.Message() != nil && f.Message().FullName() == "google.protobuf.FieldMask"
				if isMask && f.Name() == "update_mask" {
					Expect(of).NotTo(BeEmpty(), "%s names what its paths address", f.FullName())
				}
				if of == "" {
					continue
				}
				Expect(isMask).To(BeTrue(), "%s carries mask_of but is no field mask", f.FullName())
				patch := m.Fields().ByName(protoreflect.Name(of))
				Expect(patch).NotTo(BeNil(), "%s addresses %s, a field of %s", f.FullName(), of, m.FullName())
				Expect(patch.Message()).NotTo(BeNil(), "%s addresses a message", f.FullName())
			}
		})
	})

	It("shares one mutation vocabulary between ApplyChangeSet and the standalone procedures", func() {
		mutation := (&horizonv1.Mutation{}).ProtoReflect().Descriptor()
		operations := mutation.Oneofs().ByName("operation")
		standalone := map[protoreflect.FullName]protoreflect.MethodDescriptor{}
		for _, m := range methods() {
			if f := m.Input().Fields().ByName("mutation"); f != nil {
				Expect(standalone).NotTo(HaveKey(f.Message().FullName()), "%s: two procedures take one mutation", m.Name())
				standalone[f.Message().FullName()] = m
			}
		}
		Expect(standalone).To(HaveLen(operations.Fields().Len()), "every Mutation operation is a standalone procedure, and no more")
		for i := range operations.Fields().Len() {
			op := operations.Fields().Get(i)
			Expect(standalone).To(HaveKey(op.Message().FullName()), "Mutation.%s has no standalone procedure", op.Name())
		}
	})

	It("takes an idempotency key on every mutation request", func() {
		for _, m := range methods() {
			if readOnly(m) {
				Expect(m.Input().Fields().ByName("idempotency_key")).To(BeNil(), "%s reads, so it takes no key", m.Name())
				continue
			}
			key := m.Input().Fields().ByName("idempotency_key")
			Expect(key).NotTo(BeNil(), "%s writes, so it takes an idempotency key", m.Name())
			Expect(key.Kind()).To(Equal(protoreflect.StringKind))
		}
	})

	It("marks exactly the reads as having no side effects", func() {
		reads := regexp.MustCompile(`^(Get|List|Lookup|Search|Traverse|Export|Validate)`)
		for _, m := range methods() {
			Expect(readOnly(m)).To(Equal(reads.MatchString(string(m.Name()))), "%s", m.Name())
		}
	})

	It("gives every procedure a CLI command whose arguments and flags name settable request fields", func() {
		// settable is a field a command line can fill: a scalar, an enum,
		// a list of either, or a Unit, which a flag sets by being given.
		settable := func(f protoreflect.FieldDescriptor) bool {
			if f == nil || f.IsMap() {
				return false
			}
			if f.Kind() == protoreflect.MessageKind {
				return !f.IsList() && f.Message().FullName() == "horizon.v1.Unit"
			}
			return true
		}
		paths := map[string]protoreflect.Name{}
		for _, m := range methods() {
			s := surface(m)
			Expect(s).NotTo(BeNil(), "%s has no horizon.v1.surface", m.Name())
			Expect(s.GetCli()).NotTo(BeEmpty(), "%s is reachable from no CLI command", m.Name())
			for _, c := range s.GetCli() {
				Expect(c.GetPath()).To(MatchRegexp(`^[a-z]+(-[a-z]+)*( [a-z]+(-[a-z]+)*)*$`), "%s", m.Name())
				Expect(paths).NotTo(HaveKey(c.GetPath()), "%q is the command of both %s and %s", c.GetPath(), paths[c.GetPath()], m.Name())
				paths[c.GetPath()] = m.Name()
				set := map[string]bool{}
				claim := func(path string) {
					Expect(set).NotTo(HaveKey(path), "%s: %q sets %s twice", m.Name(), c.GetPath(), path)
					set[path] = true
				}
				for _, arg := range c.GetArgs() {
					Expect(settable(fieldAt(m.Input(), arg))).To(BeTrue(), "%s: %q takes argument %s, which is not a settable request field", m.Name(), c.GetPath(), arg)
					claim(arg)
				}
				for flag, path := range c.GetFlags() {
					Expect(flag).To(MatchRegexp(`^[a-z]+(-[a-z]+)*$`), "%s: flag %q", m.Name(), flag)
					Expect(settable(fieldAt(m.Input(), path))).To(BeTrue(), "%s: %q flag --%s sets %s, which is not a settable request field", m.Name(), c.GetPath(), flag, path)
					claim(path)
				}
				for path, value := range c.GetFixed() {
					f := fieldAt(m.Input(), path)
					Expect(settable(f)).To(BeTrue(), "%s: %q fixes %s, which is not a settable request field", m.Name(), c.GetPath(), path)
					if f.Kind() == protoreflect.EnumKind {
						_, ok := codec.Value(f.Enum(), value)
						Expect(ok).To(BeTrue(), "%s: %q fixes %s to %q, which is not one of %v", m.Name(), c.GetPath(), path, value, codec.EnumNames(f.Enum()))
					}
					claim(path)
				}
			}
		}
	})

	It("keeps out of MCP only the logical export", func() {
		for _, m := range methods() {
			Expect(surface(m).GetMcpExclude()).To(Equal(m.Name() == "ExportSnapshot"), "%s", m.Name())
		}
	})
})
