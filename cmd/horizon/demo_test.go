package main_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("The demo commands", Label(testsupport.DBLabel), func() {
	It("seed the demo, rerun as a no-op, and refuse to reset a database not named for it", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		in.serve()
		Expect(in.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))

		first := jsonOut(in.run("demo", "seed"))
		Expect(first["created"]).NotTo(BeEmpty())
		Expect(first["diverged"]).To(BeEmpty())
		again := jsonOut(in.run("demo", "seed"))
		Expect(again["created"]).To(BeEmpty())
		Expect(again["already_present"]).To(HaveLen(len(first["created"].([]any))))

		refused := in.run("admin", "demo-reset", "--database-url", in.url)
		Expect(refused).To(gexec.Exit(2))
		Expect(errorOf(refused).Message).To(ContainSubstring("_demo"))
		Expect(jsonOut(in.run("record", "list", "-o", "json"))["records"]).NotTo(BeEmpty(), "nothing was reset")
	})
})
