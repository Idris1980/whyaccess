// Package testdata är det påhittade företaget, som också visas när man väljer
// att prova programmet utan att logga in.
package testdata

import _ "embed"

// Exempelbolaget är en ögonblicksbild av Exempelbolaget AB.
//
//go:embed exempelbolaget.json
var Exempelbolaget []byte
