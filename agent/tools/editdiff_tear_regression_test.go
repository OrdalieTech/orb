package tools

import (
	"strings"
	"testing"
)

// Regression: fuzzy matching on a document whose last line is whitespace-only without a trailing
// newline must not fail with a line-count mismatch in widenReplacementsToLines.
func TestApplyEditsFuzzyWithWhitespaceOnlyFinalLine(t *testing.T) {
	doc := "line1   \n\u201chello\u201d \u2014 world\n   "
	res, err := ApplyEditsToNormalizedContent(doc, []Edit{
		{OldText: "\u201chello\u201d \u2014 world  ", NewText: "edited_0\nadded"},
	}, "test.txt")
	if err != nil {
		t.Fatalf("unexpected error on whitespace-only final line: %v", err)
	}
	if !strings.Contains(res.NewContent, "edited_0\nadded") {
		t.Fatalf("expected edit applied, got %q", res.NewContent)
	}
}

// Regression: duplicate whitespace-only oldText must be rejected as ambiguous rather than
// silently modifying only the first occurrence.
func TestApplyEditsRejectsDuplicateWhitespaceOnlyOldText(t *testing.T) {
	_, err := ApplyEditsToNormalizedContent("   \n   ", []Edit{
		{OldText: "   ", NewText: "X"},
	}, "test.txt")
	if err == nil || !strings.Contains(err.Error(), "Found 2 occurrences") {
		t.Fatalf("expected duplicate occurrence error, got: %v", err)
	}
}
