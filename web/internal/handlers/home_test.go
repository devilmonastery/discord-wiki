package handlers

import (
	"strings"
	"testing"
)

func TestPreviewFromPrefersResolvedDisplayText(t *testing.T) {
	source := "<@263527850311680001> saved a few links"
	displayed := "@Elias saved a few links"

	got := previewFrom(displayed, source)

	if got != displayed {
		t.Fatalf("previewFrom() = %q, want the resolved display text %q", got, displayed)
	}
	if strings.Contains(got, "<@") {
		t.Fatalf("preview %q still contains an unresolved mention token", got)
	}
}

func TestPreviewFromFallsBackToStoredSource(t *testing.T) {
	got := previewFrom("", "plain stored body")

	if got != "plain stored body" {
		t.Fatalf("previewFrom() = %q, want the stored source content", got)
	}
}

func TestPreviewFromFlattensMarkdownForCardDisplay(t *testing.T) {
	got := previewFrom("", "## Deployment\n\n- **green** build\n- see [the runbook](https://example.com/rb)")

	want := "Deployment green build see the runbook"
	if got != want {
		t.Fatalf("previewFrom() = %q, want flattened text %q", got, want)
	}
	if strings.ContainsAny(got, "#*[]") {
		t.Fatalf("preview %q still contains markdown markup", got)
	}
}

func TestPreviewFromTruncatesLongContent(t *testing.T) {
	long := strings.Repeat("word ", 200)

	got := previewFrom("", long)

	if !strings.HasSuffix(got, "...") {
		t.Fatalf("preview %q is not truncated with an ellipsis", got)
	}
	if len([]rune(got)) > previewRunes+3 {
		t.Fatalf("preview has %d runes, want at most %d including the ellipsis", len([]rune(got)), previewRunes+3)
	}
}
