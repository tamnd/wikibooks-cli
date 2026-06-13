package cli

import (
	"github.com/spf13/cobra"
)

func (a *App) randomCmd() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "random",
		Short: "Show random Wikibooks pages",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a.progressf("fetching %d random pages...", limit)
			pages, err := a.client.Random(cmd.Context(), limit)
			if err != nil {
				return mapFetchErr(err)
			}
			return a.renderOrEmpty(pages, len(pages))
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 5, "number of random pages to return")
	return cmd
}
