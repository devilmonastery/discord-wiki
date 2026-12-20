package handlers

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	quotespb "github.com/devilmonastery/hivemind/api/generated/go/quotespb"
)

func newQuoteMentionHandler() *QuoteHandler {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &QuoteHandler{
		mentions: newMentionResolver(&fakeGuildMemberRepository{
			displayNames: map[string]string{"263527850311680001": "Current Name"},
		}, log),
		log: log,
	}
}

func TestQuoteDisplayBodyResolvesCurrentNamesWithoutChangingSource(t *testing.T) {
	handler := newQuoteMentionHandler()
	source := "<@263527850311680001> said this, not <@999999999999999999>"
	quotes := []*quotespb.Quote{{
		GuildId: "274539255248977920",
		Body:    source,
	}}

	handler.applyQuoteDisplayBodies(context.Background(), quotes)

	if got := quotes[0].Body; got != source {
		t.Fatalf("stored quote body = %q, want unchanged source content %q", got, source)
	}

	const want = "@Current Name said this, not <@999999999999999999>"
	if got := quotes[0].DisplayBody; got != want {
		t.Fatalf("resolved quote display body = %q, want %q", got, want)
	}

	const profileLink = `<a href="https://discord.com/users/263527850311680001"><strong>@Current Name</strong></a>`
	if html := quotes[0].DisplayBodyHtml; !strings.Contains(html, profileLink) {
		t.Fatalf("quote display HTML = %q, want mention link %q", html, profileLink)
	}
}

func TestQuoteDisplayBodiesResolveAcrossGuildsInOnePass(t *testing.T) {
	handler := newQuoteMentionHandler()
	quotes := []*quotespb.Quote{
		{GuildId: "274539255248977920", Body: "first <@263527850311680001>"},
		{GuildId: "274539255248977920", Body: "second <@263527850311680001>"},
	}

	handler.applyQuoteDisplayBodies(context.Background(), quotes)

	for i, want := range []string{"first @Current Name", "second @Current Name"} {
		if got := quotes[i].DisplayBody; got != want {
			t.Fatalf("quote %d display body = %q, want %q", i, got, want)
		}
	}
}

func TestQuoteDisplayBodiesFallBackToSourceWithoutGuild(t *testing.T) {
	handler := newQuoteMentionHandler()
	const source = "mention <@263527850311680001> without guild context"
	quotes := []*quotespb.Quote{{Body: source}}

	handler.applyQuoteDisplayBodies(context.Background(), quotes)

	if got := quotes[0].DisplayBody; got != source {
		t.Fatalf("display body = %q, want the unchanged source %q", got, source)
	}
	if got := quotes[0].DisplayBodyHtml; got != source {
		t.Fatalf("display HTML = %q, want the unchanged source %q", got, source)
	}
}
