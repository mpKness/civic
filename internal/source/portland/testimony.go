package portland

import (
	"github.com/mpKness/civic/internal/model"
	"github.com/mpKness/civic/internal/source"
)

// ParseTestimony parses a document's written-testimony page.
// Implemented in a later step; for now the page is stored but not parsed.
func ParseTestimony(rec model.SourceRecord, body []byte) (*source.Result, error) {
	return &source.Result{}, nil
}
