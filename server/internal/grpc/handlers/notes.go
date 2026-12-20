package handlers

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"

	"github.com/devilmonastery/hivemind/api/generated/go/commonpb"
	"github.com/devilmonastery/hivemind/api/generated/go/notespb"
	"github.com/devilmonastery/hivemind/internal/domain/entities"
	"github.com/devilmonastery/hivemind/internal/domain/repositories"
	"github.com/devilmonastery/hivemind/internal/domain/services"
	"github.com/devilmonastery/hivemind/internal/pkg/urlutil"
	"github.com/devilmonastery/hivemind/server/internal/grpc/interceptors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// NoteHandler implements the NoteService gRPC handler
type NoteHandler struct {
	notespb.UnimplementedNoteServiceServer
	noteService     *services.NoteService
	discordUserRepo repositories.DiscordUserRepository
	mentions        *mentionResolver
	log             *slog.Logger
}

// NewNoteHandler creates a new note handler
func NewNoteHandler(noteService *services.NoteService, discordUserRepo repositories.DiscordUserRepository, guildMemberRepo repositories.GuildMemberRepository) *NoteHandler {
	log := slog.Default().With(slog.String("handler", "note"))
	return &NoteHandler{
		noteService:     noteService,
		discordUserRepo: discordUserRepo,
		mentions:        newMentionResolver(guildMemberRepo, log),
		log:             log,
	}
}

// applyNoteDisplayBodies derives the display values for each note's body. The
// stored body keeps Discord mention IDs; display values are rebuilt on every read.
func (h *NoteHandler) applyNoteDisplayBodies(ctx context.Context, notes []*notespb.Note) {
	targets := make([]mentionDisplayTarget, 0, len(notes))
	for _, note := range notes {
		if note == nil {
			continue
		}

		note.DisplayBody = note.Body
		note.DisplayBodyHtml = note.Body
		if note.GuildId == "" {
			continue
		}

		targets = append(targets, mentionDisplayTarget{
			guildID: note.GuildId,
			content: note.Body,
			plain:   &note.DisplayBody,
			html:    &note.DisplayBodyHtml,
		})
	}

	h.mentions.apply(ctx, targets)
}

// applyNoteReferenceDisplayContent derives the display values for referenced
// Discord message content, which is chat text rather than a document.
func (h *NoteHandler) applyNoteReferenceDisplayContent(ctx context.Context, refs []*notespb.NoteMessageReference) {
	targets := make([]mentionDisplayTarget, 0, len(refs))
	for _, ref := range refs {
		if ref == nil {
			continue
		}

		ref.DisplayContent = ref.Content
		ref.DisplayContentHtml = ref.Content
		if ref.GuildId == "" {
			continue
		}

		targets = append(targets, mentionDisplayTarget{
			guildID: ref.GuildId,
			content: ref.Content,
			plain:   &ref.DisplayContent,
			html:    &ref.DisplayContentHtml,
		})
	}

	h.mentions.apply(ctx, targets)
}

// noteToProtoWithDisplay converts a note and resolves its mention display values.
func (h *NoteHandler) noteToProtoWithDisplay(ctx context.Context, note *entities.Note) *notespb.Note {
	proto := noteToProto(note)
	h.applyNoteDisplayBodies(ctx, []*notespb.Note{proto})
	return proto
}

// CreateNote creates a new note
func (h *NoteHandler) CreateNote(ctx context.Context, req *notespb.CreateNoteRequest) (*notespb.Note, error) {
	user, err := interceptors.GetUserFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user context not found")
	}

	// Validate title is not empty
	if strings.TrimSpace(req.Title) == "" {
		return nil, status.Error(codes.InvalidArgument, "note title cannot be empty")
	}

	// Validate body is not empty
	if strings.TrimSpace(req.Body) == "" {
		return nil, status.Error(codes.InvalidArgument, "note body cannot be empty")
	}

	note := &entities.Note{
		Title:       req.Title,
		Body:        req.Body,
		Tags:        req.Tags,
		AuthorID:    user.UserID,
		GuildID:     req.GuildId,
		ChannelID:   req.ChannelId,
		SourceMsgID: req.SourceMsgId,
	}

	created, err := h.noteService.CreateNote(ctx, note)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to create note: %v", err)
	}

	return h.noteToProtoWithDisplay(ctx, created), nil
}

// GetNote retrieves a note by ID
func (h *NoteHandler) GetNote(ctx context.Context, req *notespb.GetNoteRequest) (*notespb.Note, error) {
	userCtx, err := interceptors.GetUserFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user context not found")
	}

	scope, err := resolveReadScope(ctx, userCtx, h.discordUserRepo, h.log)
	if err != nil {
		return nil, err
	}
	userDiscordID := scope.memberDiscordID

	note, err := h.noteService.GetNote(ctx, req.Id, userDiscordID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "note not found")
		}
		return nil, status.Errorf(codes.Internal, "failed to get note: %v", err)
	}

	// Verify ownership - users can only access their own notes
	if note.AuthorID != userCtx.UserID {
		return nil, status.Error(codes.PermissionDenied, "you can only view your own notes")
	}

	return h.noteToProtoWithDisplay(ctx, note), nil
}

// UpdateNote updates an existing note
func (h *NoteHandler) UpdateNote(ctx context.Context, req *notespb.UpdateNoteRequest) (*notespb.Note, error) {
	user, err := interceptors.GetUserFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user context not found")
	}

	scope, err := resolveReadScope(ctx, user, h.discordUserRepo, h.log)
	if err != nil {
		return nil, err
	}
	userDiscordID := scope.memberDiscordID

	// Get existing note to verify ownership
	existing, err := h.noteService.GetNote(ctx, req.Id, userDiscordID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "note not found")
		}
		return nil, status.Errorf(codes.Internal, "failed to get note: %v", err)
	}

	if existing.AuthorID != user.UserID {
		return nil, status.Error(codes.PermissionDenied, "you can only update your own notes")
	}

	// Validate title is not empty
	if strings.TrimSpace(req.Title) == "" {
		return nil, status.Error(codes.InvalidArgument, "note title cannot be empty")
	}

	// Validate body is not empty
	if strings.TrimSpace(req.Body) == "" {
		return nil, status.Error(codes.InvalidArgument, "note body cannot be empty")
	}

	note := &entities.Note{
		ID:       req.Id,
		Title:    req.Title,
		Body:     req.Body,
		Tags:     req.Tags,
		AuthorID: user.UserID,
	}

	updated, err := h.noteService.UpdateNote(ctx, note, userDiscordID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to update note: %v", err)
	}

	return h.noteToProtoWithDisplay(ctx, updated), nil
}

// DeleteNote deletes a note
func (h *NoteHandler) DeleteNote(ctx context.Context, req *notespb.DeleteNoteRequest) (*commonpb.SuccessResponse, error) {
	user, err := interceptors.GetUserFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user context not found")
	}

	scope, err := resolveReadScope(ctx, user, h.discordUserRepo, h.log)
	if err != nil {
		return nil, err
	}
	userDiscordID := scope.memberDiscordID

	// Get existing note to verify ownership
	existing, err := h.noteService.GetNote(ctx, req.Id, userDiscordID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "note not found")
		}
		return nil, status.Errorf(codes.Internal, "failed to get note: %v", err)
	}

	if existing.AuthorID != user.UserID {
		return nil, status.Error(codes.PermissionDenied, "you can only delete your own notes")
	}

	if err := h.noteService.DeleteNote(ctx, req.Id, userDiscordID); err != nil {
		return nil, status.Errorf(codes.Internal, "failed to delete note: %v", err)
	}

	return &commonpb.SuccessResponse{Success: true}, nil
}

// ListNotes lists notes for the authenticated user
func (h *NoteHandler) ListNotes(ctx context.Context, req *notespb.ListNotesRequest) (*notespb.ListNotesResponse, error) {
	userCtx, err := interceptors.GetUserFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user context not found")
	}

	scope, err := resolveReadScope(ctx, userCtx, h.discordUserRepo, h.log)
	if err != nil {
		return nil, err
	}
	if err := scope.requireGuild("NoteService.ListNotes", req.GuildId); err != nil {
		return nil, err
	}
	userDiscordID := scope.memberDiscordID

	h.log.Debug("listing notes",
		slog.String("user_id", userCtx.UserID),
		slog.String("discord_id", userDiscordID),
		slog.String("guild_id", req.GuildId),
		slog.Int("limit", int(req.Limit)))

	limit := int(req.Limit)
	if limit == 0 {
		limit = 20
	}

	orderBy := req.OrderBy
	if orderBy == "" {
		orderBy = "created_at"
	}

	notes, total, err := h.noteService.ListNotes(ctx, userCtx.UserID, req.GuildId, req.Tags, int(req.Limit), int(req.Offset), req.OrderBy, req.Ascending, userDiscordID)
	if err != nil {
		h.log.Debug("list notes error",
			slog.String("error", err.Error()),
			slog.String("author_id", userCtx.UserID),
			slog.String("guild_id", req.GuildId))
		return nil, status.Errorf(codes.Internal, "failed to list notes: %v", err)
	}

	h.log.Debug("list notes result",
		slog.Int("total", total),
		slog.Int("returned", len(notes)),
		slog.String("author_id", userCtx.UserID))

	protoNotes := make([]*notespb.Note, len(notes))
	for i, note := range notes {
		protoNotes[i] = noteToProto(note)
	}
	h.applyNoteDisplayBodies(ctx, protoNotes)

	return &notespb.ListNotesResponse{
		Notes: protoNotes,
		Total: int32(total),
	}, nil
}

// SearchNotes searches notes by full-text query
func (h *NoteHandler) SearchNotes(ctx context.Context, req *notespb.SearchNotesRequest) (*notespb.SearchNotesResponse, error) {
	user, err := interceptors.GetUserFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user context not found")
	}

	scope, err := resolveReadScope(ctx, user, h.discordUserRepo, h.log)
	if err != nil {
		return nil, err
	}
	if err := scope.requireGuild("NoteService.SearchNotes", req.GuildId); err != nil {
		return nil, err
	}
	userDiscordID := scope.memberDiscordID

	limit := int(req.Limit)
	if limit == 0 {
		limit = 20
	}

	notes, total, err := h.noteService.SearchNotes(ctx, user.UserID, req.Query, req.GuildId, req.Tags, limit, int(req.Offset), userDiscordID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to search notes: %v", err)
	}

	protoNotes := make([]*notespb.Note, len(notes))
	for i, note := range notes {
		protoNotes[i] = noteToProto(note)
	}
	h.applyNoteDisplayBodies(ctx, protoNotes)

	return &notespb.SearchNotesResponse{
		Notes: protoNotes,
		Total: int32(total),
	}, nil
}

// noteToProto converts a domain note to protobuf
func noteToProto(note *entities.Note) *notespb.Note {
	return &notespb.Note{
		Id:              note.ID,
		Title:           note.Title,
		Body:            note.Body,
		Tags:            note.Tags,
		AuthorId:        note.AuthorID,
		AuthorUsername:  note.AuthorDisplayName, // Display name from user_display_names view
		GuildId:         note.GuildID,
		GuildName:       note.GuildName,
		ChannelId:       note.ChannelID,
		SourceMsgId:     note.SourceMsgID,
		SourceChannelId: note.SourceChannelID,
		CreatedAt:       timestamppb.New(note.CreatedAt),
		UpdatedAt:       timestamppb.New(note.UpdatedAt),
	}
}

// AddNoteMessageReference adds a Discord message reference to a note
func (h *NoteHandler) AddNoteMessageReference(ctx context.Context, req *notespb.AddNoteMessageReferenceRequest) (*notespb.NoteMessageReference, error) {
	user, err := interceptors.GetUserFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user context not found")
	}

	scope, err := resolveReadScope(ctx, user, h.discordUserRepo, h.log)
	if err != nil {
		return nil, err
	}
	if err := scope.requireGuild("NoteService.AddNoteMessageReference", req.GuildId); err != nil {
		return nil, err
	}
	userDiscordID := scope.memberDiscordID

	// Verify note ownership
	note, err := h.noteService.GetNote(ctx, req.NoteId, userDiscordID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "note not found")
		}
		return nil, status.Errorf(codes.Internal, "failed to get note: %v", err)
	}

	if note.AuthorID != user.UserID {
		return nil, status.Error(codes.PermissionDenied, "you can only add references to your own notes")
	}

	// Convert proto attachments to entity attachments
	attachments := make([]entities.AttachmentMetadata, len(req.Attachments))
	for i, att := range req.Attachments {
		attachments[i] = entities.AttachmentMetadata{
			URL:         att.Url,
			ContentType: att.ContentType,
			Filename:    att.Filename,
			Width:       int(att.Width),
			Height:      int(att.Height),
			Size:        att.Size,
		}
	}

	ref := &entities.NoteMessageReference{
		NoteID:            req.NoteId,
		MessageID:         req.MessageId,
		ChannelID:         req.ChannelId,
		GuildID:           req.GuildId,
		Content:           req.Content,
		AuthorID:          req.AuthorId,
		AuthorUsername:    req.AuthorUsername,
		AuthorDisplayName: req.AuthorDisplayName,
		MessageTimestamp:  req.MessageTimestamp.AsTime(),
		Attachments:       attachments,
	}

	created, err := h.noteService.AddMessageReference(ctx, ref, userDiscordID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to add message reference: %v", err)
	}

	protoRef := noteMessageReferenceToProto(created)
	h.applyNoteReferenceDisplayContent(ctx, []*notespb.NoteMessageReference{protoRef})
	return protoRef, nil
}

// ListNoteMessageReferences lists all message references for a note
func (h *NoteHandler) ListNoteMessageReferences(ctx context.Context, req *notespb.ListNoteMessageReferencesRequest) (*notespb.ListNoteMessageReferencesResponse, error) {
	user, err := interceptors.GetUserFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user context not found")
	}

	scope, err := resolveReadScope(ctx, user, h.discordUserRepo, h.log)
	if err != nil {
		return nil, err
	}
	userDiscordID := scope.memberDiscordID

	// Verify note ownership
	note, err := h.noteService.GetNote(ctx, req.NoteId, userDiscordID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, status.Error(codes.NotFound, "note not found")
		}
		return nil, status.Errorf(codes.Internal, "failed to get note: %v", err)
	}

	if note.AuthorID != user.UserID {
		return nil, status.Error(codes.PermissionDenied, "you can only view references for your own notes")
	}

	refs, err := h.noteService.ListMessageReferences(ctx, req.NoteId, userDiscordID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to list message references: %v", err)
	}

	protoRefs := make([]*notespb.NoteMessageReference, len(refs))
	for i, ref := range refs {
		protoRefs[i] = noteMessageReferenceToProto(ref)
	}
	h.applyNoteReferenceDisplayContent(ctx, protoRefs)

	return &notespb.ListNoteMessageReferencesResponse{
		References: protoRefs,
	}, nil
}

func (h *NoteHandler) AutocompleteNoteTitles(ctx context.Context, req *notespb.AutocompleteNoteTitlesRequest) (*notespb.AutocompleteNoteTitlesResponse, error) {
	user, err := interceptors.GetUserFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "user context not found")
	}

	// Get Discord ID for ACL filtering
	scope, err := resolveReadScope(ctx, user, h.discordUserRepo, h.log)
	if err != nil {
		return nil, err
	}
	if err := scope.requireGuild("NoteService.AutocompleteNoteTitles", req.GuildId); err != nil {
		return nil, err
	}
	userDiscordID := scope.memberDiscordID

	titles, err := h.noteService.AutocompleteNoteTitles(ctx, userDiscordID, req.GuildId)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to autocomplete note titles: %v", err)
	}

	suggestions := make([]*notespb.NoteTitleSuggestion, len(titles))
	for i, title := range titles {
		suggestions[i] = &notespb.NoteTitleSuggestion{
			Id:    title.ID,
			Title: title.Title,
		}
	}

	return &notespb.AutocompleteNoteTitlesResponse{
		Suggestions: suggestions,
	}, nil
}

// noteMessageReferenceToProto converts a domain note message reference to protobuf
func noteMessageReferenceToProto(ref *entities.NoteMessageReference) *notespb.NoteMessageReference {
	attachments := make([]*notespb.AttachmentMetadata, len(ref.Attachments))
	for i, att := range ref.Attachments {
		attachments[i] = &notespb.AttachmentMetadata{
			Url:         att.URL,
			ContentType: att.ContentType,
			Filename:    att.Filename,
			Width:       int32(att.Width),
			Height:      int32(att.Height),
			Size:        att.Size,
		}
	}

	// Compute Discord link if we have the required IDs
	discordLink := ""
	if ref.GuildID != "" && ref.ChannelID != "" && ref.MessageID != "" {
		discordLink = urlutil.DiscordMessageURL(ref.GuildID, ref.ChannelID, ref.MessageID)
	}

	return &notespb.NoteMessageReference{
		Id:                    ref.ID,
		NoteId:                ref.NoteID,
		MessageId:             ref.MessageID,
		ChannelId:             ref.ChannelID,
		GuildId:               ref.GuildID,
		Content:               ref.Content,
		AuthorId:              ref.AuthorID,
		AuthorUsername:        ref.AuthorUsername,
		AuthorDisplayName:     ref.AuthorDisplayName,
		AuthorGuildAvatarHash: ref.AuthorGuildAvatarHash,
		AuthorUserAvatarHash:  ref.AuthorUserAvatarHash,
		MessageTimestamp:      timestamppb.New(ref.MessageTimestamp),
		Attachments:           attachments,
		AddedAt:               timestamppb.New(ref.AddedAt),
		DiscordLink:           discordLink,
	}
}
