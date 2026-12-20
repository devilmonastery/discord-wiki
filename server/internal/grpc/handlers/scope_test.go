package handlers

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	notespb "github.com/devilmonastery/hivemind/api/generated/go/notespb"
	quotespb "github.com/devilmonastery/hivemind/api/generated/go/quotespb"
	wikipb "github.com/devilmonastery/hivemind/api/generated/go/wikipb"
	"github.com/devilmonastery/hivemind/internal/domain/entities"
	"github.com/devilmonastery/hivemind/internal/domain/repositories"
	"github.com/devilmonastery/hivemind/server/internal/grpc/interceptors"
)

const (
	scopeTestDiscordID = "263779732590559234"
	scopeTestUserID    = "user-1"
	scopeTestGuildID   = "274539255248977920"
)

type scopeFakeDiscordUsers struct {
	repositories.DiscordUserRepository
	byUserID  map[string]*entities.DiscordUser
	err       error
	lookupIDs []string
}

func (f *scopeFakeDiscordUsers) GetByUserID(_ context.Context, userID string) (*entities.DiscordUser, error) {
	f.lookupIDs = append(f.lookupIDs, userID)
	if f.err != nil {
		return nil, f.err
	}
	return f.byUserID[userID], nil
}

// discordUserWithID builds a linked identity; UserID is nullable in the entity.
func discordUserWithID(userID, discordID string) *entities.DiscordUser {
	id := userID
	return &entities.DiscordUser{DiscordID: discordID, UserID: &id}
}

func scopeLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestResolveReadScopeScopesEachPrincipalKind(t *testing.T) {
	linked := &scopeFakeDiscordUsers{byUserID: map[string]*entities.DiscordUser{
		scopeTestUserID: discordUserWithID(scopeTestUserID, scopeTestDiscordID),
	}}

	tests := []struct {
		name               string
		repo               *scopeFakeDiscordUsers
		principal          *interceptors.UserContext
		wantMemberDiscord  string
		wantServiceScoped  bool
		wantLookup         bool
		wantErrCode        codes.Code
		wantErrContains    string
		unexpectedErrLabel string
	}{
		{
			name:              "admin sees every guild",
			repo:              linked,
			principal:         &interceptors.UserContext{UserID: "admin-1", Role: string(entities.RoleAdmin)},
			wantMemberDiscord: "",
			wantServiceScoped: false,
			wantLookup:        false,
		},
		{
			name: "a bot acting for a member is scoped to that member",
			repo: linked,
			principal: &interceptors.UserContext{
				UserID:    scopeTestUserID,
				DiscordID: scopeTestDiscordID,
				Role:      string(entities.RoleUser),
			},
			wantMemberDiscord: scopeTestDiscordID,
			wantServiceScoped: false,
			// The interceptor already verified this Discord ID, so a second lookup
			// would be wasted work on every RPC.
			wantLookup: false,
		},
		{
			name:              "a service token is scoped only by the guild it names",
			repo:              linked,
			principal:         &interceptors.UserContext{UserID: "service-bot", Role: interceptors.RoleBot},
			wantMemberDiscord: "",
			wantServiceScoped: true,
			wantLookup:        false,
		},
		{
			name:              "a service account without a Discord identity is still a service principal",
			repo:              linked,
			principal:         &interceptors.UserContext{UserID: "svc", Role: interceptors.RoleServiceAccount},
			wantMemberDiscord: "",
			wantServiceScoped: true,
			wantLookup:        false,
		},
		{
			name:              "a web user is scoped through their linked Discord account",
			repo:              linked,
			principal:         &interceptors.UserContext{UserID: scopeTestUserID, Role: string(entities.RoleUser)},
			wantMemberDiscord: scopeTestDiscordID,
			wantServiceScoped: false,
			wantLookup:        true,
		},
		{
			name:               "a user with no linked Discord account is refused instead of unfiltered",
			repo:               &scopeFakeDiscordUsers{},
			principal:          &interceptors.UserContext{UserID: "half-provisioned", Role: string(entities.RoleUser)},
			wantErrCode:        codes.PermissionDenied,
			wantErrContains:    "Discord",
			unexpectedErrLabel: "an unlinked identity must not fall through to a guild-unfiltered read",
		},
		{
			name:               "a repository failure is reported instead of falling open",
			repo:               &scopeFakeDiscordUsers{err: errors.New("db down")},
			principal:          &interceptors.UserContext{UserID: scopeTestUserID, Role: string(entities.RoleUser)},
			wantErrCode:        codes.Internal,
			unexpectedErrLabel: "a failed identity lookup must not be treated as unrestricted",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveReadScope(context.Background(), tc.principal, tc.repo, scopeLog())

			if tc.wantErrCode != codes.OK {
				if err == nil {
					t.Fatalf("resolveReadScope(%s) = %+v with nil error, want %s: %s",
						tc.name, got, tc.wantErrCode, tc.unexpectedErrLabel)
				}
				if status.Code(err) != tc.wantErrCode {
					t.Errorf("resolveReadScope() error code = %s (%v), want %s", status.Code(err), err, tc.wantErrCode)
				}
				if tc.wantErrContains != "" && !strings.Contains(err.Error(), tc.wantErrContains) {
					t.Errorf("resolveReadScope() error = %q, want it to mention %q", err, tc.wantErrContains)
				}
				return
			}

			if err != nil {
				t.Fatalf("resolveReadScope(%s) returned unexpected error: %v", tc.name, err)
			}
			if got.memberDiscordID != tc.wantMemberDiscord {
				t.Errorf("scope.memberDiscordID = %q, want %q", got.memberDiscordID, tc.wantMemberDiscord)
			}
			if got.serviceScoped != tc.wantServiceScoped {
				t.Errorf("scope.serviceScoped = %v, want %v", got.serviceScoped, tc.wantServiceScoped)
			}
			if lookedUp := len(tc.repo.lookupIDs) > 0; lookedUp != tc.wantLookup {
				t.Errorf("identity lookups = %v (%v), want %v", lookedUp, tc.repo.lookupIDs, tc.wantLookup)
			}
		})
	}
}

// A member may omit the guild: that is how the multi-guild views on the web home and
// /wiki list everything the reader belongs to.
func TestRequireGuildOnlyBindsServicePrincipals(t *testing.T) {
	tests := []struct {
		name        string
		scope       readScope
		requested   string
		wantErrCode codes.Code
	}{
		{"member without a guild keeps the union of their guilds", readScope{memberDiscordID: scopeTestDiscordID}, "", codes.OK},
		{"member with a guild is fine", readScope{memberDiscordID: scopeTestDiscordID}, scopeTestGuildID, codes.OK},
		{"admin without a guild", readScope{}, "", codes.OK},
		{"service token without a guild", readScope{serviceScoped: true}, "", codes.InvalidArgument},
		{"service token naming a guild", readScope{serviceScoped: true}, scopeTestGuildID, codes.OK},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.scope.requireGuild("WikiService.SearchWikiPages", tc.requested)

			if tc.wantErrCode == codes.OK {
				if err != nil {
					t.Fatalf("requireGuild(%q) = %v, want no error", tc.requested, err)
				}
				return
			}
			if status.Code(err) != tc.wantErrCode {
				t.Fatalf("requireGuild(%q) error = %v, want code %s", tc.requested, err, tc.wantErrCode)
			}
			if !strings.Contains(err.Error(), "guild_id") {
				t.Errorf("requireGuild() error = %q, want it to name the missing guild_id field", err)
			}
			if !strings.Contains(err.Error(), "SearchWikiPages") {
				t.Errorf("requireGuild() error = %q, want it to name the rejected RPC", err)
			}
		})
	}
}

// Every guild-scoped listing must refuse a service token that does not name a guild:
// without a membership join and without a guild predicate the query reads every
// guild's rows. Handlers are built with nil services on purpose, so reaching past
// the guard would panic rather than pass silently.
func TestGuildScopedRPCsRefuseServiceTokensWithoutGuild(t *testing.T) {
	serviceCtx := context.WithValue(context.Background(), interceptors.UserContextKey, &interceptors.UserContext{
		UserID: "service-bot",
		Role:   interceptors.RoleBot,
	})

	cases := []struct {
		name string
		call func(ctx context.Context) error
	}{
		{"WikiService.SearchWikiPages", func(ctx context.Context) error {
			h := &wikiHandler{log: scopeLog(), discordUserRepo: &scopeFakeDiscordUsers{}}
			_, err := h.SearchWikiPages(ctx, &wikipb.SearchWikiPagesRequest{})
			return err
		}},
		{"WikiService.ListWikiPages", func(ctx context.Context) error {
			h := &wikiHandler{log: scopeLog(), discordUserRepo: &scopeFakeDiscordUsers{}}
			_, err := h.ListWikiPages(ctx, &wikipb.ListWikiPagesRequest{})
			return err
		}},
		{"QuoteService.SearchQuotes", func(ctx context.Context) error {
			h := &QuoteHandler{log: scopeLog(), discordUserRepo: &scopeFakeDiscordUsers{}}
			_, err := h.SearchQuotes(ctx, &quotespb.SearchQuotesRequest{})
			return err
		}},
		{"QuoteService.ListQuotes", func(ctx context.Context) error {
			h := &QuoteHandler{log: scopeLog(), discordUserRepo: &scopeFakeDiscordUsers{}}
			_, err := h.ListQuotes(ctx, &quotespb.ListQuotesRequest{})
			return err
		}},
		{"NoteService.ListNotes", func(ctx context.Context) error {
			h := &NoteHandler{log: scopeLog(), discordUserRepo: &scopeFakeDiscordUsers{}}
			_, err := h.ListNotes(ctx, &notespb.ListNotesRequest{})
			return err
		}},
		{"NoteService.SearchNotes", func(ctx context.Context) error {
			h := &NoteHandler{log: scopeLog(), discordUserRepo: &scopeFakeDiscordUsers{}}
			_, err := h.SearchNotes(ctx, &notespb.SearchNotesRequest{})
			return err
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call(serviceCtx)

			if status.Code(err) != codes.InvalidArgument {
				t.Fatalf("%s with no guild_id returned %v, want InvalidArgument so an unscoped read across guilds is impossible",
					tc.name, err)
			}
			if !strings.Contains(err.Error(), tc.name) {
				t.Errorf("%s error = %q, want it to name the rejected RPC %q", tc.name, err, tc.name)
			}
		})
	}
}
