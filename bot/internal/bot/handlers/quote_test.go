package handlers

import (
	"strings"
	"testing"
	"unicode/utf8"

	quotespb "github.com/devilmonastery/hivemind/api/generated/go/quotespb"
)

func TestBuildQuoteEmbedKeepsShortQuotesIntact(t *testing.T) {
	quote := &quotespb.Quote{
		Body:                    "the answer is cached twice",
		SourceMsgAuthorUsername: "olk",
		AuthorUsername:          "mrothwell",
		Tags:                    []string{"infra", "decisions"},
	}

	embed := buildQuoteEmbed(quote)

	if !strings.Contains(embed.Description, "the answer is cached twice") {
		t.Errorf("embed description = %q, want it to contain the quote body", embed.Description)
	}
	if !strings.Contains(embed.Description, "olk") {
		t.Errorf("embed description = %q, want it to attribute the quoted author", embed.Description)
	}
	if len(embed.Fields) != 1 || !strings.Contains(embed.Fields[0].Value, "infra") {
		t.Errorf("embed fields = %+v, want one tags field listing the quote tags", embed.Fields)
	}
}

func TestBuildQuoteEmbedStaysWithinDiscordCharacterLimits(t *testing.T) {
	// Emoji and accented text make byte length exceed character length, which is
	// how a naive cut both breaks Discord's limit and corrupts the string.
	longBody := strings.Repeat("héllo 👋 ", 900)
	quote := &quotespb.Quote{
		Body: longBody,
		Tags: []string{strings.Repeat("longtag", 300)},
	}

	if utf8.RuneCountInString(longBody) <= discordEmbedDescriptionLimit {
		t.Fatalf("test fixture is %d runes, want more than the %d rune embed limit",
			utf8.RuneCountInString(longBody), discordEmbedDescriptionLimit)
	}

	embed := buildQuoteEmbed(quote)

	if count := utf8.RuneCountInString(embed.Description); count > discordEmbedDescriptionLimit {
		t.Errorf("embed description is %d runes, want at most the Discord limit %d", count, discordEmbedDescriptionLimit)
	}
	if !utf8.ValidString(embed.Description) {
		t.Error("embed description is not valid UTF-8 after truncation")
	}
	if strings.ContainsRune(embed.Description, utf8.RuneError) {
		t.Error("embed description contains a replacement character from a split multi-byte rune")
	}

	if len(embed.Fields) == 0 {
		t.Fatal("embed has no tags field, want the tags field truncated to the field limit")
	}
	if count := utf8.RuneCountInString(embed.Fields[0].Value); count > discordEmbedFieldLimit {
		t.Errorf("tags field is %d runes, want at most the Discord limit %d", count, discordEmbedFieldLimit)
	}
	if !utf8.ValidString(embed.Fields[0].Value) {
		t.Error("tags field is not valid UTF-8 after truncation")
	}
}
