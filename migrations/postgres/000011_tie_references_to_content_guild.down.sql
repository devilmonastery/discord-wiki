ALTER TABLE wiki_message_references DROP CONSTRAINT IF EXISTS wiki_message_references_page_guild_fkey;
ALTER TABLE note_message_references DROP CONSTRAINT IF EXISTS note_message_references_note_guild_fkey;
ALTER TABLE wiki_pages DROP CONSTRAINT IF EXISTS wiki_pages_id_guild_key;
ALTER TABLE notes DROP CONSTRAINT IF EXISTS notes_id_guild_key;
