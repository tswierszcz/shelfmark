package catalog

import "io"

// ParseProjectSBOM is the compatibility adapter for callers needing only a
// direct/not-direct flag. New imports use ParseProjectInventory to retain the
// explicit unknown role. Unknown must never be promoted to direct.
func ParseProjectSBOM(r io.Reader) ([]NewLibrary, map[string]bool, []SkippedRow, error) {
	inventory, err := ParseProjectInventory(r)
	if err != nil {
		return nil, nil, nil, err
	}
	direct := make(map[string]bool, len(inventory.Roles))
	for purl, role := range inventory.Roles {
		direct[purl] = role == "direct"
	}
	return inventory.Libraries, direct, inventory.Skipped, nil
}
