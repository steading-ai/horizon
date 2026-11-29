package main_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gexec"

	"github.com/steading-ai/horizon/internal/testsupport"
)

var _ = Describe("The roadmap commands", Label(testsupport.DBLabel), func() {
	It("place, show, and unplace, with the fallback visible", func(ctx SpecContext) {
		in := newInstance(pg.DatabaseURL(ctx))
		in.serve()
		Expect(in.run("admin", "bootstrap", "--name", "Spec person")).To(gexec.Exit(0))
		area := dig(jsonOut(in.run("area", "create", "--name", "Home", "-o", "json")), "result", "resources", 0, "resource", "area", "id").(string)
		goal := dig(jsonOut(in.runIn(`{"mutation": {"record": {"title": "Goal", "area_ids": ["`+area+`"], "outcome": {"desired_condition": "x"}}}}`, "record", "create", "-f", "-", "-o", "json")),
			"result", "resources", 0, "resource", "record", "id").(string)

		Expect(in.runIn(`{"mutation": {"scope": {"global": {}}, "create_if_absent": {}, "horizon": "Later"}}`, "roadmap", "place", goal, "-f", "-", "-o", "json")).To(gexec.Exit(0))
		fallback := jsonOut(in.run("roadmap", "show", "--area", area, "-o", "json"))
		Expect(dig(fallback, "entries", 0, "source")).To(Equal("global_fallback"))

		placed := jsonOut(in.runIn(`{"mutation": {"scope": {"area_id": "`+area+`"}, "create_if_absent": {}, "horizon": "Now"}}`, "roadmap", "place", goal, "-f", "-", "-o", "json"))
		id := dig(placed, "result", "resources", 0, "resource", "placement", "id").(string)
		Expect(dig(jsonOut(in.run("roadmap", "show", "--area", area, "-o", "json")), "entries", 0, "placement", "horizon")).To(Equal("Now"))

		Expect(in.run("roadmap", "unplace", id, "--expected-revision", "1", "-o", "json")).To(gexec.Exit(0))
		Expect(dig(jsonOut(in.run("roadmap", "show", "--area", area, "-o", "json")), "entries", 0, "source")).To(Equal("global_fallback"))
	})
})
