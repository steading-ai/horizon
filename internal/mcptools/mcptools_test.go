package mcptools_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/admin"
	"github.com/steading-ai/horizon/internal/client"
	"github.com/steading-ai/horizon/internal/config"
	"github.com/steading-ai/horizon/internal/domain"
	"github.com/steading-ai/horizon/internal/mcptools"
	"github.com/steading-ai/horizon/internal/server"
	"github.com/steading-ai/horizon/internal/server/interceptor"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("The tool list", Label(testsupport.DBLabel), func() {
	It("has one tool per procedure the contract does not exclude, so it cannot drift", func() {
		service := horizonv1.File_horizon_v1_service_proto.Services().ByName("HorizonService")
		var want []string
		for i := range service.Methods().Len() {
			m := service.Methods().Get(i)
			surface, _ := proto.GetExtension(m.Options(), horizonv1.E_Surface).(*horizonv1.MethodSurface)
			if !surface.GetMcpExclude() {
				want = append(want, string(m.Name()))
			}
		}
		var got []string
		for _, t := range mcptools.Tools() {
			got = append(got, t.Name)
		}
		Expect(got).To(HaveLen(len(want)))
		Expect(got).To(ContainElements("create_record", "apply_change_set", "get_context", "search", "traverse"))
		Expect(got).NotTo(ContainElement("export_snapshot"), "the export is excluded from MCP")
	})

	It("gives every tool a valid JSON Schema whose enums use short names, and annotates reads read-only and writes not", func(ctx SpecContext) {
		session := connectSession(ctx, staticCaller{})
		res, err := session.ListTools(ctx, &mcp.ListToolsParams{})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Tools).To(HaveLen(len(mcptools.Tools())))

		service := horizonv1.File_horizon_v1_service_proto.Services().ByName("HorizonService")
		readOnly := map[string]bool{}
		for _, t := range mcptools.Tools() {
			readOnly[t.Name] = t.ReadOnly
		}
		short := regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
		for _, t := range res.Tools {
			raw, err := json.Marshal(t.InputSchema)
			Expect(err).NotTo(HaveOccurred())
			var schema jsonschema.Schema
			Expect(json.Unmarshal(raw, &schema)).To(Succeed(), t.Name)
			_, err = schema.Resolve(nil)
			Expect(err).NotTo(HaveOccurred(), t.Name)
			Expect(t.OutputSchema).NotTo(BeNil(), t.Name)
			resolve(t.OutputSchema)
			Expect(t.Title).NotTo(BeEmpty(), t.Name)
			for _, e := range enums(t.InputSchema) {
				Expect(e).To(MatchRegexp(short.String()), t.Name)
			}
			Expect(t.Annotations.ReadOnlyHint).To(Equal(readOnly[t.Name]), t.Name)
		}

		By("read-only is exactly the procedures with no side effects")
		for i := range service.Methods().Len() {
			m := service.Methods().Get(i)
			opts, _ := m.Options().(*descriptorpb.MethodOptions)
			for _, t := range mcptools.Tools() {
				if t.Name == snakeName(string(m.Name())) {
					Expect(t.ReadOnly).To(Equal(opts.GetIdempotencyLevel() == descriptorpb.MethodOptions_NO_SIDE_EFFECTS), t.Name)
				}
			}
		}
		Expect(readOnly["search"]).To(BeTrue())
		Expect(readOnly["update_record"]).To(BeFalse())
	})
})

var _ = Describe("A mutation through MCP", Label(testsupport.DBLabel), func() {
	It("returns the current revision on a stale update, and replays the original result for a retried key", func(ctx SpecContext) {
		h := startHorizon(ctx)
		session := connectSession(ctx, h.socketCaller())

		created := call(ctx, session, "create_area", map[string]any{"idempotency_key": "make-home", "name": "Home"})
		Expect(created.IsError).To(BeFalse(), text(created))
		id := dig(created.StructuredContent, "result", "resources", 0, "resource", "area", "id").(string)

		By("a response lost, the same key retried, gives the original result and writes nothing more")
		again := call(ctx, session, "create_area", map[string]any{"idempotency_key": "make-home", "name": "Home"})
		Expect(again.StructuredContent).To(Equal(created.StructuredContent))
		listed := call(ctx, session, "list_areas", map[string]any{})
		Expect(dig(listed.StructuredContent, "areas")).To(HaveLen(1))

		By("a minted key comes back for reuse")
		renamed := call(ctx, session, "update_area", map[string]any{"area_id": id, "expected_revision": 1, "patch": map[string]any{"name": "House"}})
		Expect(renamed.IsError).To(BeFalse(), text(renamed))
		Expect(sc(renamed)["idempotency_key"]).To(MatchRegexp(`^[0-9A-Z]{26}$`))

		By("a stale update reports the current revision")
		stale := call(ctx, session, "update_area", map[string]any{"area_id": id, "expected_revision": 1, "patch": map[string]any{"name": "Cottage"}})
		Expect(stale.IsError).To(BeTrue())
		Expect(sc(stale)["code"]).To(Equal("aborted"))
		Expect(dig(stale.StructuredContent, "details", 0, "reason")).To(Equal("revision_conflict"))
		Expect(dig(stale.StructuredContent, "details", 0, "current_revision")).To(BeNumerically("==", 2), "a revision is a number")
		Expect(sc(stale)["next_step"]).To(ContainSubstring("Reread"))
		Expect(sc(stale)["idempotency_key"]).NotTo(BeEmpty())

		By("the service records the calls as MCP, labelled with the client's name")
		changes := call(ctx, session, "list_changes", map[string]any{})
		Expect(dig(changes.StructuredContent, "changesets", 0, "client", "kind")).To(Equal("mcp"))
		Expect(dig(changes.StructuredContent, "changesets", 0, "client", "label")).To(Equal("spec-agent"))
	})

	It("never activates a commitment the request does not ask to activate", func(ctx SpecContext) {
		h := startHorizon(ctx)
		session := connectSession(ctx, h.socketCaller())
		goal := call(ctx, session, "create_record", map[string]any{"record": map[string]any{"title": "Goal", "outcome": map[string]any{"desired_condition": "x"}}})
		goalID := dig(goal.StructuredContent, "result", "resources", 0, "resource", "record", "id").(string)
		c := call(ctx, session, "create_record", map[string]any{"record": map[string]any{"title": "Invest", "commitment": map[string]any{"target_id": goalID, "scope": "A week"}}})
		Expect(c.IsError).To(BeFalse(), text(c))
		Expect(dig(c.StructuredContent, "result", "resources", 0, "resource", "record", "commitment", "state")).To(Equal("proposed"))
		activate := call(ctx, session, "transition_record", map[string]any{
			"record_id": dig(c.StructuredContent, "result", "resources", 0, "resource", "record", "id"), "expected_revision": 1, "to": map[string]any{"commitment": "active"}})
		Expect(activate.IsError).To(BeTrue())
		Expect(dig(activate.StructuredContent, "details", 0, "reason")).To(Equal("missing_authority_basis"))
		Expect(sc(activate)["next_step"]).To(ContainSubstring("authority basis"))
	})

	It("refuses arguments that are not the request, saying how", func(ctx SpecContext) {
		h := startHorizon(ctx)
		session := connectSession(ctx, h.socketCaller())
		bad := callUnchecked(ctx, session, "create_area", map[string]any{"name": "Home", "colour": "Typo"})
		Expect(bad.IsError).To(BeTrue())
		Expect(sc(bad)["code"]).To(Equal("invalid_argument"))
		Expect(sc(bad)["message"]).To(ContainSubstring("colour"))
		Expect(sc(bad)["message"]).To(ContainSubstring("idempotency_key, name, parent_id"), "naming the tool's arguments, not the request's fields")

		By("a refusal from decoding names the path in the tool's arguments")
		misspelt := callUnchecked(ctx, session, "update_area", map[string]any{"area_id": "a", "patch": map[string]any{"colour": "red"}})
		Expect(misspelt.IsError).To(BeTrue())
		Expect(sc(misspelt)["message"]).To(ContainSubstring("patch"))
		Expect(sc(misspelt)["message"]).NotTo(ContainSubstring("mutation."))

		By("the mutation's fields sit beside the request's, never under it")
		nested := callUnchecked(ctx, session, "create_area", map[string]any{"mutation": map[string]any{"name": "Home"}})
		Expect(nested.IsError).To(BeTrue())
		Expect(sc(nested)["message"]).To(ContainSubstring("beside"))
	})
})

var _ = Describe("Tool arguments", Label(testsupport.DBLabel), func() {
	It("say a mutation's request in fewer words: its fields beside the request's, and the mask the patch implies", func(ctx SpecContext) {
		h := startHorizon(ctx)
		session := connectSession(ctx, h.socketCaller())
		created := call(ctx, session, "create_record", map[string]any{"rationale": "A spec", "record": map[string]any{
			"title": "Ship", "body": "Draft.", "tags": []any{"a"}, "outcome": map[string]any{"desired_condition": "Shipped", "mode": "achieve"}}})
		record := dig(created.StructuredContent, "result", "resources", 0, "resource", "record").(map[string]any)
		id := record["id"]
		Expect(dig(record, "meta", "revision")).To(BeNumerically("==", 1))

		By("a patch without a mask assigns exactly what it gives, a section's fields beneath it")
		updated := call(ctx, session, "update_record", map[string]any{"record_id": id, "expected_revision": 1,
			"patch": map[string]any{"title": "Ship it", "outcome": map[string]any{"desired_condition": "Shipped twice"}}})
		after := dig(updated.StructuredContent, "result", "resources", 0, "resource", "record")
		Expect(dig(after, "title")).To(Equal("Ship it"))
		Expect(dig(after, "outcome", "desired_condition")).To(Equal("Shipped twice"))
		Expect(dig(after, "body")).To(Equal("Draft."), "a field the patch leaves out is unchanged")
		Expect(dig(after, "tags")).To(ConsistOf("a"))
		Expect(dig(after, "outcome", "mode")).To(Equal("achieve"))

		By("an empty value the patch gives is assigned, as a masked one is")
		emptied := call(ctx, session, "update_record", map[string]any{"record_id": id, "expected_revision": 2, "patch": map[string]any{"tags": []any{}}})
		Expect(dig(emptied.StructuredContent, "result", "resources", 0, "resource", "record", "tags")).To(BeNil())

		By("a mask the call gives is kept exactly, so a patch may carry more than it assigns")
		masked := call(ctx, session, "update_record", map[string]any{"record_id": id, "expected_revision": 3,
			"patch": map[string]any{"title": "Ignored", "body": "Second draft."}, "update_mask": []any{"body"}})
		kept := dig(masked.StructuredContent, "result", "resources", 0, "resource", "record")
		Expect(dig(kept, "title")).To(Equal("Ship it"))
		Expect(dig(kept, "body")).To(Equal("Second draft."))

		By("clearing stays explicit")
		cleared := call(ctx, session, "update_record", map[string]any{"record_id": id, "expected_revision": 4, "patch": map[string]any{}, "clear_mask": []any{"body"}})
		Expect(dig(cleared.StructuredContent, "result", "resources", 0, "resource", "record", "body")).To(BeNil())

		By("inside a ChangeSet, each update derives its own mask")
		applied := call(ctx, session, "apply_change_set", map[string]any{"mutations": []any{
			map[string]any{"update_record": map[string]any{"record_id": id, "expected_revision": 5, "patch": map[string]any{"title": "Shipped"}}},
		}})
		Expect(dig(applied.StructuredContent, "result", "resources", 0, "resource", "record", "title")).To(Equal("Shipped"))
	})
})

var _ = Describe("Tool results", Label(testsupport.DBLabel), func() {
	It("are one line of JSON, the structured content as text, with integers as numbers", func(ctx SpecContext) {
		h := startHorizon(ctx)
		session := connectSession(ctx, h.socketCaller())
		created := call(ctx, session, "create_area", map[string]any{"name": "Home"})
		Expect(text(created)).NotTo(ContainSubstring("\n"))
		var fromText map[string]any
		Expect(json.Unmarshal([]byte(text(created)), &fromText)).To(Succeed())
		Expect(fromText).To(Equal(created.StructuredContent))
		Expect(dig(fromText, "result", "cursor")).To(BeNumerically(">", 0))
		Expect(dig(fromText, "result", "resources", 0, "resource", "area", "meta", "revision")).To(BeNumerically("==", 1))
	})
})

var _ = Describe("Retrying under a minted key", Label(testsupport.DBLabel), func() {
	It("returns exactly the original result, key and all", func(ctx SpecContext) {
		h := startHorizon(ctx)
		session := connectSession(ctx, h.socketCaller())
		first := call(ctx, session, "create_area", map[string]any{"name": "Home"})
		Expect(first.IsError).To(BeFalse(), text(first))
		key := sc(first)["idempotency_key"].(string)
		retry := call(ctx, session, "create_area", map[string]any{"idempotency_key": key, "name": "Home"})
		Expect(retry.StructuredContent).To(Equal(first.StructuredContent))
		Expect(text(retry)).To(Equal(text(first)))
	})
})

var _ = Describe("Tool errors", Label(testsupport.DBLabel), func() {
	It("give a next step for every reason, naming only tools that exist", func() {
		names := map[string]bool{}
		for _, t := range mcptools.Tools() {
			names[t.Name] = true
		}
		// A snake_case word that starts with an operation and is no
		// request's field names a tool.
		fields := map[string]bool{}
		service := horizonv1.File_horizon_v1_service_proto.Services().ByName("HorizonService")
		var walk func(md protoreflect.MessageDescriptor)
		seen := map[protoreflect.FullName]bool{}
		walk = func(md protoreflect.MessageDescriptor) {
			if seen[md.FullName()] {
				return
			}
			seen[md.FullName()] = true
			for i := range md.Fields().Len() {
				f := md.Fields().Get(i)
				fields[string(f.Name())] = true
				if f.Message() != nil {
					walk(f.Message())
				}
			}
		}
		for i := range service.Methods().Len() {
			walk(service.Methods().Get(i).Input())
		}
		tool := regexp.MustCompile(`\b[a-z]+(?:_[a-z]+)+\b`)
		for n, name := range horizonv1.ErrorReason_name {
			reason := horizonv1.ErrorReason(n)
			if reason == horizonv1.ErrorReason_ERROR_REASON_UNSPECIFIED {
				continue
			}
			step := mcptools.NextSteps[reason]
			Expect(step).NotTo(BeEmpty(), name)
			for _, word := range tool.FindAllString(step, -1) {
				verb := regexp.MustCompile(`^(get|list|lookup|search|create|update|apply|validate|record|transition|set|remove|add|supersede|archive|restore|move|reorder|adopt)_`)
				if names[word] || fields[word] || !verb.MatchString(word) {
					continue
				}
				Fail(name + " names " + word + ", which is not a tool")
			}
		}
	})
})

var _ = Describe("MCP over an address", Label(testsupport.DBLabel), func() {
	It("behaves against a server on a faked tailnet exactly as over the socket", func(ctx SpecContext) {
		overSocket := startHorizon(ctx)
		overTailnet := startHorizon(ctx)
		a := scenario(ctx, connectSession(ctx, overSocket.socketCaller()))
		b := scenario(ctx, connectSession(ctx, overTailnet.tailnetCaller()))
		Expect(b).To(Equal(a))
		Expect(a.errorReason).To(Equal("revision_conflict"))
	})
})

// outcome is what a scenario observably left behind, without the IDs and
// times that differ between instances.
type outcome struct {
	names       []string
	revision    any
	errorReason string
	errorCode   string
	clientKind  string
}

func scenario(ctx context.Context, session *mcp.ClientSession) outcome {
	GinkgoHelper()
	created := call(ctx, session, "create_area", map[string]any{"name": "Home"})
	Expect(created.IsError).To(BeFalse(), text(created))
	id := dig(created.StructuredContent, "result", "resources", 0, "resource", "area", "id").(string)
	call(ctx, session, "create_area", map[string]any{"name": "Garden", "parent_id": id})
	call(ctx, session, "update_area", map[string]any{"area_id": id, "expected_revision": 1, "patch": map[string]any{"name": "House"}})
	stale := call(ctx, session, "update_area", map[string]any{"area_id": id, "expected_revision": 1, "patch": map[string]any{"name": "Shed"}})
	var o outcome
	o.errorCode, _ = sc(stale)["code"].(string)
	o.errorReason, _ = dig(stale.StructuredContent, "details", 0, "reason").(string)
	listed := call(ctx, session, "list_areas", map[string]any{})
	for _, e := range dig(listed.StructuredContent, "areas").([]any) {
		o.names = append(o.names, dig(e, "area", "name").(string))
	}
	got := call(ctx, session, "get_resource", map[string]any{"ref": map[string]any{"type": "area", "id": id}})
	o.revision = dig(got.StructuredContent, "resource", "area", "meta", "revision")
	changes := call(ctx, session, "list_changes", map[string]any{})
	o.clientKind, _ = dig(changes.StructuredContent, "changesets", 0, "client", "kind").(string)
	return o
}

// horizon is a running service: its socket, and its faked tailnet.
type horizon struct {
	socket  string
	tailnet string
}

// startHorizon runs a server over a fresh database, mapping this process's
// uid and a faked tailnet node to one principal.
func startHorizon(ctx context.Context) horizon {
	GinkgoHelper()
	url := pg.DatabaseURL(ctx)
	_, err := admin.Bootstrap(ctx, url, admin.Mapping{Scheme: "unix", Value: strconv.Itoa(os.Getuid()), DisplayName: "Spec person"})
	Expect(err).NotTo(HaveOccurred())
	_, err = admin.Bootstrap(ctx, url, admin.Mapping{Scheme: "tailscale", Value: "nSPECNODE1", DisplayName: "Spec person"})
	Expect(err).NotTo(HaveOccurred())
	dir, err := os.MkdirTemp("", "hzm")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(os.RemoveAll, dir)
	st, err := admin.Open(ctx, url)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(st.Close)
	d := domain.New(st, "0.0.0-spec")
	tailnet := &fakeTailnet{}
	srv := server.New(server.Config{
		SocketPath: filepath.Join(dir, "h.sock"), ShutdownTimeout: 10 * time.Second,
		Logger: slog.New(slog.DiscardHandler),
		Interceptors: []connect.ServerInterceptor{
			interceptor.NewClient(),
			interceptor.NewPrincipal(server.NewIdentityLookup(d), interceptor.UnixResolver{},
				interceptor.TailscaleResolver{WhoIs: interceptor.WhoIsFunc(func(context.Context, string) (string, error) { return "nSPECNODE1", nil })}),
		},
		Transports: []server.Transport{tailnet},
	}, server.NewService(d), d)
	Expect(srv.Listen()).To(Succeed())
	serveCtx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		_ = srv.Serve(serveCtx)
	}()
	DeferCleanup(func() {
		cancel()
		Eventually(stopped, "15s").Should(BeClosed())
	})
	return horizon{socket: filepath.Join(dir, "h.sock"), tailnet: "http://" + tailnet.ln.Addr().String()}
}

// socketCaller and tailnetCaller are how horizon mcp reaches the service
// with --socket and with --address.
func (h horizon) socketCaller() mcptools.Connect {
	return connectWith(config.Settings{Socket: h.socket})
}

func (h horizon) tailnetCaller() mcptools.Connect {
	return connectWith(config.Settings{Address: h.tailnet})
}

// connectWith reaches the service the settings name, as horizon mcp does,
// labelled with the MCP client's name.
func connectWith(s config.Settings) mcptools.Connect {
	return func(label string) (mcptools.Caller, error) {
		return client.New(s, client.Identity{Kind: horizonv1.ClientKind_CLIENT_KIND_MCP, Label: label})
	}
}

// fakeTailnet stands in for the tailnet transport: a loopback TCP listener
// whose connections are marked as tsnet's are.
type fakeTailnet struct{ ln net.Listener }

func (f *fakeTailnet) Name() string { return "fake tailnet" }
func (f *fakeTailnet) Listen() (net.Listener, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	f.ln = ln
	return ln, err
}
func (f *fakeTailnet) ConnContext(ctx context.Context, conn net.Conn) context.Context {
	return interceptor.TailnetConnContext(ctx, conn)
}
func (f *fakeTailnet) Guard(next http.Handler) http.Handler { return next }
func (f *fakeTailnet) Close() error                         { return nil }

// staticCaller is a Caller for specs that list tools and call none.
type staticCaller struct{}

func (staticCaller) connect(string) (mcptools.Caller, error) { return nil, nil }

// connectSession is an MCP client session, named spec-agent, with a server
// whose tools call through connect.
func connectSession(ctx context.Context, connect any) *mcp.ClientSession {
	GinkgoHelper()
	var c mcptools.Connect
	switch v := connect.(type) {
	case mcptools.Connect:
		c = v
	case staticCaller:
		c = v.connect
	}
	serverT, clientT := mcp.NewInMemoryTransports()
	srv := mcptools.NewServer(c)
	ss, err := srv.Connect(ctx, serverT, nil)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(ss.Close)
	cl := mcp.NewClient(&mcp.Implementation{Name: "spec-agent", Version: "0"}, nil)
	cs, err := cl.Connect(ctx, clientT, nil)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(cs.Close)
	return cs
}

// call calls a tool with arguments its input schema admits, and checks
// that a result its output schema describes comes back. An error's JSON,
// which travels as text, is read into the structured content for the
// spec to inspect.
func call(ctx context.Context, s *mcp.ClientSession, tool string, args map[string]any) *mcp.CallToolResult {
	GinkgoHelper()
	in, out := schemas(ctx, s, tool)
	Expect(in.Validate(roundTrip(args))).To(Succeed(), "%s's arguments against its input schema", tool)
	res := callUnchecked(ctx, s, tool, args)
	if !res.IsError {
		Expect(out.Validate(res.StructuredContent)).To(Succeed(), "%s's result against its output schema", tool)
	}
	return res
}

// callUnchecked calls a tool with any arguments at all.
func callUnchecked(ctx context.Context, s *mcp.ClientSession, tool string, args map[string]any) *mcp.CallToolResult {
	GinkgoHelper()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	Expect(err).NotTo(HaveOccurred())
	if res.IsError {
		Expect(res.StructuredContent).To(BeNil(), "an error carries its JSON as text alone")
		var m map[string]any
		Expect(json.Unmarshal([]byte(text(res)), &m)).To(Succeed())
		res.StructuredContent = m
		return res
	}
	res.StructuredContent = roundTrip(res.StructuredContent)
	return res
}

// schemas are a tool's input and output schemas as the session lists them.
func schemas(ctx context.Context, s *mcp.ClientSession, tool string) (in, out *jsonschema.Resolved) {
	GinkgoHelper()
	list, err := s.ListTools(ctx, &mcp.ListToolsParams{})
	Expect(err).NotTo(HaveOccurred())
	for _, t := range list.Tools {
		if t.Name == tool {
			return resolve(t.InputSchema), resolve(t.OutputSchema)
		}
	}
	Fail("no tool " + tool)
	return nil, nil
}

func resolve(schema any) *jsonschema.Resolved {
	GinkgoHelper()
	raw, err := json.Marshal(schema)
	Expect(err).NotTo(HaveOccurred())
	var s jsonschema.Schema
	Expect(json.Unmarshal(raw, &s)).To(Succeed())
	r, err := s.Resolve(nil)
	Expect(err).NotTo(HaveOccurred())
	return r
}

// roundTrip is a value as JSON decodes it: objects as maps, numbers as
// float64, which is what a schema validates.
func roundTrip(v any) map[string]any {
	GinkgoHelper()
	raw, err := json.Marshal(v)
	Expect(err).NotTo(HaveOccurred())
	var m map[string]any
	Expect(json.Unmarshal(raw, &m)).To(Succeed())
	return m
}

func text(r *mcp.CallToolResult) string {
	if len(r.Content) == 0 {
		return ""
	}
	if t, ok := r.Content[0].(*mcp.TextContent); ok {
		return t.Text
	}
	return ""
}

func dig(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				return nil
			}
			v = m[k]
		case int:
			l, ok := v.([]any)
			if !ok || k >= len(l) {
				return nil
			}
			v = l[k]
		}
	}
	return v
}

// enums are every enum value a schema lists.
func enums(v any) []string {
	var out []string
	switch s := v.(type) {
	case map[string]any:
		for k, x := range s {
			if k == "enum" {
				for _, e := range x.([]any) {
					out = append(out, e.(string))
				}
				continue
			}
			out = append(out, enums(x)...)
		}
	case []any:
		for _, x := range s {
			out = append(out, enums(x)...)
		}
	}
	return out
}

func snakeName(name string) string {
	out := []rune{}
	for i, r := range name {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				out = append(out, '_')
			}
			r += 'a' - 'A'
		}
		out = append(out, r)
	}
	return string(out)
}

// sc is a tool result's structured content as an object.
func sc(r *mcp.CallToolResult) map[string]any {
	m, _ := r.StructuredContent.(map[string]any)
	return m
}
