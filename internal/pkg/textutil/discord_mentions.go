package textutil

import (
	"fmt"
	"html/template"
	"regexp"
	"strings"
)

// userMentionPattern matches Discord's stored user mention tokens: <@snowflake>
// and <@!snowflake>. Role (<@&snowflake>) and channel mentions are not matched.
var userMentionPattern = regexp.MustCompile(`<@!?([0-9]+)>`)

// ExtractUserMentionIDs returns unique Discord user IDs mentioned in content,
// preserving the order in which they first appear. Mentions in inline or fenced
// code are not included because they are literal text in rendered messages.
func ExtractUserMentionIDs(content string) []string {
	var ids []string
	seen := make(map[string]struct{})

	mapTextOutsideCode(content, func(segment string) string {
		for _, match := range userMentionPattern.FindAllStringSubmatch(segment, -1) {
			if len(match) != 2 {
				continue
			}

			if _, exists := seen[match[1]]; exists {
				continue
			}

			seen[match[1]] = struct{}{}
			ids = append(ids, match[1])
		}
		return segment
	})

	return ids
}

// ReplaceUserMentions resolves user mention tokens to an "@" prefix followed by
// the user's current display name, matching how clients show mentions in plain
// text. Mentions with no known name are left unchanged so callers never lose
// information.
func ReplaceUserMentions(content string, names map[string]string) string {
	if content == "" || len(names) == 0 {
		return content
	}

	return mapTextOutsideCode(content, func(segment string) string {
		return userMentionPattern.ReplaceAllStringFunc(segment, func(mention string) string {
			match := userMentionPattern.FindStringSubmatch(mention)
			if len(match) != 2 {
				return mention
			}

			name := names[match[1]]
			if name == "" {
				return mention
			}
			return "@" + name
		})
	})
}

// RenderUserMentions returns content with known user mentions represented as
// inline links to their Discord profiles. The result is intended for the web
// Markdown renderer, which performs final HTML sanitization.
func RenderUserMentions(content string, names map[string]string) string {
	if content == "" || len(names) == 0 {
		return content
	}

	return mapTextOutsideCode(content, func(segment string) string {
		return userMentionPattern.ReplaceAllStringFunc(segment, func(mention string) string {
			match := userMentionPattern.FindStringSubmatch(mention)
			if len(match) != 2 {
				return mention
			}

			name := names[match[1]]
			if name == "" {
				return mention
			}

			return fmt.Sprintf(
				`<a href="https://discord.com/users/%s"><strong>%s</strong></a>`,
				match[1],
				template.HTMLEscapeString("@"+name),
			)
		})
	})
}

// mapTextOutsideCode invokes transform for each contiguous non-code section and
// copies inline and fenced code unchanged. This preserves literal mention tokens
// in examples and other code samples.
func mapTextOutsideCode(content string, transform func(string) string) string {
	var output strings.Builder
	var text strings.Builder

	flush := func() {
		if text.Len() > 0 {
			output.WriteString(transform(text.String()))
			text.Reset()
		}
	}

	for i := 0; i < len(content); {
		if isLineStart(content, i) {
			if end, ok := fencedCodeBlockEnd(content, i); ok {
				flush()
				output.WriteString(content[i:end])
				i = end
				continue
			}
		}

		if content[i] == '`' {
			if end, ok := inlineCodeEnd(content, i); ok {
				flush()
				output.WriteString(content[i:end])
				i = end
				continue
			}
		}

		text.WriteByte(content[i])
		i++
	}

	flush()
	return output.String()
}

func isLineStart(content string, index int) bool {
	return index == 0 || content[index-1] == '\n'
}

func countRun(content string, start int, character byte) int {
	end := start
	for end < len(content) && content[end] == character {
		end++
	}
	return end - start
}

func skipLine(content string, start int) int {
	newline := strings.IndexByte(content[start:], '\n')
	if newline < 0 {
		return len(content)
	}
	return start + newline + 1
}

func fencedCodeBlockEnd(content string, lineStart int) (int, bool) {
	indicatorStart := lineStart
	for indicatorStart < len(content) && isCodeFenceIndentation(content[indicatorStart]) {
		indicatorStart++
	}
	if indicatorStart >= len(content) || indicatorStart-lineStart > 3 {
		return 0, false
	}

	marker := content[indicatorStart]
	if marker != '`' && marker != '~' {
		return 0, false
	}

	fenceLength := countRun(content, indicatorStart, marker)
	if fenceLength < 3 {
		return 0, false
	}

	// An unterminated fenced block extends to the end of its containing content.
	end := skipLine(content, lineStart)
	for end < len(content) {
		if isClosingFenceLine(content[end:], marker, fenceLength) {
			return skipLine(content, end), true
		}
		end = skipLine(content, end)
	}
	return len(content), true
}

func isCodeFenceIndentation(character byte) bool {
	return character == ' ' || character == '\t'
}

func isClosingFenceLine(line string, marker byte, fenceLength int) bool {
	i := 0
	for i < len(line) && isCodeFenceIndentation(line[i]) {
		i++
	}
	if i > 3 || i >= len(line) || line[i] != marker {
		return false
	}

	markerStart := i
	i += countRun(line, markerStart, marker)
	if i-markerStart < fenceLength {
		return false
	}

	for i < len(line) && (line[i] == ' ' || line[i] == '\n' || line[i] == '\t') {
		i++
	}
	return true
}

func inlineCodeEnd(content string, start int) (int, bool) {
	if start >= len(content) || content[start] != '`' {
		return 0, false
	}

	delimiterLength := countRun(content, start, '`')
	for i := start + delimiterLength; i < len(content); {
		if content[i] != '`' {
			i++
			continue
		}

		runLength := countRun(content, i, '`')
		if runLength == delimiterLength {
			return i + runLength, true
		}
		i += runLength
	}

	return 0, false
}
