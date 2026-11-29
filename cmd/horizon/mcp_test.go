package main_test

import (
	"context"
	"encoding/json"
	"os/exec"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

// observed is what a scenario left: state and the error, without the IDs
// and times that differ between instances.
type observed struct {
	names       []string
	title       string
	revision    any
	errorCode   string
	errorReason string
}

var _ = Describe("The same scenario through the CLI and through horizon mcp", Label(testsupport.DBLabel), func() {
	It("leaves the same state and reports the same error", func(ctx SpecContext) {
		cli := newInstance(pg.DatabaseURL(ctx))
		cli.serve()
		Expect(cli.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))
		viaMCP := newInstance(pg.DatabaseURL(ctx))
		viaMCP.serve()
		Expect(viaMCP.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))

		By("through the CLI")
		var a observed
		area := dig(jsonOut(cli.run("area", "create", "--name", "Home", "-o", "json")), "result", "resources", 0, "resource", "area", "id").(string)
		rec := dig(jsonOut(cli.runIn(`{"mutation": {"record": {"title": "Kiln", "area_ids": ["`+area+`"], "interest": {}}}}`, "record", "create", "-f", "-", "-o", "json")),
			"result", "resources", 0, "resource", "record", "id").(string)
		Expect(cli.runIn(`{"mutation": {"record_id": "`+rec+`", "expected_revision": 1, "patch": {"title": "Pottery kiln"}, "update_mask": ["title"]}}`, "record", "update", "-f", "-", "-o", "json")).To(gexec.Exit(0))
		stale := cli.runIn(`{"mutation": {"record_id": "`+rec+`", "expected_revision": 1, "patch": {"title": "Wood kiln"}, "update_mask": ["title"]}}`, "record", "update", "-f", "-", "-o", "json")
		Expect(stale).To(gexec.Exit(1))
		e := errorOf(stale)
		a.errorCode = e.Code
		var d map[string]any
		Expect(json.Unmarshal(e.Details[0], &d)).To(Succeed())
		a.errorReason, _ = d["reason"].(string)
		for _, x := range jsonOut(cli.run("area", "list", "-o", "json"))["areas"].([]any) {
			a.names = append(a.names, dig(x, "area", "name").(string))
		}
		got := jsonOut(cli.run("record", "get", rec, "-o", "json"))
		a.title, a.revision = dig(got, "resource", "record", "title").(string), dig(got, "resource", "record", "meta", "revision")

		By("through horizon mcp over its socket")
		session := mcpSession(ctx, viaMCP, "--socket", viaMCP.socket)
		var b observed
		areaRes := toolCall(ctx, session, "create_area", map[string]any{"mutation": map[string]any{"name": "Home"}})
		area2 := dig(areaRes, "result", "resources", 0, "resource", "area", "id").(string)
		recRes := toolCall(ctx, session, "create_record", map[string]any{"mutation": map[string]any{"record": map[string]any{"title": "Kiln", "area_ids": []string{area2}, "interest": map[string]any{}}}})
		rec2 := dig(recRes, "result", "resources", 0, "resource", "record", "id").(string)
		toolCall(ctx, session, "update_record", map[string]any{"mutation": map[string]any{"record_id": rec2, "expected_revision": 1, "patch": map[string]any{"title": "Pottery kiln"}, "update_mask": []string{"title"}}})
		staleRes := toolCall(ctx, session, "update_record", map[string]any{"mutation": map[string]any{"record_id": rec2, "expected_revision": 1, "patch": map[string]any{"title": "Wood kiln"}, "update_mask": []string{"title"}}})
		b.errorCode, _ = staleRes["code"].(string)
		b.errorReason, _ = dig(staleRes, "details", 0, "reason").(string)
		for _, x := range toolCall(ctx, session, "list_areas", map[string]any{})["areas"].([]any) {
			b.names = append(b.names, dig(x, "area", "name").(string))
		}
		got2 := toolCall(ctx, session, "get_resource", map[string]any{"ref": map[string]any{"type": "record", "id": rec2}})
		b.title, b.revision = dig(got2, "resource", "record", "title").(string), dig(got2, "resource", "record", "meta", "revision")

		Expect(b).To(Equal(a))
		Expect(a.errorReason).To(Equal("revision_conflict"))
		Expect(a.title).To(Equal("Pottery kiln"))
	})
})

var _ = Describe("horizon mcp with an address it cannot use", Label(testsupport.DBLabel), func() {
	It("fails as a usage error before serving", func() {
		s := horizon("mcp", "--address", "ftp://example.invalid")
		Eventually(s, "30s").Should(gexec.Exit(2))
		Expect(string(s.Err.Contents())).To(ContainSubstring("address"))
	})
})

// mcpSession runs horizon mcp with args as a child process and connects to
// it as an MCP client.
func mcpSession(ctx context.Context, in instance, args ...string) *mcp.ClientSession {
	GinkgoHelper()
	cmd := exec.Command(binary, append([]string{"mcp"}, args...)...)
	cmd.Env = in.env
	cmd.Stderr = GinkgoWriter
	session, err := mcp.NewClient(&mcp.Implementation{Name: "spec-agent", Version: "0"}, nil).Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(session.Close)
	return session
}

// toolCall calls a tool and returns its structured content, error or not.
func toolCall(ctx context.Context, s *mcp.ClientSession, tool string, args map[string]any) map[string]any {
	GinkgoHelper()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	Expect(err).NotTo(HaveOccurred())
	raw, err := json.Marshal(res.StructuredContent)
	Expect(err).NotTo(HaveOccurred())
	var out map[string]any
	Expect(json.Unmarshal(raw, &out)).To(Succeed())
	return out
}
