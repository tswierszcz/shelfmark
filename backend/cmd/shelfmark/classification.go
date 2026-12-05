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
	case "legacy", "automatic":
		client, err := catalog.NewOpenRouterClient()
		if err != nil {
			return nil, err
		}
		finders := []catalog.RepoFinder{catalog.NewDepsDevClient(), client}
		if mode == "automatic" {
			return catalog.NewAutomaticQueue(store, finders, catalog.NewGitHubClient(), client, 5), nil
		}
		return catalog.NewQueue(store, finders, catalog.NewGitHubClient(), client, 5), nil
	default:
		return nil, fmt.Errorf("CLASSIFICATION_MODE must be legacy, organization or automatic")
	}
}

func supportsIntegrations(mode string) bool {
	return mode == "organization" || mode == "automatic"
}
