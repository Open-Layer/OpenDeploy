-- A token can be only for the sandboxes, as the one of an agent of artificial
-- intelligence. See docs/adr/0022-sandboxes.md.

CREATE TABLE new_access_tokens (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         TEXT NOT NULL COLLATE NOCASE,
    token_hash   BLOB NOT NULL UNIQUE,
    start        TEXT NOT NULL,
    scope        TEXT NOT NULL CHECK (scope IN ('sandboxes', 'viewer', 'operator', 'all')),
    -- The only server that it reaches, or every one of its user.
    server_id    INTEGER REFERENCES servers (id) ON DELETE CASCADE,
    created_at   TEXT NOT NULL,
    expires_at   TEXT,
    last_used_at TEXT,
    last_remote  TEXT NOT NULL DEFAULT '',
    UNIQUE (user_id, name)
) STRICT;

INSERT INTO new_access_tokens (id, user_id, name, token_hash, start, scope, server_id, created_at, expires_at, last_used_at, last_remote)
SELECT id, user_id, name, token_hash, start, scope, server_id, created_at, expires_at, last_used_at, last_remote FROM access_tokens;

DROP TABLE access_tokens;
ALTER TABLE new_access_tokens RENAME TO access_tokens;

CREATE INDEX access_tokens_by_server ON access_tokens (server_id);
