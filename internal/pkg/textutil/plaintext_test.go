package textutil

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPlainTextFlattensMarkupWithoutLosingContent(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "bold and italic markers",
			input: "**Ship it** after *review*",
			want:  "Ship it after review",
		},
		{
			name:  "strikethrough",
			input: "~~deprecated~~ current",
			want:  "deprecated current",
		},
		{
			name:  "heading and blockquote markers",
			input: "## Status\n> all green",
			want:  "Status\nall green",
		},
		{
			name:  "bullet and ordered list markers",
			input: "- first\n* second\n1. third\n4) fourth",
			want:  "first\nsecond\nthird\nfourth",
		},
		{
			name:  "inline code keeps its text",
			input: "run `make test` now",
			want:  "run make test now",
		},
		{
			name:  "fenced code loses only its delimiters",
			input: "```go\nfunc main() {}\n```",
			want:  "func main() {}",
		},
		{
			name:  "links keep labels and bare destinations",
			input: "see [the runbook](https://example.com/rb) or [https://example.com/bare](https://example.com/bare)",
			want:  "see the runbook or https://example.com/bare",
		},
		{
			name:  "angle autolinks keep destinations",
			input: "docs at <https://example.com/docs>",
			want:  "docs at https://example.com/docs",
		},
		{
			name:  "images keep alt text",
			input: "chart: ![latency graph](https://example.com/g.png) end",
			want:  "chart: latency graph end",
		},
		{
			name:  "html tags are removed",
			input: "before <em>shout</em> after",
			want:  "before shout after",
		},
		{
			name:  "unresolved discord tokens survive",
			input: "ping <@263527850311680001> in <#123456789012345678>",
			want:  "ping <@263527850311680001> in <#123456789012345678>",
		},
		{
			name:  "underscores are preserved for identifiers",
			input: "the _snake_case_field_ stays intact",
			want:  "the _snake_case_field_ stays intact",
		},
		{
			name:  "multiplication is not treated as emphasis",
			input: "area is 2 * 3 * 4",
			want:  "area is 2 * 3 * 4",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := PlainText(test.input); got != test.want {
				t.Fatalf("PlainText(%q) = %q, want %q", test.input, got, test.want)
			}
		})
	}
}

func TestPlainTextCollapsesBlankLines(t *testing.T) {
	got := PlainText("first\n\n\n\nsecond   \nthird")
	want := "first\n\nsecond\nthird"

	if got != want {
		t.Fatalf("PlainText() = %q, want %q", got, want)
	}
}

func TestPlainTextPreviewJoinsLinesAndTruncates(t *testing.T) {
	content := "# Title\n\nfirst paragraph\ncontinues here"

	got := PlainTextPreview(content, 200)
	want := "Title first paragraph continues here"
	if got != want {
		t.Fatalf("PlainTextPreview() = %q, want %q", got, want)
	}
}

func TestPlainTextPreviewTruncatesWithoutSplittingCharacters(t *testing.T) {
	content := "👋 hi everyone! My name is Thiara Ortiz. I am an SRE manager at Netflix."

	got := PlainTextPreview(content, 12)

	if !strings.HasSuffix(got, "...") {
		t.Fatalf("truncated preview %q does not end with an ellipsis", got)
	}
	if !utf8.ValidString(got) {
		t.Fatalf("truncated preview %q splits a multi-byte character", got)
	}
	if strings.ContainsRune(got, utf8.RuneError) {
		t.Fatalf("preview %q contains a replacement character", got)
	}
	if count := utf8.RuneCountInString(got); count > 12+3 {
		t.Fatalf("preview %q has %d runes, want at most 15 including the ellipsis", got, count)
	}
}

func TestPlainTextPreviewEndsOnAWordBoundary(t *testing.T) {
	got := PlainTextPreview("one two three four five", 9)

	if got != "one two..." {
		t.Fatalf("PlainTextPreview() = %q, want %q", got, "one two...")
	}
}

func TestPlainTextPreviewDoesNotLeaveDanglingPunctuation(t *testing.T) {
	got := PlainTextPreview("alpha, beta, gamma delta", 7)

	if got != "alpha..." {
		t.Fatalf("PlainTextPreview() = %q, want %q", got, "alpha...")
	}
}

func TestPlainTextPreviewKeepsShortContentIntact(t *testing.T) {
	const content = "Look at this as a venn diagram of lazy, cheap, and spiteful"

	if got := PlainTextPreview(content, 200); got != content {
		t.Fatalf("PlainTextPreview() = %q, want the original content", got)
	}
}

func TestPlainTextPreviewRejectsNonPositiveLimits(t *testing.T) {
	if got := PlainTextPreview("some content", 0); got != "" {
		t.Fatalf("PlainTextPreview(limit 0) = %q, want empty", got)
	}
}

func TestTruncateKeepsContentWithinTheLimit(t *testing.T) {
	const content = "one two three four five six seven eight nine ten"

	got := Truncate(content, 20)

	if count := utf8.RuneCountInString(got); count > 20 {
		t.Errorf("Truncate(_, 20) = %q with %d runes, want at most 20", got, count)
	}
	if !strings.HasSuffix(got, "...") {
		t.Errorf("Truncate(_, 20) = %q, want it to end with an ellipsis because text was removed", got)
	}
	if got == content {
		t.Errorf("Truncate(_, 20) returned the unchanged content, want a shortened preview")
	}
}

func TestTruncateKeepsShortContentIntact(t *testing.T) {
	const content = "short note"

	if got := Truncate(content, 100); got != content {
		t.Errorf("Truncate() = %q, want the unchanged content %q", got, content)
	}
}

func TestTruncateNeverSplitsMultiByteCharacters(t *testing.T) {
	// Each emoji is wider than one byte, so a byte-based cut corrupts the string.
	const content = "👋 hello 👋 world 👋 goodbye 👋 forever"

	got := Truncate(content, 14)

	if !utf8.ValidString(got) {
		t.Errorf("Truncate(_, 14) = %q is not valid UTF-8", got)
	}
	if strings.ContainsRune(got, utf8.RuneError) {
		t.Errorf("Truncate(_, 14) = %q contains a replacement character", got)
	}
}

func TestTruncatePrefersAWordBoundary(t *testing.T) {
	got := Truncate("alpha bravo charlie delta", 12)

	if got != "alpha..." {
		t.Errorf("Truncate() = %q, want %q rather than a cut inside a word", got, "alpha...")
	}
}

func TestTruncateKeepsMarkupForRenderers(t *testing.T) {
	// Discord renders embed markdown itself, so truncation must not strip it.
	const content = "**bold** heading and a [link](https://example.com/page) that is long enough to need cutting"

	if got := Truncate(content, 200); got != content {
		t.Errorf("Truncate(_, 200) = %q, want the unchanged content", got)
	}

	shortened := Truncate("**bold** heading text that goes on", 12)
	if !strings.HasPrefix(shortened, "**bold**") {
		t.Errorf("Truncate(_, 12) = %q, want it to keep the emphasis markers of the original text", shortened)
	}
}

func TestTruncateRejectsNonPositiveLimits(t *testing.T) {
	if got := Truncate("some content", 0); got != "" {
		t.Errorf("Truncate(limit 0) = %q, want empty", got)
	}
}

func TestCutKeepsCharactersWholeAndContentUnmarked(t *testing.T) {
	if got := Cut("👋 héllo world", 20); got != "👋 héllo world" {
		t.Errorf("Cut() = %q, want the unchanged content because it fits", got)
	}

	got := Cut("👋 héllo world", 4)
	if want := "👋 hé"; got != want {
		t.Errorf("Cut(_, 4) = %q, want %q with no ellipsis added", got, want)
	}
	if !utf8.ValidString(got) {
		t.Errorf("Cut(_, 4) = %q is not valid UTF-8", got)
	}

	if got := Cut("some content", 0); got != "" {
		t.Errorf("Cut(limit 0) = %q, want empty", got)
	}
}
