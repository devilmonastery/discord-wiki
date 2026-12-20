-- Guild isolation has to hold in stored data, not only in read queries. The previous
-- foreign keys proved each reference pointed at a guild that exists and at a page or
-- note that exists, but nothing tied the two together, so a reference could be written
-- against another guild's content.

-- Composite keys for the references to target. Both id columns are already unique on
-- their own, so these constraints cannot fail on existing rows.
ALTER TABLE wiki_pages
    ADD CONSTRAINT wiki_pages_id_guild_key UNIQUE (id, guild_id);

ALTER TABLE notes
    ADD CONSTRAINT notes_id_guild_key UNIQUE (id, guild_id);

ALTER TABLE wiki_message_references
    ADD CONSTRAINT wiki_message_references_page_guild_fkey
    FOREIGN KEY (wiki_page_id, guild_id) REFERENCES wiki_pages (id, guild_id);

ALTER TABLE note_message_references
    ADD CONSTRAINT note_message_references_note_guild_fkey
    FOREIGN KEY (note_id, guild_id) REFERENCES notes (id, guild_id);
