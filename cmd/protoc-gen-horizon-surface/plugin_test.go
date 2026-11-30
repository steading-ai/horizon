package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/pluginpb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/codec"
	"github.com/steading-ai/horizon/internal/protodoc"
	"github.com/steading-ai/horizon/internal/surface"
)

// The specs run the generator on horizon's own contract, from the
// descriptor set with source information the build commits, as buf hands
// it over.

// horizonConfig is the configuration buf.gen.yaml gives the plugin.
var horizonConfig = func() config {
	raw, err := os.ReadFile("../../buf.gen.yaml")
	if err != nil {
		panic(err)
	}
	param := func(name string) string {
		m := regexp.MustCompile(`- ` + name + `=(\S+)`).FindSubmatch(raw)
		if m == nil {
			panic("buf.gen.yaml gives the surface plugin no " + name)
		}
		return string(m[1])
	}
	cfg := config{
		surface:        param("surface"),
		serviceSurface: param("service_surface"),
		fieldBehavior:  param("field_behavior"),
		maskOf:         param("mask_of"),
		oneofRequired:  param("oneof_required"),
		runtime:        param("runtime"),
		reserved:       map[string]bool{},
	}
	for _, f := range strings.Split(param("reserved_flags"), ":") {
		cfg.reserved[f] = true
	}
	return cfg
}()

// request is the CodeGeneratorRequest for horizon's contract, with edit
// applied to each method's surface option.
func request(edit func(method string, s *horizonv1.MethodSurface)) *pluginpb.CodeGeneratorRequest {
	GinkgoHelper()
	return requestWith(edit, nil)
}

// serviceRequest is the request with edit applied to the service's own
// surface option.
func serviceRequest(edit func(s *horizonv1.ServiceSurface)) *pluginpb.CodeGeneratorRequest {
	GinkgoHelper()
	return requestWith(nil, func(fdp *descriptorpb.FileDescriptorProto) {
		opts := fdp.GetService()[0].GetOptions()
		raw, err := proto.Marshal(opts)
		Expect(err).NotTo(HaveOccurred())
		fresh := &descriptorpb.ServiceOptions{}
		Expect(proto.Unmarshal(raw, fresh)).To(Succeed())
		ss := proto.Clone(proto.GetExtension(fresh, horizonv1.E_ServiceSurface).(*horizonv1.ServiceSurface)).(*horizonv1.ServiceSurface)
		edit(ss)
		proto.SetExtension(opts, horizonv1.E_ServiceSurface, ss)
	})
}

func requestWith(edit func(method string, s *horizonv1.MethodSurface), editFile func(*descriptorpb.FileDescriptorProto)) *pluginpb.CodeGeneratorRequest {
	GinkgoHelper()
	return requestEditing(edit, map[string]func(*descriptorpb.FileDescriptorProto){"horizon/v1/service.proto": editFile})
}

// requestEditing is the request with each file's edit applied to it.
func requestEditing(edit func(method string, s *horizonv1.MethodSurface), editFiles map[string]func(*descriptorpb.FileDescriptorProto)) *pluginpb.CodeGeneratorRequest {
	GinkgoHelper()
	req := &pluginpb.CodeGeneratorRequest{Parameter: proto.String("paths=source_relative")}
	seen := map[string]bool{}
	var add func(fd protoreflect.FileDescriptor)
	add = func(fd protoreflect.FileDescriptor) {
		if seen[fd.Path()] {
			return
		}
		seen[fd.Path()] = true
		for i := range fd.Imports().Len() {
			add(fd.Imports().Get(i).FileDescriptor)
		}
		fdp := protodesc.ToFileDescriptorProto(fd)
		if editFile := editFiles[fd.Path()]; editFile != nil {
			editFile(fdp)
		}
		if fd.Path() == "horizon/v1/service.proto" && edit != nil {
			for _, m := range fdp.GetService()[0].GetMethod() {
				opts := m.GetOptions()
				s := surfaceOf(opts)
				edit(m.GetName(), s)
				proto.SetExtension(opts, horizonv1.E_Surface, s)
			}
		}
		req.ProtoFile = append(req.ProtoFile, fdp)
		if strings.HasPrefix(fd.Path(), "horizon/") {
			req.FileToGenerate = append(req.FileToGenerate, fd.Path())
		}
	}
	protodoc.Files().RangeFiles(func(fd protoreflect.FileDescriptor) bool {
		add(fd)
		return true
	})
	return req
}

// surfaceOf is a method's surface option as horizon's own type, whichever
// form the descriptor set decoded it into.
func surfaceOf(opts *descriptorpb.MethodOptions) *horizonv1.MethodSurface {
	GinkgoHelper()
	raw, err := proto.Marshal(opts)
	Expect(err).NotTo(HaveOccurred())
	fresh := &descriptorpb.MethodOptions{}
	Expect(proto.Unmarshal(raw, fresh)).To(Succeed())
	s, _ := proto.GetExtension(fresh, horizonv1.E_Surface).(*horizonv1.MethodSurface)
	return proto.Clone(s).(*horizonv1.MethodSurface)
}

// run generates from req, returning the files by name, or the error.
func run(req *pluginpb.CodeGeneratorRequest, cfg config) (map[string]string, error) {
	GinkgoHelper()
	gen, err := protogen.Options{}.New(req)
	Expect(err).NotTo(HaveOccurred())
	if err := generate(gen, cfg); err != nil {
		return nil, err
	}
	res := gen.Response()
	if res.Error != nil {
		return nil, errorString(res.GetError())
	}
	out := map[string]string{}
	for _, f := range res.GetFile() {
		out[f.GetName()] = f.GetContent()
	}
	return out, nil
}

type errorString string

func (e errorString) Error() string { return string(e) }

var _ = Describe("Generating horizon's surface", func() {
	It("reproduces the committed output exactly", func() {
		files, err := run(request(nil), horizonConfig)
		Expect(err).NotTo(HaveOccurred())
		Expect(files).To(HaveKey("horizon/v1/horizonv1surface/service.surface.go"))
		committed, err := filepath.Glob("../../gen/horizon/v1/horizonv1surface/*/*.json")
		Expect(err).NotTo(HaveOccurred())
		Expect(files).To(HaveLen(len(committed)+1), "one Go file, a request schema per procedure, and an argument and a result schema per tool")
		for name, content := range files {
			onDisk, err := os.ReadFile(filepath.Join("../../gen", name))
			Expect(err).NotTo(HaveOccurred(), name)
			Expect(content).To(Equal(string(onDisk)), name)
		}
	})

	DescribeTable("fails, naming the procedure and the path, when a surface names a field that does not exist",
		func(edit func(s *horizonv1.MethodSurface), path string) {
			_, err := run(request(func(method string, s *horizonv1.MethodSurface) {
				if method == "GetResource" {
					edit(s)
				}
			}), horizonConfig)
			Expect(err).To(MatchError(SatisfyAll(
				ContainSubstring("horizon.v1.HorizonService.GetResource"),
				ContainSubstring(path),
			)))
		},
		Entry("in a positional argument", func(s *horizonv1.MethodSurface) { s.Cli[0].Args = []string{"ref.nope"} }, `"ref.nope"`),
		Entry("in a flag", func(s *horizonv1.MethodSurface) { s.Cli[0].Flags = map[string]string{"kind": "ref.knd"} }, `"ref.knd"`),
		Entry("in a fixed value", func(s *horizonv1.MethodSurface) { s.Cli[1].Fixed = map[string]string{"ref.typo": "record"} }, `"ref.typo"`),
	)

	It("fails when a fixed value is not a legal enum value", func() {
		_, err := run(request(func(method string, s *horizonv1.MethodSurface) {
			if method == "GetResource" {
				s.Cli[1].Fixed = map[string]string{"ref.type": "no-such-type"}
			}
		}), horizonConfig)
		Expect(err).To(MatchError(SatisfyAll(ContainSubstring("GetResource"), ContainSubstring(`"no-such-type"`))))
	})

	It("fails when two procedures claim one command", func() {
		_, err := run(request(func(method string, s *horizonv1.MethodSurface) {
			if method == "ListAreas" {
				s.Cli = append(s.Cli, &horizonv1.CliCommand{Path: "record get"})
			}
		}), horizonConfig)
		Expect(err).To(MatchError(SatisfyAll(ContainSubstring("ListAreas"), ContainSubstring(`"record get"`))))
	})

	DescribeTable("fails, naming the option, when the service surface names a field or message that does not exist",
		func(edit func(s *horizonv1.ServiceSurface), want string) {
			_, err := run(serviceRequest(edit), horizonConfig)
			Expect(err).To(MatchError(SatisfyAll(ContainSubstring("horizon.v1.HorizonService"), ContainSubstring(want))))
		},
		Entry("the idempotency key field", func(s *horizonv1.ServiceSurface) { s.IdempotencyKeyField = "idem_key" }, `idempotency_key_field "idem_key"`),
		Entry("the mutation field", func(s *horizonv1.ServiceSurface) { s.MutationField = "mutaton" }, `mutation_field "mutaton"`),
		Entry("the presence message", func(s *horizonv1.ServiceSurface) { s.PresenceMessage = "horizon.v1.Unti" }, `presence_message "horizon.v1.Unti"`),
		Entry("a reach note's message", func(s *horizonv1.ServiceSurface) { s.ReachNotes[0].Message = "horizon.v1.Nope" }, `"horizon.v1.Nope"`),
	)

	DescribeTable("fails when a surface asks for what the runtime cannot do",
		func(method string, edit func(s *horizonv1.MethodSurface), want string) {
			_, err := run(request(func(m string, s *horizonv1.MethodSurface) {
				if m == method {
					edit(s)
				}
			}), horizonConfig)
			Expect(err).To(MatchError(SatisfyAll(ContainSubstring(method), ContainSubstring(want))))
		},
		Entry("a path through a repeated field", "ApplyChangeSet", func(s *horizonv1.MethodSurface) {
			s.Cli[0].Fixed = map[string]string{"mutations.create_area.name": "x"}
		}, `"mutations.create_area.name"`),
		Entry("a fixed number that does not parse", "ListAreas", func(s *horizonv1.MethodSurface) {
			s.Cli[0].Fixed = map[string]string{"page_size": "abc"}
		}, `"abc"`),
		Entry("a presence field fixed to anything but true", "ListRecords", func(s *horizonv1.MethodSurface) {
			s.Cli[0].Flags = nil
			s.Cli[0].Fixed = map[string]string{"scope.unassigned": "false"}
		}, `"true"`),
		Entry("a field set twice", "ListAreas", func(s *horizonv1.MethodSurface) {
			s.Cli[0].Flags = map[string]string{"size": "page_size"}
			s.Cli[0].Fixed = map[string]string{"page_size": "5"}
		}, `"page_size"`),
		Entry("a flag name that is not lowercase and hyphenated", "ListAreas", func(s *horizonv1.MethodSurface) {
			s.Cli[0].Flags = map[string]string{"Page Size": "page_size"}
		}, `"Page Size"`),
		Entry("a command path with stray spacing", "ListAreas", func(s *horizonv1.MethodSurface) {
			s.Cli[0].Path = "area  list"
		}, `"area  list"`),
		Entry("a command that is also a group", "ListAreas", func(s *horizonv1.MethodSurface) {
			s.Cli = append(s.Cli, &horizonv1.CliCommand{Path: "record"})
		}, `"record"`),
	)

	It("writes the request's schema as the request, and the tool's with the mutation's fields beside the request's own", func() {
		files, err := run(request(nil), horizonConfig)
		Expect(err).NotTo(HaveOccurred())
		schema := func(name string) map[string]any {
			var s map[string]any
			Expect(json.Unmarshal([]byte(files["horizon/v1/horizonv1surface/"+name]), &s)).To(Succeed(), name)
			return s
		}
		request, tool := schema("requests/update_record.json"), schema("schemas/update_record.json")
		Expect(request["properties"]).To(HaveKey("mutation"))
		Expect(request["required"]).To(ContainElements("idempotency_key", "mutation"))
		Expect(tool["properties"]).NotTo(HaveKey("mutation"))
		Expect(tool["properties"]).To(HaveKey("record_id"))
		Expect(tool["properties"]).To(HaveKey("rationale"))
		Expect(tool["required"]).To(ConsistOf("record_id", "patch"), "the key is minted, and the mask derived")

		By("a 64-bit integer is a number to a tool, and either a number or a string to Connect")
		revision := func(s map[string]any) any {
			if p, ok := s["properties"].(map[string]any)["expected_revision"]; ok {
				return p.(map[string]any)["type"]
			}
			return s["properties"].(map[string]any)["mutation"].(map[string]any)["properties"].(map[string]any)["expected_revision"].(map[string]any)["type"]
		}
		Expect(revision(tool)).To(Equal("integer"))
		Expect(revision(request)).To(ConsistOf("integer", "string"))

		By("the derived mask says how it is derived, in the tool's schema alone")
		mask := func(s map[string]any) string {
			props := s["properties"].(map[string]any)
			if m, ok := props["mutation"]; ok {
				props = m.(map[string]any)["properties"].(map[string]any)
			}
			return props["update_mask"].(map[string]any)["description"].(string)
		}
		Expect(mask(tool)).To(ContainSubstring("Omit it"))
		Expect(mask(request)).NotTo(ContainSubstring("Omit it"))

		By("a ChangeSet names each mutation's tool rather than restating it")
		apply := schema("schemas/apply_change_set.json")
		item := apply["properties"].(map[string]any)["mutations"].(map[string]any)["items"].(map[string]any)
		Expect(item["description"]).To(ContainSubstring("the arguments of the tool of its name"))
		Expect(item["maxProperties"]).To(BeNumerically("==", 1))
		Expect(item["minProperties"]).To(BeNumerically("==", 1))
		Expect(item["properties"].(map[string]any)["update_record"]).NotTo(HaveKey("properties"))
		By("a required choice inside the inlined mutation is stated on the arguments")
		move := schema("schemas/move_area.json")
		Expect(move["oneOf"]).To(ConsistOf(
			map[string]any{"required": []any{"parent_id"}},
			map[string]any{"required": []any{"root"}},
		))
		Expect(move["description"]).To(ContainSubstring("Give exactly one of parent_id, root."))

		By("a result's 64-bit integer may be a string, when a double cannot hold it")
		result := schema("results/update_record.json")
		cursor := result["properties"].(map[string]any)["result"].(map[string]any)["properties"].(map[string]any)["cursor"].(map[string]any)
		Expect(cursor["type"]).To(ConsistOf("integer", "string"))

		full := schema("requests/apply_change_set.json")
		Expect(full).To(HaveKey("$defs"), "the request's own schema states every mutation in full")
	})

	It("fails when a mutation's field would share an argument name with its request's", func() {
		_, err := run(requestWith(nil, func(fdp *descriptorpb.FileDescriptorProto) {
			for _, m := range fdp.GetMessageType() {
				if m.GetName() == "UpdateRecordRequest" {
					m.Field = append(m.Field, &descriptorpb.FieldDescriptorProto{Name: proto.String("record_id"), JsonName: proto.String("recordId"), Number: proto.Int32(99),
						Type: descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum()})
				}
			}
		}), horizonConfig)
		Expect(err).To(MatchError(SatisfyAll(ContainSubstring("horizon.v1.HorizonService.UpdateRecord"), ContainSubstring("share one argument name"))))
	})

	It("fails when mask_of is on a field that is no mask", func() {
		_, err := run(requestEditing(nil, map[string]func(*descriptorpb.FileDescriptorProto){"horizon/v1/mutations.proto": func(fdp *descriptorpb.FileDescriptorProto) {
			for _, m := range fdp.GetMessageType() {
				if m.GetName() != "UpdateAreaMutation" {
					continue
				}
				for _, f := range m.GetField() {
					if f.GetName() == "expected_revision" {
						if f.Options == nil {
							f.Options = &descriptorpb.FieldOptions{}
						}
						proto.SetExtension(f.Options, horizonv1.E_MaskOf, "patch")
					}
				}
			}
		}}), horizonConfig)
		Expect(err).To(MatchError(ContainSubstring("horizon.v1.UpdateAreaMutation.expected_revision names the field its paths address, but is no field mask")))
	})

	It("fails when a file declares more than one service", func() {
		_, err := run(requestWith(nil, func(fdp *descriptorpb.FileDescriptorProto) {
			twin := proto.Clone(fdp.GetService()[0]).(*descriptorpb.ServiceDescriptorProto)
			twin.Name = proto.String("TwinService")
			fdp.Service = append(fdp.Service, twin)
		}), horizonConfig)
		Expect(err).To(MatchError(ContainSubstring("2 services")))
	})

	It("fails when a file to generate came without source information", func() {
		_, err := run(requestWith(nil, func(fdp *descriptorpb.FileDescriptorProto) { fdp.SourceCodeInfo = nil }), horizonConfig)
		Expect(err).To(MatchError(ContainSubstring("horizon/v1/service.proto came without source information")))
	})

	It("offers a flag for exactly the kinds of field the runtime can set from a command line", func() {
		// One field of every scalar kind, singular and repeated.
		msg := &descriptorpb.DescriptorProto{Name: proto.String("Kinds")}
		for t := range descriptorpb.FieldDescriptorProto_Type_name {
			typ := descriptorpb.FieldDescriptorProto_Type(t)
			if typ == descriptorpb.FieldDescriptorProto_TYPE_GROUP || typ == descriptorpb.FieldDescriptorProto_TYPE_MESSAGE || typ == descriptorpb.FieldDescriptorProto_TYPE_ENUM {
				continue
			}
			for _, label := range []descriptorpb.FieldDescriptorProto_Label{descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL, descriptorpb.FieldDescriptorProto_LABEL_REPEATED} {
				msg.Field = append(msg.Field, &descriptorpb.FieldDescriptorProto{
					Name: proto.String(strings.ToLower(typ.String()) + "_" + strings.ToLower(label.String())), Number: proto.Int32(int32(len(msg.Field) + 1)),
					Type: typ.Enum(), Label: label.Enum(),
				})
			}
		}
		fd, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{Name: proto.String("kinds.proto"), Package: proto.String("kinds"), Syntax: proto.String("proto3"), MessageType: []*descriptorpb.DescriptorProto{msg}}, nil)
		Expect(err).NotTo(HaveOccurred())
		fields := fd.Messages().Get(0).Fields()
		Expect(fields.Len()).To(BeNumerically(">", 20))
		samples := map[protoreflect.Kind]string{protoreflect.BoolKind: "true", protoreflect.StringKind: "x", protoreflect.BytesKind: "eA=="}
		for i := range fields.Len() {
			f := fields.Get(i)
			sample, ok := samples[f.Kind()]
			if !ok {
				sample = "1"
			}
			m := dynamicpb.NewMessage(f.ContainingMessage())
			runtimeSets := surface.Set(m, string(f.Name()), []string{sample}) == nil
			Expect(settable(f, conventions{})).To(Equal(runtimeSets), string(f.Name()))
		}

		By("and an enum, which the runtime sets by its short name")
		ed := protodoc.Files()
		d, err := ed.FindDescriptorByName("horizon.v1.ListRecordsRequest")
		Expect(err).NotTo(HaveOccurred())
		kinds := d.(protoreflect.MessageDescriptor).Fields().ByName("kinds")
		Expect(settable(kinds, conventions{})).To(BeTrue())
		Expect(surface.Set(dynamicpb.NewMessage(kinds.ContainingMessage()), "kinds", []string{enumNames(kinds.Enum())[0]})).To(Succeed())
	})

	It("fails when it is not told which options to read", func() {
		cfg := horizonConfig
		cfg.surface = ""
		_, err := run(request(nil), cfg)
		Expect(err).To(MatchError(ContainSubstring("required")))

		cfg = horizonConfig
		cfg.surface = "horizon.v1.no_such_option"
		_, err = run(request(nil), cfg)
		Expect(err).To(MatchError(ContainSubstring("horizon.v1.no_such_option")))
	})

	It("names a command group's noun in the plural", func() {
		Expect(plural("inquiry")).To(Equal("inquiries"))
		Expect(plural("possibility")).To(Equal("possibilities"))
		Expect(plural("strategy")).To(Equal("strategies"))
		Expect(plural("outcome")).To(Equal("outcomes"))
		Expect(plural("changes")).To(Equal("changes"))
		Expect(plural("key")).To(Equal("keys"), "a vowel before y keeps it")
	})

	It("spells every enum value as the runtime's codec does", func() {
		protodoc.Files().RangeFiles(func(fd protoreflect.FileDescriptor) bool {
			check := func(enums protoreflect.EnumDescriptors) {
				for i := range enums.Len() {
					Expect(enumNames(enums.Get(i))).To(Equal(codec.EnumNames(enums.Get(i))), string(enums.Get(i).FullName()))
				}
			}
			check(fd.Enums())
			var walk func(protoreflect.MessageDescriptors)
			walk = func(msgs protoreflect.MessageDescriptors) {
				for i := range msgs.Len() {
					check(msgs.Get(i).Enums())
					walk(msgs.Get(i).Messages())
				}
			}
			walk(fd.Messages())
			return true
		})
	})
})
