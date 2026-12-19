package textutil

import (
	"reflect"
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
	want := "Known member asks <@!456> and keeps role <@&789>"

	if got != want {
		t.Fatalf("ReplaceUserMentions() = %q, want %q", got, want)
	}
}
