package handlers

import (
	"context"
	"log/slog"
	"strings"

	"github.com/devilmonastery/hivemind/internal/domain/repositories"
	"github.com/devilmonastery/hivemind/internal/pkg/textutil"
)

// mentionResolver derives presentation values from stored content that may hold
// Discord user mention tokens. Stored content is never modified: resolvers write
// a plain-text value (for previews and other text contexts) and an HTML value
// (for rendered bodies) so the current display name is always fresh while the
// source keeps the original IDs.
type mentionResolver struct {
	guildMemberRepo repositories.GuildMemberRepository
	log             *slog.Logger
}

// newMentionResolver returns a resolver backed by guild membership display names.
// A nil repository yields a resolver that leaves display values untouched, which
// keeps handlers usable before mention display is wired up.
func newMentionResolver(guildMemberRepo repositories.GuildMemberRepository, logger *slog.Logger) *mentionResolver {
	return &mentionResolver{guildMemberRepo: guildMemberRepo, log: logger}
}

// mentionDisplayTarget is one piece of content to resolve. content is the stored
// value; plain and html receive the derived display values, pre-seeded by the
// caller with content so an unresolvable target degrades to the source text.
type mentionDisplayTarget struct {
	guildID string
	content string
	plain   *string
	html    *string
}

// apply resolves targets in one lookup per guild. Mentions whose members are
// unknown are left as their raw tokens so no information is lost.
func (r *mentionResolver) apply(ctx context.Context, targets []mentionDisplayTarget) {
	if r == nil || r.guildMemberRepo == nil || len(targets) == 0 {
		return
	}

	byGuild := make(map[string][]mentionDisplayTarget)
	for _, target := range targets {
		if target.plain == nil || target.html == nil || target.guildID == "" {
			continue
		}
		byGuild[target.guildID] = append(byGuild[target.guildID], target)
	}

	for guildID, guildTargets := range byGuild {
		var combined strings.Builder
		for _, target := range guildTargets {
			combined.WriteString(target.content)
			combined.WriteByte('\n')
		}

		mentionIDs := textutil.ExtractUserMentionIDs(combined.String())
		if len(mentionIDs) == 0 {
			continue
		}

		displayNames, err := r.guildMemberRepo.GetDisplayNames(ctx, guildID, mentionIDs)
		if err != nil {
			r.log.Debug("could not resolve Discord user mentions",
				slog.String("guild_id", guildID),
				slog.String("error", err.Error()))
			continue
		}

		for _, target := range guildTargets {
			*target.plain = textutil.ReplaceUserMentions(target.content, displayNames)
			*target.html = textutil.RenderUserMentions(target.content, displayNames)
		}
	}
}
