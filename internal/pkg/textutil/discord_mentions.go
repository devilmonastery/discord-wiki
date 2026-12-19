package textutil

import "regexp"

// userMentionPattern matches Discord's stored user mention tokens: <@snowflake>
// and <@!snowflake>. Role (<@&snowflake>) and channel mentions are not matched.
var userMentionPattern = regexp.MustCompile(`<@!?([0-9]+)>`)

// ExtractUserMentionIDs returns unique Discord user IDs mentioned in content,
// preserving the order in which they first appear.
func ExtractUserMentionIDs(content string) []string {
	matches := userMentionPattern.FindAllStringSubmatch(content, -1)
	if len(matches) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(matches))
	ids := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) != 2 {
			continue
		}
		if _, exists := seen[match[1]]; exists {
			continue
		}

		seen[match[1]] = struct{}{}
		ids = append(ids, match[1])
	}

	return ids
}

// ReplaceUserMentions resolves user mention tokens to their current display names.
// Mentions with no known name are left unchanged so callers never lose information.
func ReplaceUserMentions(content string, names map[string]string) string {
	if content == "" || len(names) == 0 {
		return content
	}

	return userMentionPattern.ReplaceAllStringFunc(content, func(mention string) string {
		match := userMentionPattern.FindStringSubmatch(mention)
		if len(match) != 2 {
			return mention
		}

		name := names[match[1]]
		if name == "" {
			return mention
		}
		return name
	})
}
