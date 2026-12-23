package eventplaza

import (
	_ "embed"
	jsonv2 "encoding/json/v2"
	"fmt"
)

//go:embed data/bazaar.json
var defaultBazaarData []byte

// LoadDefaultBazaarCatalog loads the default embedded traveling merchant bazaar catalog.
func LoadDefaultBazaarCatalog() ([]BazaarItem, error) {
	var items []BazaarItem
	if err := jsonv2.Unmarshal(defaultBazaarData, &items, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("failed to parse bazaar catalog: %w", err)
	}
	return items, nil
}
