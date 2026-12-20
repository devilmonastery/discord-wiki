package handlers

import (
	"bytes"
	"strings"
	"testing"
	"time"

	notespb "github.com/devilmonastery/hivemind/api/generated/go/notespb"
	quotespb "github.com/devilmonastery/hivemind/api/generated/go/quotespb"
	wikipb "github.com/devilmonastery/hivemind/api/generated/go/wikipb"
	"github.com/devilmonastery/hivemind/internal/pkg/textutil"
	"github.com/devilmonastery/hivemind/web/internal/render"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	testMentionID   = "263527850311680001"
	testUnknownID   = "999999999999999999"
	testMentionName = "Elias"
	testGuildID     = "274539255248977920"
)

func detailViewTemplates(t *testing.T) *render.TemplateSet {
	t.Helper()

	templates, err := render.LoadTemplates("../../templates")
	if err != nil {
		t.Fatalf("load templates: %v", err)
	}
	return templates
}

func renderContent(t *testing.T, templates *render.TemplateSet, page string, data map[string]interface{}) string {
	t.Helper()

	var out bytes.Buffer
	if err := templates.ExecuteTemplate(&out, page, "content", data); err != nil {
		t.Fatalf("render %s content block: %v", page, err)
	}
	return out.String()
}

func resolvedNote() *notespb.Note {
	body := "ping <@" + testMentionID + "> and unknown <@" + testUnknownID + ">"
	return &notespb.Note{
		Id:              "note-1",
		Title:           "Follow-ups",
		Body:            body,
		DisplayBody:     textutil.ReplaceUserMentions(body, map[string]string{testMentionID: testMentionName}),
		DisplayBodyHtml: textutil.RenderUserMentions(body, map[string]string{testMentionID: testMentionName}),
		AuthorUsername:  "mrothwell",
		GuildId:         testGuildID,
		GuildName:       "zerosum",
		CreatedAt:       timestamppb.New(time.Now()),
		UpdatedAt:       timestamppb.New(time.Now()),
	}
}

func resolvedWikiPage() *wikipb.WikiPage {
	body := "decision recorded with <@" + testMentionID + ">, not <@" + testUnknownID + ">"
	return &wikipb.WikiPage{
		Id:             "page-1",
		Title:          "Sandboxing",
		Slug:           "sandboxing",
		Body:           body,
		DisplayBody:    textutil.ReplaceUserMentions(body, map[string]string{testMentionID: testMentionName}),
		DisplayHtml:    textutil.RenderUserMentions(body, map[string]string{testMentionID: testMentionName}),
		AuthorUsername: "mrothwell",
		GuildId:        testGuildID,
		GuildName:      "zerosum",
		CreatedAt:      timestamppb.New(time.Now()),
	}
}

func resolvedQuote() *quotespb.Quote {
	body := "quoted <@" + testMentionID + "> not <@" + testUnknownID + ">"
	return &quotespb.Quote{
		Id:                       "quote-1",
		Body:                     body,
		DisplayBody:              textutil.ReplaceUserMentions(body, map[string]string{testMentionID: testMentionName}),
		DisplayBodyHtml:          textutil.RenderUserMentions(body, map[string]string{testMentionID: testMentionName}),
		GuildId:                  testGuildID,
		SourceMsgAuthorDiscordId: testMentionID,
		SourceMsgAuthorUsername:  testMentionName,
		AuthorUsername:           "mrothwell",
		CreatedAt:                timestamppb.New(time.Now()),
	}
}

// The htmx fragment shown after an in-page navigation must not lose anything the
// standalone page shows; they previously carried separate copies of the markup.
func TestDetailViewFragmentsMatchTheirPages(t *testing.T) {
	templates := detailViewTemplates(t)

	cases := []struct {
		name     string
		page     string
		fragment string
		data     func() map[string]interface{}
	}{
		{
			name:     "note",
			page:     "note.html",
			fragment: "note_view.html",
			data: func() map[string]interface{} {
				return map[string]interface{}{"Note": resolvedNote(), "References": []*notespb.NoteMessageReference{}}
			},
		},
		{
			name:     "wiki page",
			page:     "wiki_page.html",
			fragment: "wiki_view.html",
			data: func() map[string]interface{} {
				return map[string]interface{}{"Page": resolvedWikiPage(), "References": []*wikipb.WikiMessageReference{}}
			},
		},
		{
			name:     "quote",
			page:     "quote.html",
			fragment: "quote_view.html",
			data: func() map[string]interface{} {
				return map[string]interface{}{"Quote": resolvedQuote()}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fromPage := renderContent(t, templates, tc.page, tc.data())
			fromFragment := renderContent(t, templates, tc.fragment, tc.data())

			if fromPage != fromFragment {
				t.Errorf("%s and %s render different content for the same %s; the fragment is missing markup the page has",
					tc.fragment, tc.page, tc.name)
			}
		})
	}
}

func TestDetailViewsRenderMentionsAsProfileLinks(t *testing.T) {
	templates := detailViewTemplates(t)
	profileLink := `href="https://discord.com/users/` + testMentionID + `"`

	t.Run("note body and referenced message", func(t *testing.T) {
		refContent := "reply to <@" + testMentionID + ">"
		refs := []*notespb.NoteMessageReference{{
			AuthorId:           testMentionID,
			AuthorUsername:     "elias",
			GuildId:            testGuildID,
			Content:            refContent,
			DisplayContent:     textutil.ReplaceUserMentions(refContent, map[string]string{testMentionID: testMentionName}),
			DisplayContentHtml: textutil.RenderUserMentions(refContent, map[string]string{testMentionID: testMentionName}),
			MessageTimestamp:   timestamppb.New(time.Now()),
		}}

		rendered := renderContent(t, templates, "note.html", map[string]interface{}{
			"Note":       resolvedNote(),
			"References": refs,
		})

		if count := strings.Count(rendered, profileLink); count < 2 {
			t.Errorf("note view rendered %d mention profile links, want one in the body and one in the referenced message", count)
		}
		assertMentionRendering(t, rendered)
	})

	t.Run("wiki body and reference", func(t *testing.T) {
		refContent := "referenced <@" + testMentionID + ">"
		refs := []*wikipb.WikiMessageReference{{
			AuthorId:           testMentionID,
			AuthorUsername:     "elias",
			GuildId:            testGuildID,
			Content:            refContent,
			DisplayContent:     textutil.ReplaceUserMentions(refContent, map[string]string{testMentionID: testMentionName}),
			DisplayContentHtml: textutil.RenderUserMentions(refContent, map[string]string{testMentionID: testMentionName}),
			MessageTimestamp:   timestamppb.New(time.Now()),
		}}

		rendered := renderContent(t, templates, "wiki_page.html", map[string]interface{}{
			"Page":       resolvedWikiPage(),
			"References": refs,
		})

		if count := strings.Count(rendered, profileLink); count < 2 {
			t.Errorf("wiki view rendered %d mention profile links, want one in the body and one in the reference", count)
		}
		assertMentionRendering(t, rendered)
	})

	t.Run("quote body", func(t *testing.T) {
		rendered := renderContent(t, templates, "quote.html", map[string]interface{}{"Quote": resolvedQuote()})

		if !strings.Contains(rendered, profileLink) {
			t.Error("quote view rendered no mention profile link for the quoted text")
		}
		assertMentionRendering(t, rendered)
	})
}

// assertMentionRendering checks the two ways mention markup can be wrong: the stored
// token leaking to the reader, or a mention disappearing from the page entirely.
func assertMentionRendering(t *testing.T, rendered string) {
	t.Helper()

	if strings.Contains(rendered, "&lt;@"+testMentionID) || strings.Contains(rendered, "<@"+testMentionID) {
		t.Errorf("rendered content still shows the raw mention token for %s", testMentionID)
	}
	if !strings.Contains(rendered, "@"+testMentionName) {
		t.Error("rendered content does not show the resolved display name")
	}
	if !strings.Contains(rendered, testUnknownID) {
		t.Error("rendered content dropped a mention that could not be resolved; the raw token should remain")
	}
}
