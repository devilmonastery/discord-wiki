package handlers

import (
	"context"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/devilmonastery/hivemind/internal/domain/entities"
	"github.com/devilmonastery/hivemind/internal/domain/repositories"
	"github.com/devilmonastery/hivemind/server/internal/grpc/interceptors"
)

// readScope is what a repository query is allowed to see for one RPC.
//
// Guild isolation depends on this being the only way handlers reach the
// repositories: a principal that cannot be narrowed to a set of guilds must be
// refused instead of queried with no filter.
type readScope struct {
	// memberDiscordID restricts reads to guilds where this Discord user has a
	// guild_members row, which is what repositories join on. It is empty only for
	// admin principals and for serviceScoped principals that named an explicit
	// guild, so callers must use requireGuild rather than testing it themselves.
	memberDiscordID string

	// serviceScoped marks a bot or service token that is not acting on behalf of a
	// Discord member. Nothing in the schema ties such a caller to any guild, so the
	// RPC has to name one: with no join and no guild the query would read every
	// guild's rows.
	serviceScoped bool
}

// resolveReadScope turns an authenticated principal into the guild visibility its
// queries may use.
func resolveReadScope(
	ctx context.Context,
	userCtx *interceptors.UserContext,
	discordUsers repositories.DiscordUserRepository,
	log *slog.Logger,
) (readScope, error) {
	if userCtx == nil {
		return readScope{}, status.Error(codes.Internal, "missing caller identity")
	}

	switch {
	case userCtx.Role == string(entities.RoleAdmin):
		// Admins intentionally read across guilds.
		return readScope{}, nil

	case userCtx.DiscordID != "":
		// A bot acting for a Discord member: the auth interceptor already verified
		// the bot token and provisioned this identity, so its Discord ID needs no
		// second lookup.
		return readScope{memberDiscordID: userCtx.DiscordID}, nil

	case isServiceRole(userCtx.Role):
		return readScope{serviceScoped: true}, nil
	}

	discordUser, err := discordUsers.GetByUserID(ctx, userCtx.UserID)
	if err != nil {
		log.Error("could not resolve caller identity for guild scoping",
			slog.String("user_id", userCtx.UserID),
			slog.String("error", err.Error()))
		return readScope{}, status.Error(codes.Internal, "could not resolve caller identity")
	}
	if discordUser == nil || discordUser.DiscordID == "" {
		// Refusing is the only safe option: without a Discord identity there is no
		// membership to filter by, and an unfiltered read returns every guild.
		log.Warn("refusing guild-scoped work for a caller with no linked Discord account",
			slog.String("user_id", userCtx.UserID),
			slog.String("role", userCtx.Role))
		return readScope{}, status.Error(codes.PermissionDenied, "caller is not linked to a Discord account")
	}

	return readScope{memberDiscordID: discordUser.DiscordID}, nil
}

// requireGuild rejects a guild-less request from a principal that has no membership
// to scope it. Admins and members may omit the guild: for a member an omitted guild
// means every guild they belong to, which is what the multi-guild views rely on.
func (s readScope) requireGuild(rpc string, requestedGuildID string) error {
	if s.serviceScoped && requestedGuildID == "" {
		return status.Errorf(codes.InvalidArgument,
			"%s requires guild_id: this caller is not scoped by guild membership", rpc)
	}
	return nil
}

func isServiceRole(role string) bool {
	return role == interceptors.RoleBot || role == interceptors.RoleServiceAccount
}
