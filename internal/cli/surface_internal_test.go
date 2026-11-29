package cli

import (
	"bytes"
	"os"
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/spf13/pflag"

	"github.com/steading-ai/horizon/gen/horizon/v1/horizonv1surface"
)

var _ = Describe("The generated commands beside the root's own flags", func() {
	It("never shadow a root flag, because buf.gen.yaml reserves every one", func() {
		raw, err := os.ReadFile("../../buf.gen.yaml")
		Expect(err).NotTo(HaveOccurred())
		m := regexp.MustCompile(`reserved_flags=([a-z:-]+)`).FindSubmatch(raw)
		Expect(m).NotTo(BeNil(), "buf.gen.yaml passes reserved_flags to the surface plugin")
		reserved := strings.Split(string(m[1]), ":")

		root := newRoot(&app{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}})
		root.InitDefaultHelpFlag()
		var persistent []string
		root.PersistentFlags().VisitAll(func(f *pflag.Flag) { persistent = append(persistent, f.Name) })
		root.Flags().VisitAll(func(f *pflag.Flag) { persistent = append(persistent, f.Name) })
		for _, name := range persistent {
			Expect(reserved).To(ContainElement(name), "--%s is the root's own flag", name)
		}

		for _, c := range horizonv1surface.HorizonServiceCommands {
			for _, f := range c.Flags {
				Expect(persistent).NotTo(ContainElement(f.Name), c.Path)
				Expect(f.Name).NotTo(Equal(fileFlag), c.Path)
			}
		}
	})
})
