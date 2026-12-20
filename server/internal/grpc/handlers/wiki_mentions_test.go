package handlers

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	wikipb "github.com/devilmonastery/hivemind/api/generated/go/wikipb"
	"github.com/devilmonastery/hivemind/internal/domain/repositories"
)

type fakeGuildMemberRepository struct {
	repositories.GuildMemberRepository
	displayNames map[string]string
}

func (f *fakeGuildMemberRepository) GetDisplayNames(_ context.Context, _ string, _ []string) (map[string]string, error) {
	return f.displayNames, nil
}

func TestWikiPageDisplayBodyResolvesCurrentNamesWithoutChangingSource(t *testing.T) {
	handler := &wikiHandler{
		mentions: newMentionResolver(&fakeGuildMemberRepository{
			displayNames: map[string]string{"263527850311680001": "Current Name"},
		}, slog.New(slog.NewTextHandler(io.Discard, nil))),
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	source := "Discussed with <@263527850311680001> and unknown <@999999999999999999>"
	pages := []*wikipb.WikiPage{{
		GuildId: "274539255248977920",
		Body:    source,
	}}

	handler.applyWikiPageDisplayBodies(context.Background(), pages)

	if got := pages[0].Body; got != source {
		t.Fatalf("stored wiki page body = %q, want unchanged source content %q", got, source)
	}
	want := "Discussed with @Current Name and unknown <@999999999999999999>"
	if got := pages[0].DisplayBody; got != want {
		t.Fatalf("resolved wiki page display body = %q, want %q", got, want)
	}

	displayHTML := pages[0].DisplayHtml
	const profileLink = `<a href="https://discord.com/users/263527850311680001"><strong>@Current Name</strong></a>`
	if !strings.Contains(displayHTML, profileLink) {
		t.Fatalf("wiki page display HTML = %q, want mention link %q", displayHTML, profileLink)
	}
	if !strings.Contains(displayHTML, "<@999999999999999999>") {
		t.Fatalf("wiki page display HTML lost unknown mention: %q", displayHTML)
	}
}

func TestWikiReferenceDisplayContentResolvesCurrentNamesWithoutChangingSource(t *testing.T) {
	handler := &wikiHandler{
		mentions: newMentionResolver(&fakeGuildMemberRepository{
			displayNames: map[string]string{"263527850311680001": "Current Name"},
		}, slog.New(slog.NewTextHandler(io.Discard, nil))),
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	source := "Reminder for <@!263527850311680001>"
	refs := []*wikipb.WikiMessageReference{{
		GuildId: "274539255248977920",
		Content: source,
	}}

	handler.applyWikiReferenceDisplayContent(context.Background(), refs)

	if got := refs[0].Content; got != source {
		t.Fatalf("stored reference content = %q, want unchanged source content %q", got, source)
	}
	const want = "Reminder for @Current Name"
	if got := refs[0].DisplayContent; got != want {
		t.Fatalf("resolved reference display content = %q, want %q", got, want)
	}

	displayHTML := refs[0].DisplayContentHtml
	const profileLink = `<a href="https://discord.com/users/263527850311680001"><strong>@Current Name</strong></a>`
	if !strings.Contains(displayHTML, profileLink) {
		t.Fatalf("reference display HTML = %q, want mention link %q", displayHTML, profileLink)
	}
}
