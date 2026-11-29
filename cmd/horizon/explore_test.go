package main_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("The search, traverse, and context commands", Label(testsupport.DBLabel), func() {
	It("find, walk, and assemble what was recorded", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		in.serve()
		Expect(in.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))
		a := dig(jsonOut(in.runIn(`{"mutation": {"record": {"title": "Loom", "inquiry": {"question": "Which loom suits weaving at home?"}}}}`, "record", "create", "-f", "-", "-o", "json")),
			"result", "resources", 0, "resource", "record", "id").(string)
		b := dig(jsonOut(in.runIn(`{"mutation": {"record": {"title": "Yarn", "interest": {}}}}`, "record", "create", "-f", "-", "-o", "json")),
			"result", "resources", 0, "resource", "record", "id").(string)
		Expect(in.runIn(`{"mutation": {"relation": {"kind": "relates_to", "source": {"type": "record", "id": "`+a+`"}, "target": {"type": "record", "id": "`+b+`"}}}}`, "relation", "create", "-f", "-", "-o", "json")).To(gexec.Exit(0))

		found := jsonOut(in.run("search", "weaving", "-o", "json"))
		Expect(dig(found, "hits", 0, "resource", "id")).To(Equal(a))
		Expect(dig(found, "hits", 0, "matches", 0, "field")).To(Equal("inquiry.question"))

		walked := jsonOut(in.runIn(`{"start": [{"type": "record", "id": "`+a+`"}]}`, "traverse", "-f", "-", "-o", "json"))
		Expect(walked["nodes"]).To(HaveLen(2))

		assembled := jsonOut(in.run("context", "--sections", "inquiries", "-o", "json"))
		Expect(dig(assembled, "sections", 0, "items", 0, "resource", "record", "id")).To(Equal(a))

		tooDeep := in.runIn(`{"start": [{"type": "record", "id": "`+a+`"}], "max_depth": 99}`, "traverse", "-f", "-", "-o", "json")
		Expect(tooDeep).To(gexec.Exit(1))
		Expect(string(tooDeep.Err.Contents())).To(ContainSubstring("resource_exhausted"))
	})
})
