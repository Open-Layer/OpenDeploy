-- Whether a token of an administrator that only operates can also restart a whole
-- server. The ones of before cannot. See docs/adr/0040-more-tools-for-the-agents.md.
ALTER TABLE access_tokens ADD COLUMN can_restart INTEGER NOT NULL DEFAULT 0 CHECK (can_restart IN (0, 1));
