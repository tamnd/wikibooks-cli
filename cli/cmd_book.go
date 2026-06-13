package cli

import (
	"github.com/spf13/cobra"
)

func (a *App) bookCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "book <title>",
		Short: "Show a Wikibooks page",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a.progressf("fetching %q...", args[0])
			book, err := a.client.Book(cmd.Context(), args[0])
			if err != nil {
				return mapFetchErr(err)
			}
			return a.render(book)
		},
	}
}
