package main

import (
	"fmt"

	"github.com/tswierszcz/shelfmark/backend/internal/catalog"
)

func newCatalogQueue(store *catalog.Store, mode string) (*catalog.Queue, error) {
	switch mode {
	case "organization":
		// No external clients are even constructed in this mode.
		return catalog.NewOrganizationQueue(store, 5), nil
	case "legacy":
		client, err := catalog.NewOpenRouterClient()
		if err != nil {
			return nil, err
		}
		return catalog.NewQueue(store, []catalog.RepoFinder{catalog.NewDepsDevClient(), client}, catalog.NewGitHubClient(), client, 5), nil
	default:
		return nil, fmt.Errorf("CLASSIFICATION_MODE must be legacy or organization")
	}
}
