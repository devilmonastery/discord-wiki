package handlers

import (
	"log/slog"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/devilmonastery/hivemind/bot/internal/config"
	"github.com/devilmonastery/hivemind/internal/client"
	"github.com/devilmonastery/hivemind/internal/pkg/metrics"
)

// HandleInteraction routes interactions to the appropriate handler
func HandleInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, cfg *config.Config, log *slog.Logger, grpcClient *client.Client, cache *TitlesCache) {
	start := time.Now()
	interactionType := i.Type.String()
	customID := ""

	// Track interaction metrics
	defer func() {
		status := "success"
		if r := recover(); r != nil {
			status = "error"
			panic(r) // re-panic after recording
		}

		switch i.Type {
		case discordgo.InteractionMessageComponent:
			customID = i.MessageComponentData().CustomID
		case discordgo.InteractionModalSubmit:
			if i.Data != nil {
				if modalData, ok := i.Data.(discordgo.ModalSubmitInteractionData); ok {
					customID = modalData.CustomID
				}
			}
		}

		metrics.DiscordInteractions.WithLabelValues(interactionType, customID, status).Inc()
	}()

	if refusal, refused := guildlessInteractionNotice(i); refused {
		log.Warn("refusing interaction without a guild",
			slog.String("interaction_type", interactionType),
			slog.String("command", interactionCommandName(i)),
			slog.String("user_id", interactionUserID(i)))
		refuseGuildless(s, i, refusal, log)
		return
	}

	switch i.Type {
	case discordgo.InteractionApplicationCommand:
		handleCommand(s, i, cfg, log, grpcClient, start)
	case discordgo.InteractionMessageComponent:
		handleComponent(s, i, cfg, log, grpcClient)
	case discordgo.InteractionModalSubmit:
		handleModal(s, i, cfg, log, grpcClient)
	case discordgo.InteractionApplicationCommandAutocomplete:
		handleAutocomplete(s, i, cfg, log, grpcClient, cache)
	}
}

func handleCommand(s *discordgo.Session, i *discordgo.InteractionCreate, cfg *config.Config, log *slog.Logger, grpcClient *client.Client, start time.Time) {
	commandName := i.ApplicationCommandData().Name
	subcommand := ""

	// Extract subcommand if it exists
	if len(i.ApplicationCommandData().Options) > 0 && i.ApplicationCommandData().Options[0].Type == discordgo.ApplicationCommandOptionSubCommand {
		subcommand = i.ApplicationCommandData().Options[0].Name
	}

	log.Info("command received",
		slog.String("command", commandName),
		slog.String("user_id", i.Member.User.ID),
		slog.String("guild_id", i.GuildID),
	)

	// Track command metrics
	defer func() {
		status := "success"
		if r := recover(); r != nil {
			status = "error"
			panic(r) // re-panic after recording
		}
		duration := time.Since(start).Milliseconds()
		metrics.DiscordCommands.WithLabelValues(commandName, subcommand, status).Inc()
		metrics.DiscordCommandDuration.WithLabelValues(commandName, subcommand).Observe(float64(duration))
	}()

	switch commandName {
	case "ping":
		handlePing(s, i, log, grpcClient)
	case "wiki":
		handleWiki(s, i, cfg, log, grpcClient)
	case "note":
		handleNote(s, i, cfg, log, grpcClient)
	case "quote":
		handleQuote(s, i, log, grpcClient)
	case "hivemind":
		handleHivemind(s, i, log, grpcClient)
	// Context menu commands
	case "Save as Quote":
		handleContextMenuQuote(s, i, log, grpcClient)
	case "Create Note":
		handleContextMenuNote(s, i, cfg, log, grpcClient)
	case "Add to Wiki":
		handleContextMenuWiki(s, i, log, grpcClient)
	// User context menu commands
	case "Edit Note for User":
		handleContextMenuAddNoteForUser(s, i, cfg, log, grpcClient)
	case "View Note for User":
		handleContextMenuViewNotesForUser(s, i, cfg, log, grpcClient)
	default:
		respondError(s, i, "Unknown command", log)
	}
}

func handleComponent(s *discordgo.Session, i *discordgo.InteractionCreate, cfg *config.Config, log *slog.Logger, grpcClient *client.Client) {
	customID := i.MessageComponentData().CustomID

	log.Info("component interaction received",
		slog.String("custom_id", customID),
		slog.String("user_id", i.Member.User.ID),
	)

	// Split customID by colon to get the handler type
	parts := strings.SplitN(customID, ":", 2)
	if len(parts) < 1 {
		log.Warn("invalid custom_id format", slog.String("custom_id", customID))
		return
	}

	handlerType := parts[0]
	remainder := ""
	if len(parts) > 1 {
		remainder = parts[1]
	}

	switch handlerType {
	case "wiki_select":
		handleWikiSelectMenu(s, i, remainder, cfg, log, grpcClient)
	case "wiki_action_btn":
		handleWikiActionButton(s, i, customID, cfg, log, grpcClient)
	case "wiki_edit_btn":
		handleWikiEditButton(s, i, remainder, cfg, log, grpcClient)
	case "wiki_add_to_chat":
		handleWikiAddToChat(s, i, remainder, cfg, log, grpcClient)
	case "wiki_close":
		handleWikiClose(s, i, log)
	case "wiki_unified_select":
		log.Info("routing to handleWikiUnifiedSelect", slog.String("messageID", remainder))
		handleWikiUnifiedSelect(s, i, remainder, log, grpcClient)
	case "wiki_page_select":
		handleWikiPageSelect(s, i, log, grpcClient)
	case "note_edit_btn":
		handleNoteEditButton(s, i, remainder, log, grpcClient)
	case "note_delete_btn":
		handleNoteDeleteButton(s, i, remainder, log, grpcClient)
	case "note_delete_confirm":
		handleNoteDeleteConfirm(s, i, remainder, log, grpcClient)
	case "note_delete_cancel":
		handleNoteDeleteCancel(s, i, log)
	case "note_close_btn":
		handleNoteCloseButton(s, i, log)
	case "quote_add_to_chat":
		handleQuoteAddToChat(s, i, remainder, log, grpcClient)
	case "quote_edit_btn":
		handleQuoteEditButton(s, i, remainder, log, grpcClient)
	case "quote_dismiss":
		handleQuoteDismiss(s, i, log)
	case "post_quote_select":
		handlePostQuoteSelect(s, i, log, grpcClient)
	case "view_note_select":
		handleViewNoteSelect(s, i, cfg, log, grpcClient)
	default:
		log.Warn("no handler found for custom_id", slog.String("custom_id", customID))
	}
}

func handleModal(s *discordgo.Session, i *discordgo.InteractionCreate, cfg *config.Config, log *slog.Logger, grpcClient *client.Client) {
	// Extract custom ID from modal data
	var customID string
	if i.Data != nil {
		if modalData, ok := i.Data.(discordgo.ModalSubmitInteractionData); ok {
			customID = modalData.CustomID
		}
	}

	log.Info("modal submission received",
		slog.String("custom_id", customID),
		slog.String("user_id", i.Member.User.ID),
	)

	// Split customID by colon to get the handler type
	parts := strings.SplitN(customID, ":", 2)
	if len(parts) < 1 {
		log.Warn("invalid modal custom_id format", slog.String("custom_id", customID))
		respondError(s, i, "Unknown modal", log)
		return
	}

	handlerType := parts[0]

	switch handlerType {
	case "context_wiki_unified_modal":
		log.Info("routing to handleContextWikiUnifiedModal", slog.String("custom_id", customID))
		handleContextWikiUnifiedModal(s, i, cfg, log, grpcClient)
	case "wiki_edit_modal":
		handleWikiEditModal(s, i, cfg, log, grpcClient)
	case "note_create_modal":
		handleNoteCreateModal(s, i, cfg, log, grpcClient)
	case "note_edit_modal":
		handleNoteEditModal(s, i, cfg, log, grpcClient)
	case "quote_edit_modal":
		handleQuoteEditModal(s, i, log, grpcClient)
	case "context_quote_modal":
		handleContextQuoteModal(s, i, cfg, log, grpcClient)
	case "context_note_modal":
		handleContextNoteModal(s, i, cfg, log, grpcClient)
	case "context_wiki_modal":
		handleContextWikiModal(s, i, cfg, log, grpcClient)
	case "user_note_modal":
		handleUserNoteModal(s, i, cfg, log, grpcClient)
	default:
		log.Warn("no handler found for modal", slog.String("custom_id", customID))
		respondError(s, i, "Unknown modal", log)
	}
}

func handleAutocomplete(s *discordgo.Session, i *discordgo.InteractionCreate, cfg *config.Config, log *slog.Logger, grpcClient *client.Client, cache *TitlesCache) {
	data := i.ApplicationCommandData()

	log.Debug("autocomplete request received",
		slog.String("command", data.Name),
		slog.String("user_id", i.Member.User.ID),
	)

	switch data.Name {
	case "note":
		handleNoteAutocomplete(s, i, log, grpcClient, cache)
	case "wiki":
		handleWikiAutocomplete(s, i, log, grpcClient, cache)
	default:
		log.Warn("no autocomplete handler for command", slog.String("command", data.Name))
	}
}

// respondError sends an error message to the user
func respondError(s *discordgo.Session, i *discordgo.InteractionCreate, message string, log *slog.Logger) {
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "❌ " + message,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		log.Error("failed to send error response", slog.String("error", err.Error()))
	}
}

// guildlessInteractionNotice reports interactions that arrive without a guild. Every
// Hivemind feature reads or writes content belonging to one guild, and the gRPC layer
// scopes a request by that guild id, so an interaction without one must be refused
// rather than answered with a query that spans every guild the bot can see.
func guildlessInteractionNotice(i *discordgo.InteractionCreate) (message string, refuse bool) {
	if i.GuildID != "" {
		return "", false
	}
	return "Hivemind works inside a server. Run this from a server channel.", true
}

// refuseGuildless tells the user their interaction cannot be handled. Autocomplete has
// to answer in its own shape, so it gets an empty choice list instead of a message.
func refuseGuildless(s *discordgo.Session, i *discordgo.InteractionCreate, message string, log *slog.Logger) {
	var err error
	switch i.Type {
	case discordgo.InteractionApplicationCommandAutocomplete:
		err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionApplicationCommandAutocompleteResult,
			Data: &discordgo.InteractionResponseData{},
		})
	default:
		err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: message,
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	if err != nil {
		log.Debug("could not tell the user a guild-less interaction was refused",
			slog.String("error", err.Error()))
	}
}

// interactionCommandName returns the slash command name for command and autocomplete
// interactions, and "" for the kinds that carry none, so logging cannot panic.
func interactionCommandName(i *discordgo.InteractionCreate) string {
	switch i.Type {
	case discordgo.InteractionApplicationCommand, discordgo.InteractionApplicationCommandAutocomplete:
		return i.ApplicationCommandData().Name
	default:
		return ""
	}
}

// interactionUserID returns the interacting user's id when the payload carries one.
func interactionUserID(i *discordgo.InteractionCreate) string {
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID
	}
	if i.User != nil {
		return i.User.ID
	}
	return ""
}
