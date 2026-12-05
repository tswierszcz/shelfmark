package main

import (
	"context"
	"testing"
)

func TestClassificationConfiguration(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "")
	queue, err := newCatalogQueue(nil, "organization")
	if err != nil {
		t.Fatalf("organization requires no external key: %v", err)
	}
	if err := queue.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := newCatalogQueue(nil, "legacy"); err == nil {
		t.Fatal("legacy accepted missing key")
	}
	if _, err := newCatalogQueue(nil, "typo"); err == nil {
		t.Fatal("accepted invalid mode")
	}
	if _, err := newCatalogQueue(nil, "automatic"); err == nil {
		t.Fatal("automatic accepted missing external key")
	}
	t.Setenv("OPENROUTER_API_KEY", "test-key")
	automatic, err := newCatalogQueue(nil, "automatic")
	if err != nil {
		t.Fatal(err)
	}
	if err := automatic.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"organization", "automatic"} {
		if !supportsIntegrations(mode) {
			t.Fatalf("integration rejected mode %s", mode)
		}
	}
	if supportsIntegrations("legacy") || supportsIntegrations("typo") {
		t.Fatal("integration accepted unsupported mode")
	}
}
