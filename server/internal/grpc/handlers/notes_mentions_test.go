package handlers

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	notespb "github.com/devilmonastery/hivemind/api/generated/go/notespb"
	"github.com/devilmonastery/hivemind/internal/domain/repositories"
)

const (
	noteTestGuild    = "274539255248977920"
	noteTestKnownID  = "263527850311680001"
	noteTestUnknown  = "999999999999999999"
	noteTestNickname = "Current Name"
)

// recordingGuildMemberRepository reports which mention IDs the handler asked for,
// so tests can assert lookups are batched instead of repeated per row.
type recordingGuildMemberRepository struct {
	repositories.GuildMemberRepository
	displayNames map[string]string
	calls        []string
	askedFor     map[string]bool
}

func newRecordingGuildMemberRepository(displayNames map[string]string) *recordingGuildMemberRepository {
	return &recordingGuildMemberRepository{
		displayNames: displayNames,
		askedFor:     map[string]bool{},
	}
}

func (f *recordingGuildMemberRepository) GetDisplayNames(_ context.Context, guildID string, userIDs []string) (map[string]string, error) {
	f.calls = append(f.calls, guildID)
	for _, id := range userIDs {
		f.askedFor[id] = true
	}
	return f.displayNames, nil
}

func newNoteMentionHandler(repo repositories.GuildMemberRepository) *NoteHandler {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return &NoteHandler{mentions: newMentionResolver(repo, log), log: log}
}

func TestNoteDisplayBodyKeepsSourceAndResolvesKnownMentions(t *testing.T) {
	repo := newRecordingGuildMemberRepository(map[string]string{noteTestKnownID: noteTestNickname})
	handler := newNoteMentionHandler(repo)

	source := "Ping <@" + noteTestKnownID + "> about <@" + noteTestUnknown + ">"
	notes := []*notespb.Note{{GuildId: noteTestGuild, Body: source}}

	handler.applyNoteDisplayBodies(context.Background(), notes)

	if got := notes[0].Body; got != source {
		t.Errorf("stored note body changed: got %q, want unchanged source %q", notes[0].Body, source)
	}

	wantPlain := "Ping @" + noteTestNickname + " about <@" + noteTestUnknown + ">"
	if got := notes[0].DisplayBody; got != wantPlain {
		t.Errorf("note display body = %q, want %q", got, wantPlain)
	}

	wantLink := `<a href="https://discord.com/users/` + noteTestKnownID + `"><strong>@` + noteTestNickname + `</strong></a>`
	if got := notes[0].DisplayBodyHtml; !strings.Contains(got, wantLink) {
		t.Errorf("note display HTML = %q, want it to contain profile link %q", got, wantLink)
	}
	if got := notes[0].DisplayBodyHtml; !strings.Contains(got, "<@"+noteTestUnknown+">") {
		t.Errorf("note display HTML dropped the unresolvable mention: %q", got)
	}
}

func TestNoteDisplayBodiesResolveListedNotesInOneLookupPerGuild(t *testing.T) {
	repo := newRecordingGuildMemberRepository(map[string]string{
		noteTestKnownID:      noteTestNickname,
		"111111111111111111": "Other Person",
	})
	handler := newNoteMentionHandler(repo)

	notes := []*notespb.Note{
		{GuildId: noteTestGuild, Body: "first <@" + noteTestKnownID + ">"},
		{GuildId: noteTestGuild, Body: "second <@111111111111111111>"},
		{GuildId: noteTestGuild, Body: "no mentions here"},
	}

	handler.applyNoteDisplayBodies(context.Background(), notes)

	want := []string{
		"first @" + noteTestNickname,
		"second @Other Person",
		"no mentions here",
	}
	for i := range notes {
		if notes[i].DisplayBody != want[i] {
			t.Errorf("note %d display body = %q, want %q", i, notes[i].DisplayBody, want[i])
		}
	}

	if len(repo.calls) != 1 {
		t.Fatalf("display names looked up %d times (%v), want one batched lookup for the guild", len(repo.calls), repo.calls)
	}
	for _, id := range []string{noteTestKnownID, "111111111111111111"} {
		if !repo.askedFor[id] {
			t.Errorf("resolver never asked for mentioned user %s; asked for %v", id, repo.askedFor)
		}
	}
}

func TestNoteDisplayBodiesFallBackToSourceWithoutGuild(t *testing.T) {
	handler := newNoteMentionHandler(newRecordingGuildMemberRepository(map[string]string{noteTestKnownID: noteTestNickname}))

	source := "personal note mentioning <@" + noteTestKnownID + ">"
	notes := []*notespb.Note{{Body: source}}

	handler.applyNoteDisplayBodies(context.Background(), notes)

	if notes[0].DisplayBody != source {
		t.Errorf("note display body = %q, want the unchanged source %q", notes[0].DisplayBody, source)
	}
	if notes[0].DisplayBodyHtml != source {
		t.Errorf("note display HTML = %q, want the unchanged source %q", notes[0].DisplayBodyHtml, source)
	}
}

func TestNoteReferenceDisplayContentResolvesMentionsWithoutChangingSource(t *testing.T) {
	repo := newRecordingGuildMemberRepository(map[string]string{noteTestKnownID: noteTestNickname})
	handler := newNoteMentionHandler(repo)

	source := "reply from <@" + noteTestKnownID + ">"
	refs := []*notespb.NoteMessageReference{{GuildId: noteTestGuild, Content: source}}

	handler.applyNoteReferenceDisplayContent(context.Background(), refs)

	if refs[0].Content != source {
		t.Errorf("stored reference content changed: got %q, want unchanged source %q", refs[0].Content, source)
	}
	if got, want := refs[0].DisplayContent, "reply from @"+noteTestNickname; got != want {
		t.Errorf("reference display content = %q, want %q", got, want)
	}

	wantLink := `<a href="https://discord.com/users/` + noteTestKnownID + `"><strong>@` + noteTestNickname + `</strong></a>`
	if got := refs[0].DisplayContentHtml; !strings.Contains(got, wantLink) {
		t.Errorf("reference display HTML = %q, want it to contain profile link %q", got, wantLink)
	}
}

func TestNoteDisplayValuesDegradeWithoutGuildMemberRepository(t *testing.T) {
	handler := newNoteMentionHandler(nil)

	source := "mention <@" + noteTestKnownID + ">"
	notes := []*notespb.Note{{GuildId: noteTestGuild, Body: source}}

	handler.applyNoteDisplayBodies(context.Background(), notes)

	if notes[0].DisplayBody != source || notes[0].DisplayBodyHtml != source {
		t.Errorf("display values = (%q, %q), want both to fall back to the source %q",
			notes[0].DisplayBody, notes[0].DisplayBodyHtml, source)
	}
}
