package textutil

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Previews are flattened text, so the rules below are intentionally
// conservative: they remove only decoration that can be recognised without a
// full Markdown parser, and never delete content. Callers resolve Discord user
// mentions before flattening so mention tokens arrive as names; unresolvable
// tokens survive because the HTML rule only matches tags that start with a
// letter.

var (
	angleAutolink = regexp.MustCompile(`<(https?://[^>\s]+)>`)
	imageSyntax   = regexp.MustCompile(`!\[([^\]]*)\]\(([^)]*)\)`)
	linkSyntax    = regexp.MustCompile(`\[([^\]]*)\]\(([^)\s]*)[^)]*\)`)
	inlineCode    = regexp.MustCompile("`+([^`]*)`+")
	codeFenceLine = regexp.MustCompile("(?m)^\\s{0,3}(?:`{3,}|~{3,})[^\\n]*$")
	htmlTag       = regexp.MustCompile(`</?[a-zA-Z][^>]*>`)

	headingMarker     = regexp.MustCompile("(?m)^\\s{0,3}#{1,6}\\s+")
	blockquoteMarker  = regexp.MustCompile("(?m)^\\s{0,3}>\\s?")
	unorderedListItem = regexp.MustCompile("(?m)^\\s*[-*+]\\s+")
	orderedListItem   = regexp.MustCompile("(?m)^\\s*\\d+[.)]\\s+")

	bold          = regexp.MustCompile(`\*\*(.+?)\*\*`)
	strikethrough = regexp.MustCompile(`~~(.+?)~~`)
	italic        = regexp.MustCompile(`\*(\S(?:[^*\n]*\S)?)\*`)

	lineWhitespace  = regexp.MustCompile("[ \t]+\n")
	extraBlankLines = regexp.MustCompile(`\n{3,}`)

	// Removed from the end of a preview so it never ends on dangling punctuation.
	previewCutset = " 	.,;:!?-"

	// Marks text that was shortened to fit a limit.
	ellipsis = "..."
)

// PlainText flattens Markdown and Discord message markup for contexts that show
// text instead of rendered HTML, such as card previews and search snippets.
//
// Link destinations become the link label, or the destination itself when the
// label is empty; fences lose their delimiter lines but keep their contents;
// heading, quote, list, code and emphasis markers are removed. Underscore
// emphasis is deliberately left untouched because it cannot be distinguished
// from identifiers such as snake_case without a full parser.
func PlainText(content string) string {
	text := strings.ReplaceAll(content, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	text = angleAutolink.ReplaceAllString(text, "$1")
	// Images must be flattened before links, otherwise the link rule matches the
	// "[label](destination)" part of an image and leaves a stray "!".
	text = imageSyntax.ReplaceAllStringFunc(text, func(match string) string {
		groups := imageSyntax.FindStringSubmatch(match)
		return groups[1]
	})
	text = linkSyntax.ReplaceAllStringFunc(text, func(match string) string {
		groups := linkSyntax.FindStringSubmatch(match)
		if groups[1] != "" {
			return groups[1]
		}
		return groups[2]
	})

	// Fences are matched first so their info string ("```go") is not mistaken for
	// the closing marker of an inline code span.
	text = codeFenceLine.ReplaceAllString(text, "")
	text = inlineCode.ReplaceAllString(text, "$1")
	text = htmlTag.ReplaceAllString(text, "")

	text = headingMarker.ReplaceAllString(text, "")
	text = blockquoteMarker.ReplaceAllString(text, "")
	text = unorderedListItem.ReplaceAllString(text, "")
	text = orderedListItem.ReplaceAllString(text, "")

	text = bold.ReplaceAllString(text, "$1")
	text = strikethrough.ReplaceAllString(text, "$1")
	text = italic.ReplaceAllString(text, "$1")

	text = lineWhitespace.ReplaceAllString(text, "\n")
	text = extraBlankLines.ReplaceAllString(text, "\n\n")

	return strings.TrimSpace(text)
}

// PlainTextPreview flattens content into a single run of text and shortens it
// to roughly maxRunes characters, adding "..." when content was removed. The
// cut never splits a multi-byte character, and it prefers the previous word
// boundary so previews do not end in half a word.
func PlainTextPreview(content string, maxRunes int) string {
	var flattened strings.Builder
	for _, line := range strings.Split(PlainText(content), "\n") {
		if words := strings.Fields(line); len(words) > 0 {
			if flattened.Len() > 0 {
				flattened.WriteByte(' ')
			}
			flattened.WriteString(strings.Join(words, " "))
		}
	}

	return truncate(flattened.String(), maxRunes, previewCutset)
}

// Truncate shortens text so its rune count stays within maxRunes, for contexts
// with a hard character limit such as Discord embed fields and slash-command
// choices. It adds "..." when text was removed, never splits a multi-byte
// character, and prefers the previous word boundary. Content is otherwise left
// as given, unlike PlainTextPreview, because these callers send the result to a
// renderer that still needs the original markup.
func Truncate(content string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	if utf8.RuneCountInString(content) <= maxRunes {
		return content
	}
	if maxRunes <= len(ellipsis) {
		// No room for both text and an ellipsis; keep what fits.
		return string([]rune(content)[:maxRunes])
	}

	return truncate(content, maxRunes-len(ellipsis), " \t")
}

// Cut returns the first maxRunes characters of content and nothing else, never
// splitting a multi-byte character. Use Truncate when the reader should see that
// text was removed; use Cut when the caller appends its own note.
func Cut(content string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}

	runes := []rune(content)
	if len(runes) <= maxRunes {
		return content
	}
	return string(runes[:maxRunes])
}

// truncate keeps at most maxRunes runes of content visible and marks the removal
// with an ellipsis, so the result can be up to three runes longer than maxRunes.
// Runes listed in cutset are dropped from the end so the visible text does not
// stop on decoration left behind by the cut.
func truncate(content string, maxRunes int, cutset string) string {
	if maxRunes <= 0 {
		return ""
	}

	runes := []rune(content)
	if len(runes) <= maxRunes {
		return content
	}

	cut := runes[:maxRunes]
	if !unicode.IsSpace(runes[maxRunes]) {
		if boundary := lastRuneIndex(cut, unicode.IsSpace); boundary > 0 {
			cut = cut[:boundary]
		}
	}

	return strings.TrimRight(string(cut), cutset) + ellipsis
}

// lastRuneIndex returns the index of the final rune satisfying pred, or -1.
func lastRuneIndex(runes []rune, pred func(rune) bool) int {
	for i := len(runes) - 1; i >= 0; i-- {
		if pred(runes[i]) {
			return i
		}
	}
	return -1
}
