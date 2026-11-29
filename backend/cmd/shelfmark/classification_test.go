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
}
