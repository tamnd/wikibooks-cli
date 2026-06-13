package cli

import (
	"github.com/spf13/cobra"
)

func (a *App) listCmd() *cobra.Command {
	var (
		category string
		limit    int
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List Wikibooks pages by category",
		RunE: func(cmd *cobra.Command, _ []string) error {
			a.progressf("listing category %q...", category)
			pages, err := a.client.List(cmd.Context(), category, limit)
			if err != nil {
				return mapFetchErr(err)
			}
			return a.renderOrEmpty(pages, len(pages))
		},
	}
	cmd.Flags().StringVar(&category, "category", "Featured books", "category name to list (without 'Category:' prefix)")
	cmd.Flags().IntVar(&limit, "limit", 20, "number of pages to return")
	return cmd
}
