package acceptance_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("AC01 Run a complete local instance", Label(testsupport.DBLabel), func() {
	It("serves the CLI and MCP the same persisted identities, revisions, and content, before and after a restart", func(ctx SpecContext) {
		d := deploy(ctx)
		host := d.host()
		agent := d.mcpAgent(ctx, "acceptance-agent", "")

		By("reading the instance through the CLI and through MCP")
		caps := host.json("", "capabilities")
		instance := dig(caps, "instance_id")
		Expect(instance).To(HaveLen(26))
		Expect(dig(ok(ctx, agent, "get_capabilities", map[string]any{}), "instance_id")).To(Equal(instance))
		Expect(dig(caps, "demo_content")).To(BeNil(), "a fresh instance holds no demo content")

		By("finding it clearly empty until something is added")
		Expect(dig(host.json("", "record", "list"), "records")).To(BeNil())

		By("loading the demo explicitly, beside a real record it leaves alone, and again without duplicating anything")
		real := created(host.json("", "interest", "create", "--title", "Our own interest"), "record")
		first := host.json("", "demo", "seed")
		mine := dig(host.json("", "record", "get", real), "resource", "record")
		Expect(dig(mine, "title")).To(Equal("Our own interest"))
		Expect(dig(mine, "meta", "revision")).To(Equal("1"))
		Expect(first["created"]).NotTo(BeEmpty())
		head := dig(host.json("", "changes", "head"), "cursor")
		again := host.json("", "demo", "seed")
		Expect(again["created"]).To(BeEmpty())
		Expect(dig(host.json("", "changes", "head"), "cursor")).To(Equal(head), "a rerun makes no ChangeSet")
		Expect(dig(host.json("", "capabilities"), "demo_content")).To(BeTrue())

		By("creating a record, and reading it the same through both clients")
		id := created(host.json("", "interest", "create", "--title", "A record made on this instance"), "record")
		viaCLI := dig(host.json("", "record", "get", id), "resource", "record")
		viaMCP := dig(ok(ctx, agent, "get_resource", map[string]any{"ref": map[string]any{"type": "record", "id": id}}), "resource", "record")
		Expect(sameMessage(viaMCP, viaCLI, &horizonv1.Record{})).To(BeTrue(), "the same record through both clients")
		Expect(dig(viaMCP, "meta", "revision")).To(BeNumerically("==", 1), "MCP writes an integer as a number")
		Expect(dig(viaCLI, "meta", "revision")).To(Equal("1"))

		By("restarting the service, and reading everything again")
		d.restart()
		agent = d.mcpAgent(ctx, "acceptance-agent", "")
		Expect(dig(host.json("", "capabilities"), "instance_id")).To(Equal(instance))
		Expect(dig(host.json("", "record", "get", id), "resource", "record")).To(Equal(viaCLI))
		Expect(sameMessage(dig(ok(ctx, agent, "get_resource", map[string]any{"ref": map[string]any{"type": "record", "id": id}}), "resource", "record"), viaCLI, &horizonv1.Record{})).To(BeTrue())
		Expect(host.json("", "demo", "seed")["created"]).To(BeEmpty(), "the demo is still whole")
		Expect(dig(host.json("", "changes", "head"), "cursor")).NotTo(Equal(head), "the record's ChangeSet is still there")
	})
})
