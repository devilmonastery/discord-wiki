package handlers

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// Hivemind scopes every read by the interaction's guild, so an interaction without one
// must be refused instead of answered from a query that spans all guilds.
func TestGuildlessInteractionsAreRefused(t *testing.T) {
	tests := []struct {
		name        string
		interaction *discordgo.InteractionCreate
		wantRefuse  bool
	}{
		{
			name: "slash command in a guild",
			interaction: &discordgo.InteractionCreate{
				Interaction: &discordgo.Interaction{GuildID: "274539255248977920"},
			},
			wantRefuse: false,
		},
		{
			name: "slash command with no guild",
			interaction: &discordgo.InteractionCreate{
				Interaction: &discordgo.Interaction{},
			},
			wantRefuse: true,
		},
		{
			name: "button press with no guild",
			interaction: &discordgo.InteractionCreate{
				Interaction: &discordgo.Interaction{Type: discordgo.InteractionMessageComponent},
			},
			wantRefuse: true,
		},
		{
			name: "modal submit with no guild",
			interaction: &discordgo.InteractionCreate{
				Interaction: &discordgo.Interaction{Type: discordgo.InteractionModalSubmit},
			},
			wantRefuse: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			message, refused := guildlessInteractionNotice(tc.interaction)

			if refused != tc.wantRefuse {
				t.Fatalf("guildlessInteractionNotice() refused = %v, want %v", refused, tc.wantRefuse)
			}
			if !refused {
				return
			}
			if !strings.Contains(strings.ToLower(message), "server") {
				t.Errorf("refusal message = %q, want it to tell the user to use a server channel", message)
			}
		})
	}
}

// Logging the refused interaction must not panic on payloads that carry no command.
func TestInteractionDescriptiveHelpersTolerateEveryKind(t *testing.T) {
	component := &discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{
			Type:   discordgo.InteractionMessageComponent,
			Member: &discordgo.Member{User: &discordgo.User{ID: "1995623942739464192"}},
		},
	}

	if got := interactionCommandName(component); got != "" {
		t.Errorf("interactionCommandName() = %q for a button press, want empty", got)
	}
	if got := interactionUserID(component); got != "1995623942739464192" {
		t.Errorf("interactionUserID() = %q, want the member's id", got)
	}

	anonymousDM := &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{}}
	if got := interactionUserID(anonymousDM); got != "" {
		t.Errorf("interactionUserID() = %q for an interaction with no user, want empty", got)
	}
}
