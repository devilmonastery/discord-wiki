package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/gosimple/slug"
	"github.com/lib/pq"

	"github.com/devilmonastery/hivemind/internal/domain/entities"
	"github.com/devilmonastery/hivemind/internal/domain/repositories"
	"github.com/devilmonastery/hivemind/internal/pkg/idgen"
	"github.com/devilmonastery/hivemind/internal/pkg/metrics"
)

type wikiPageRepository struct {
	db        *sql.DB
	titleRepo repositories.WikiTitleRepository
	log       *slog.Logger
}

// NewWikiPageRepository creates a new PostgreSQL wiki page repository
func NewWikiPageRepository(db *sql.DB, titleRepo repositories.WikiTitleRepository) repositories.WikiPageRepository {
	return &wikiPageRepository{
		db:        db,
		titleRepo: titleRepo,
		log:       slog.Default().With(slog.String("repo", "wiki_page")),
	}
}

func (r *wikiPageRepository) Create(ctx context.Context, page *entities.WikiPage) error {
	start := time.Now()
	var err error
	defer func() {
		metrics.RecordDBOperation("wiki_page", "create", time.Since(start), 1, err)
	}()

	if page.ID == "" {
		page.ID = idgen.GenerateID()
	}
	page.CreatedAt = time.Now()
	page.UpdatedAt = time.Now()

	// Generate slug from title
	page.Slug = slug.Make(page.Title)

	// Create the page
	query := `
		INSERT INTO wiki_pages (id, title, body, author_id, guild_id, channel_id, channel_name, tags, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`
	r.log.Debug("creating wiki page",
		slog.String("id", page.ID),
		slog.String("title", page.Title),
		slog.String("guild_id", page.GuildID),
		slog.String("author_id", page.AuthorID))
	_, err = r.db.ExecContext(ctx, query,
		page.ID, page.Title, page.Body, page.AuthorID, page.GuildID,
		nullString(page.ChannelID), "", pq.Array(page.Tags),
		page.CreatedAt, page.UpdatedAt,
	)
	if err != nil {
		return err
	}

	// Create canonical wiki_title entry
	wikiTitle := &entities.WikiTitle{
		GuildID:      page.GuildID,
		DisplayTitle: page.Title,
		PageSlug:     page.Slug,
		PageID:       page.ID,
		IsCanonical:  true,
		CreatedAt:    page.CreatedAt,
	}

	err = r.titleRepo.Create(ctx, wikiTitle)
	return err
}

func (r *wikiPageRepository) GetByID(ctx context.Context, id string, userDiscordID string) (*entities.WikiPage, error) {
	start := time.Now()
	var err error
	defer func() {
		metrics.RecordDBOperation("wiki_page", "get_by_id", time.Since(start), -1, err)
	}()

	r.log.Debug("getting wiki page by id",
		slog.String("id", id),
		slog.String("user_discord_id", userDiscordID))

	// Build query with optional ACL check via guild_members JOIN
	query := `
		SELECT wp.id, wp.title, wp.body, wp.author_id, wp.guild_id, dg.guild_name, wp.channel_id, wp.tags, wp.created_at, wp.updated_at, wp.deleted_at,
		       udn.display_name
		FROM wiki_pages wp
		LEFT JOIN discord_guilds dg ON wp.guild_id = dg.guild_id
		LEFT JOIN users u ON wp.author_id = u.id
		LEFT JOIN discord_users du ON u.id = du.user_id
		LEFT JOIN user_display_names udn ON du.discord_id = udn.discord_id AND wp.guild_id = udn.guild_id
	`

	// Add ACL check if userDiscordID provided (non-admin)
	if userDiscordID != "" {
		query += `
			INNER JOIN guild_members gm ON wp.guild_id = gm.guild_id AND gm.discord_id = $2
		`
	}

	query += `
		WHERE wp.id = $1 AND wp.deleted_at IS NULL
	`

	page := &entities.WikiPage{}
	var tags pq.StringArray
	var channelID, guildName, authorDisplayName sql.NullString
	var deletedAt sql.NullTime

	if userDiscordID != "" {
		err = r.db.QueryRowContext(ctx, query, id, userDiscordID).Scan(
			&page.ID, &page.Title, &page.Body, &page.AuthorID, &page.GuildID, &guildName,
			&channelID, &tags, &page.CreatedAt, &page.UpdatedAt, &deletedAt,
			&authorDisplayName,
		)
	} else {
		err = r.db.QueryRowContext(ctx, query, id).Scan(
			&page.ID, &page.Title, &page.Body, &page.AuthorID, &page.GuildID, &guildName,
			&channelID, &tags, &page.CreatedAt, &page.UpdatedAt, &deletedAt,
			&authorDisplayName,
		)
	}
	if err == sql.ErrNoRows {
		err = fmt.Errorf("wiki page not found: %s", id)
		return nil, err
	}
	if err != nil {
		return nil, err
	}

	page.ChannelID = channelID.String
	page.GuildName = guildName.String
	page.AuthorDisplayName = authorDisplayName.String
	page.Tags = tags
	page.Slug = slug.Make(page.Title)
	if deletedAt.Valid {
		page.DeletedAt = &deletedAt.Time
	}

	return page, nil
}

func (r *wikiPageRepository) GetByGuildAndSlug(ctx context.Context, guildID, pageSlug string, userDiscordID string) (*entities.WikiPage, error) {
	start := time.Now()
	var err error
	defer func() {
		metrics.RecordDBOperation("wiki_page", "get_by_guild_and_slug", time.Since(start), -1, err)
	}()

	// Normalize slug for lookup
	titleSlug := slug.Make(pageSlug)

	// Look up the title (canonical or alias) in wiki_titles
	wikiTitle, err := r.titleRepo.GetByGuildAndSlug(ctx, guildID, titleSlug)
	if err != nil {
		return nil, err
	}
	if wikiTitle == nil {
		return nil, nil // Title not found
	}

	// Get the page by ID (with ACL check)
	var page *entities.WikiPage
	page, err = r.GetByID(ctx, wikiTitle.PageID, userDiscordID)
	if err != nil {
		return nil, err
	}

	// Populate the Title and Slug fields
	// Always use the canonical title's slug, not the accessed alias
	if page != nil {
		// Get the canonical title for this page
		canonicalTitle, err := r.titleRepo.GetCanonicalTitle(ctx, page.ID)
		if err != nil {
			return nil, err
		}
		if canonicalTitle == nil {
			return nil, fmt.Errorf("page %s has no canonical title", page.ID)
		}

		page.Title = canonicalTitle.DisplayTitle
		page.Slug = canonicalTitle.PageSlug
	}

	return page, nil
}

func (r *wikiPageRepository) Update(ctx context.Context, page *entities.WikiPage) error {
	start := time.Now()
	var err error
	var rowsAffected int64
	defer func() {
		metrics.RecordDBOperation("wiki_page", "update", time.Since(start), rowsAffected, err)
	}()

	page.UpdatedAt = time.Now()

	r.log.Debug("updating wiki page",
		slog.String("id", page.ID),
		slog.String("title", page.Title))

	query := `
		UPDATE wiki_pages
		SET title = $2, body = $3, tags = $4, updated_at = $5
		WHERE id = $1 AND deleted_at IS NULL
	`
	result, err := r.db.ExecContext(ctx, query,
		page.ID, page.Title, page.Body, pq.Array(page.Tags), page.UpdatedAt,
	)
	if err != nil {
		return err
	}

	rowsAffected, err = result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		err = fmt.Errorf("wiki page not found: %s", page.ID)
		return err
	}

	return nil
}

func (r *wikiPageRepository) Delete(ctx context.Context, id string) error {
	start := time.Now()
	var err error
	var rowsAffected int64
	defer func() {
		metrics.RecordDBOperation("wiki_page", "delete", time.Since(start), rowsAffected, err)
	}()

	r.log.Debug("deleting wiki page", slog.String("id", id))

	query := `
		UPDATE wiki_pages
		SET deleted_at = $2
		WHERE id = $1 AND deleted_at IS NULL
	`
	result, err := r.db.ExecContext(ctx, query, id, time.Now())
	if err != nil {
		return err
	}

	rowsAffected, err = result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		err = fmt.Errorf("wiki page not found: %s", id)
		return err
	}

	return nil
}

func (r *wikiPageRepository) List(ctx context.Context, guildID string, limit, offset int, orderBy string, ascending bool, userDiscordID string) ([]*entities.WikiPage, int, error) {
	start := time.Now()
	var err error
	var rowCount int64
	defer func() {
		metrics.RecordDBOperation("wiki_page", "list", time.Since(start), rowCount, err)
	}()

	if limit <= 0 {
		limit = 50
	}

	// Validate orderBy
	validOrderBy := map[string]bool{
		"created_at": true,
		"updated_at": true,
		"title":      true,
	}
	if !validOrderBy[orderBy] {
		orderBy = "created_at"
	}

	direction := "DESC"
	if ascending {
		direction = "ASC"
	}

	// Build WHERE clause and FROM clause
	fromClause := "wiki_pages wp"
	whereClause := "wp.deleted_at IS NULL"
	args := []interface{}{}
	argCount := 0

	// Add ACL filter if userDiscordID provided (non-admin)
	if userDiscordID != "" {
		fromClause += " INNER JOIN guild_members gm ON wp.guild_id = gm.guild_id"
		argCount++
		whereClause += fmt.Sprintf(" AND gm.discord_id = $%d", argCount)
		args = append(args, userDiscordID)
	}

	// Add guild filter if specified
	if guildID != "" {
		argCount++
		whereClause += fmt.Sprintf(" AND wp.guild_id = $%d", argCount)
		args = append(args, guildID)
	}

	// Get total count
	var total int
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE %s", fromClause, whereClause)
	r.log.Debug("counting wiki pages for list",
		slog.String("guild_id", guildID),
		slog.String("user_discord_id", userDiscordID),
		slog.String("query", countQuery))
	if err2 := r.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err2 != nil {
		err = err2
		return nil, 0, err
	}

	// Get pages with canonical slug from wiki_titles
	query := fmt.Sprintf(`
		SELECT wp.id, wt.display_title, wp.body, wp.author_id, wp.guild_id, dg.guild_name, wp.channel_id, wp.tags, wp.created_at, wp.updated_at, wt.page_slug,
		       udn.display_name
		FROM %s
		LEFT JOIN discord_guilds dg ON wp.guild_id = dg.guild_id
		LEFT JOIN wiki_titles wt ON wp.id = wt.page_id AND wt.is_canonical = TRUE
		LEFT JOIN users u ON wp.author_id = u.id
		LEFT JOIN discord_users du ON u.id = du.user_id
		LEFT JOIN user_display_names udn ON du.discord_id = udn.discord_id AND wp.guild_id = udn.guild_id
		WHERE %s
		ORDER BY wp.%s %s
		LIMIT $%d OFFSET $%d
	`, fromClause, whereClause, orderBy, direction, argCount+1, argCount+2)

	args = append(args, limit, offset)
	r.log.Debug("selecting wiki pages for list",
		slog.String("query", query),
		slog.Int("limit", limit),
		slog.Int("offset", offset))
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	pages := []*entities.WikiPage{}
	for rows.Next() {
		page := &entities.WikiPage{}
		var tags pq.StringArray
		var guildName, channelID, authorDisplayName sql.NullString
		var pageSlug sql.NullString

		err := rows.Scan(
			&page.ID, &page.Title, &page.Body, &page.AuthorID, &page.GuildID, &guildName,
			&channelID, &tags, &page.CreatedAt, &page.UpdatedAt, &pageSlug,
			&authorDisplayName,
		)
		if err != nil {
			return nil, 0, err
		}

		page.GuildName = guildName.String
		page.ChannelID = channelID.String
		page.AuthorDisplayName = authorDisplayName.String
		page.Tags = tags
		if pageSlug.Valid {
			page.Slug = pageSlug.String
		} else {
			// Fallback if wiki_titles entry missing
			page.Slug = slug.Make(page.Title)
		}
		pages = append(pages, page)
	}

	rowCount = int64(len(pages))
	return pages, total, nil
}

func (r *wikiPageRepository) Search(ctx context.Context, guildID, query string, tags []string, limit, offset int, userDiscordID string) ([]*entities.WikiPage, int, error) {
	start := time.Now()
	var err error
	var rowCount int64
	defer func() {
		metrics.RecordDBOperation("wiki_page", "search", time.Since(start), rowCount, err)
	}()

	if limit <= 0 {
		limit = 10
	}

	// Build FROM clause and search conditions
	fromClause := "wiki_pages wp"
	conditions := []string{"wp.deleted_at IS NULL"}
	args := []interface{}{}
	argCount := 0

	// Add ACL filter if userDiscordID provided (non-admin)
	if userDiscordID != "" {
		fromClause += " INNER JOIN guild_members gm ON wp.guild_id = gm.guild_id"
		argCount++
		conditions = append(conditions, fmt.Sprintf("gm.discord_id = $%d", argCount))
		args = append(args, userDiscordID)
	}

	// Add guild filter if specified
	if guildID != "" {
		argCount++
		conditions = append(conditions, fmt.Sprintf("wp.guild_id = $%d", argCount))
		args = append(args, guildID)
	}

	// Semantic search: when a query is provided, restrict to pages that have an
	// embedding and rank them by cosine distance to the query embedding (computed
	// in-DB). The query text is embedded in the ranked query below, not here.
	if query != "" {
		conditions = append(conditions, "wp.embedding IS NOT NULL")
	}

	// Tag filtering
	if len(tags) > 0 {
		argCount++
		conditions = append(conditions, fmt.Sprintf("wp.tags && $%d", argCount))
		args = append(args, pq.Array(tags))
	}

	whereClause := strings.Join(conditions, " AND ")

	// Get total count (does not need the query embedding)
	var total int
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE %s", fromClause, whereClause)
	r.log.Debug("counting wiki pages for search",
		slog.String("guild_id", guildID),
		slog.String("user_discord_id", userDiscordID),
		slog.String("search_query", query),
		slog.Any("tags", tags),
		slog.String("count_query", countQuery))
	if err2 := r.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err2 != nil {
		err = err2
		return nil, 0, err
	}

	// Build the ranked query. searchArgs extends the count args with the query
	// text (embedded in a MATERIALIZED CTE so inference runs once) and pagination.
	// score is cosine similarity (1 - cosine distance): higher is more relevant.
	// Note: on small per-guild corpora the planner may seq-scan rather than use the
	// HNSW index; precompute the query vector as a bind param if this ever scales.
	searchArgs := append([]interface{}{}, args...)
	orderByClause := "wp.created_at DESC"
	scoreExpr := "0::double precision"
	cteClause := ""
	if query != "" {
		searchArgs = append(searchArgs, query)
		qIdx := len(searchArgs)
		cteClause = fmt.Sprintf("WITH q AS MATERIALIZED (SELECT embed_text('embed_anything', 'sentence-transformers/all-MiniLM-L6-v2', $%d) AS v)\n", qIdx)
		scoreExpr = "(1 - (wp.embedding <=> (SELECT v FROM q)))::double precision"
		orderByClause = "wp.embedding <=> (SELECT v FROM q) ASC"
	}
	limitIdx := len(searchArgs) + 1
	offsetIdx := len(searchArgs) + 2
	searchArgs = append(searchArgs, limit, offset)

	searchQuery := fmt.Sprintf(`%s
		SELECT wp.id, wt.display_title, wp.body, wp.author_id, wp.guild_id, dg.guild_name, wp.channel_id, wp.tags, wp.created_at, wp.updated_at, wt.page_slug,
		       udn.display_name, %s AS score
		FROM %s
		LEFT JOIN discord_guilds dg ON wp.guild_id = dg.guild_id
		LEFT JOIN wiki_titles wt ON wp.id = wt.page_id AND wt.is_canonical = TRUE
		LEFT JOIN users u ON wp.author_id = u.id
		LEFT JOIN discord_users du ON u.id = du.user_id
		LEFT JOIN user_display_names udn ON du.discord_id = udn.discord_id AND wp.guild_id = udn.guild_id
		WHERE %s
		ORDER BY %s
		LIMIT $%d OFFSET $%d
	`, cteClause, scoreExpr, fromClause, whereClause, orderByClause, limitIdx, offsetIdx)

	r.log.Debug("selecting wiki pages for search",
		slog.String("select_query", searchQuery),
		slog.Int("limit", limit),
		slog.Int("offset", offset))
	rows, err := r.db.QueryContext(ctx, searchQuery, searchArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	pages := []*entities.WikiPage{}
	for rows.Next() {
		page := &entities.WikiPage{}
		var tagArray pq.StringArray
		var channelID, guildName, authorDisplayName sql.NullString
		var pageSlug sql.NullString
		var score sql.NullFloat64

		err := rows.Scan(
			&page.ID, &page.Title, &page.Body, &page.AuthorID, &page.GuildID,
			&guildName, &channelID, &tagArray, &page.CreatedAt, &page.UpdatedAt, &pageSlug,
			&authorDisplayName, &score,
		)
		if err != nil {
			return nil, 0, err
		}

		page.ChannelID = channelID.String
		page.GuildName = guildName.String
		page.AuthorDisplayName = authorDisplayName.String
		page.Tags = tagArray
		page.Score = score.Float64
		if pageSlug.Valid {
			page.Slug = pageSlug.String
		} else {
			// Fallback if wiki_titles entry missing
			page.Slug = slug.Make(page.Title)
		}
		pages = append(pages, page)
	}

	rowCount = int64(len(pages))
	return pages, total, nil
}

// GetTitlesForGuild returns only ID, Title, and Slug for all pages in a guild (lightweight for autocomplete)
func (r *wikiPageRepository) GetTitlesForGuild(ctx context.Context, guildID string) ([]struct {
	ID    string
	Title string
	Slug  string
}, error,
) {
	start := time.Now()
	var err error
	var rowCount int64
	defer func() {
		metrics.RecordDBOperation("wiki_page", "get_titles_for_guild", time.Since(start), rowCount, err)
	}()

	r.log.Debug("getting titles for guild", slog.String("guild_id", guildID))

	query := `
		SELECT wp.id, wt.display_title, wt.page_slug
		FROM wiki_pages wp
		LEFT JOIN wiki_titles wt ON wp.id = wt.page_id AND wt.is_canonical = TRUE
		WHERE wp.guild_id = $1 AND wp.deleted_at IS NULL
		ORDER BY wp.updated_at DESC
	`

	rows, err := r.db.QueryContext(ctx, query, guildID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var titles []struct {
		ID    string
		Title string
		Slug  string
	}
	for rows.Next() {
		var t struct {
			ID    string
			Title string
			Slug  string
		}
		var titleStr, slugStr sql.NullString
		if err := rows.Scan(&t.ID, &titleStr, &slugStr); err != nil {
			return nil, err
		}
		t.Title = titleStr.String
		if slugStr.Valid {
			t.Slug = slugStr.String
		} else {
			// Fallback if wiki_titles entry missing
			t.Slug = slug.Make(t.Title)
		}
		titles = append(titles, t)
	}

	rowCount = int64(len(titles))
	err = rows.Err()
	return titles, err
}

func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{Valid: false}
	}
	return sql.NullString{String: s, Valid: true}
}
