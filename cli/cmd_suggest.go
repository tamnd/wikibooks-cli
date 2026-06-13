package cli

import (
	"github.com/spf13/cobra"
)

func (a *App) suggestCmd() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use:   "suggest <prefix>",
		Short: "Autocomplete suggestions for a search prefix",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a.progressf("suggesting for %q...", args[0])
			results, err := a.client.Suggest(cmd.Context(), args[0], limit)
			if err != nil {
				return mapFetchErr(err)
			}
			return a.renderOrEmpty(results, len(results))
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 10, "number of suggestions to return")
	return cmd
}
