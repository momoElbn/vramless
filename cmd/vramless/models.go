package main

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/momoElbn/vramless/internal/catalog"
)

// catalogLoader returns the model catalog; models.Load in the binary.
type catalogLoader func() (*catalog.Catalog, error)

func newModelsCmd(load catalogLoader) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "models",
		Short: "Work with the model catalog",
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(newModelsListCmd(load))
	return cmd
}

func newModelsListCmd(load catalogLoader) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the models in the catalog",
		Long: `List the models in the catalog.

STATUS is stable once a model has passed the evals, otherwise candidate.
PROFILE is the hardware profile it runs on. ENABLED is yes once the model's
weights revision and engine image are both pinned, so it can be deployed.
FALLBACK is the Bedrock model used while the GPU is cold, or "-" for none.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := load()
			if err != nil {
				return err
			}
			return writeModels(cmd.OutOrStdout(), c)
		},
	}
}

func writeModels(w io.Writer, c *catalog.Catalog) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSTATUS\tPROFILE\tENABLED\tFALLBACK")
	for _, m := range c.Models {
		enabled := "no"
		if m.Enabled() {
			enabled = "yes"
		}
		fallback := m.FallbackName()
		if fallback == "" {
			fallback = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", m.ID, m.Status, m.GPUProfile, enabled, fallback)
	}
	return tw.Flush()
}
