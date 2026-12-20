package textutil

import (
	"reflect"
	"strings"
	"testing"
)

func TestExtractUserMentionIDs(t *testing.T) {
	content := "hello <@123>, cc <@!456>, and again <@123>; skip role <@&789> and channel <#101>"

	got := ExtractUserMentionIDs(content)
	want := []string{"123", "456"}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExtractUserMentionIDs() = %#v, want %#v", got, want)
	}
}

func TestReplaceUserMentionsUsesCurrentNamesAndPreservesUnknownReferences(t *testing.T) {
	content := "<@123> asks <@!456> and keeps role <@&789>"
	names := map[string]string{
		"123": "Known member",
	}

	got := ReplaceUserMentions(content, names)
	want := "@Known member asks <@!456> and keeps role <@&789>"

	if got != want {
		t.Fatalf("ReplaceUserMentions() = %q, want %q", got, want)
	}
}

func TestUserMentionProcessingIgnoresCode(t *testing.T) {
	content := "Use `<@123>` and:\n```text\n<@456>\n```\nThen <@789>"

	gotIDs := ExtractUserMentionIDs(content)
	wantIDs := []string{"789"}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("mentions outside code = %#v, want %#v", gotIDs, wantIDs)
	}

	got := ReplaceUserMentions(content, map[string]string{"123": "Changed", "456": "Changed", "789": "Visible"})
	if !strings.Contains(got, "`<@123>`") {
		t.Fatalf("ReplaceUserMentions() changed inline code: %q", got)
	}
	if !strings.Contains(got, "\n<@456>\n") {
		t.Fatalf("ReplaceUserMentions() changed fenced code: %q", got)
	}
	if !strings.Contains(got, "Visible") {
		t.Fatalf("ReplaceUserMentions() omitted mention outside code: %q", got)
	}
}

func TestRenderUserMentionsCreatesDiscordProfileLinks(t *testing.T) {
	content := "hello <@!123>, unknown <@456>"

	got := RenderUserMentions(content, map[string]string{"123": "Elias"})

	if !strings.Contains(got, `<a href="https://discord.com/users/123"><strong>@Elias</strong></a>`) {
		t.Fatalf("RenderUserMentions() = %q, want a profile link for @Elias", got)
	}
	if !strings.Contains(got, "<@456>") {
		t.Fatalf("RenderUserMentions() lost unknown mention: %q", got)
	}
}

func TestRenderUserMentionsEscapesDisplayNames(t *testing.T) {
	got := RenderUserMentions("<@123>", map[string]string{"123": `"><script>alert(1)</script>`})

	if strings.Contains(got, "<script>") {
		t.Fatalf("RenderUserMentions() emitted unescaped markup: %q", got)
	}
	if !strings.Contains(got, "&gt;&lt;script&gt;") {
		t.Fatalf("RenderUserMentions() did not preserve escaped display text: %q", got)
	}
}
