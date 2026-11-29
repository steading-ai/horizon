package cli

import (
	"encoding/json"

	"github.com/spf13/cobra"

	"github.com/steading-ai/horizon/fixtures"
	horizonv1 "github.com/steading-ai/horizon/gen/horizon/v1"
	"github.com/steading-ai/horizon/internal/client"
)

func newDemoCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "demo",
		Short: "Commands for the fictional demo",
		Args:  noArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "seed",
		Short: "Seed the fictional demo through the API, and print what it did as JSON",
		Long: `Seed the fictional demo the binary embeds into the instance, through
the API as any client would, in atomic ChangeSets. A rerun creates only what
is missing. It prints {"created": [...], "already_present": [...],
"diverged": [...]}, naming each demo resource by its alias; a diverged one
was changed since it was seeded and is left as it is. Nothing without a demo
key is touched.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := settings(cmd)
			if err != nil {
				return err
			}
			cl, err := client.New(s, client.Identity{Kind: horizonv1.ClientKind_CLIENT_KIND_SEED, Label: "horizon demo seed"})
			if err != nil {
				return usageError{err}
			}
			f, err := fixtures.Demo()
			if err != nil {
				return err
			}
			sum, err := fixtures.Seed(cmd.Context(), f, cl.Service)
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(sum)
		},
	})
	return cmd
}
