package handlers

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestNormalizeDiscordMentionsWithoutSession(t *testing.T) {
	content := "hello <@123456789>"

	if got := normalizeDiscordMentions(nil, "guild", content); got != content {
		t.Fatalf("normalizeDiscordMentions() = %q, want unchanged content %q", got, content)
	}
}

func TestNormalizeDiscordMentionsWithoutGuild(t *testing.T) {
	content := "hello <@!123456789>"

	if got := normalizeDiscordMentions(&discordgo.Session{}, "", content); got != content {
		t.Fatalf("normalizeDiscordMentions() = %q, want unchanged content %q", got, content)
	}
}
