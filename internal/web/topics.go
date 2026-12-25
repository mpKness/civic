package web

import (
	"strings"

	"github.com/mpKness/civic/internal/topic"
)

// topicFor returns a document's topic key and label (see package topic).
func topicFor(department, title string) (key, label string) {
	return topic.For(department, title)
}

// topicJSON is a topic tag.
type topicJSON struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

func topicOf(department, title string) *topicJSON {
	k, l := topicFor(department, title)
	if k == "" {
		return nil
	}
	return &topicJSON{Key: k, Label: l}
}

// topicLabels maps every topic key to its label, in rule order.
func topicLabels() []topicJSON {
	out := []topicJSON{}
	for _, t := range topic.All() {
		out = append(out, topicJSON{Key: t.Key, Label: t.Label})
	}
	return out
}

// emergencyTitle reports whether a title is marked as an emergency (Portland
// prefixes emergency ordinances with "*"), and returns it without the mark.
func emergencyTitle(docType, title string) (bool, string) {
	t := strings.TrimSpace(title)
	marked := strings.HasPrefix(t, "*")
	t = strings.TrimSpace(strings.TrimLeft(t, "*"))
	return marked || strings.Contains(strings.ToLower(docType), "emergency"), t
}
