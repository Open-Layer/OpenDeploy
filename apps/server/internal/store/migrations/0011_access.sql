-- The second factor, the tokens of the API and the audit log. See
-- docs/adr/0016-second-factor-tokens-and-audit.md.

-- The second factor of who turned it on. The secret is encrypted with a key
-- that is not in the database. last_step is the last period of 30 seconds whose
-- code somebody used, because each code works once.
CREATE TABLE second_factors (
    user_id    INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    secret     BLOB NOT NULL,
    last_step  INTEGER NOT NULL,
    created_at TEXT NOT NULL
) STRICT;

-- The codes for whoever loses the phone. The table has only their hash, and each
-- one goes away when somebody uses it.
CREATE TABLE recovery_codes (
    user_id   INTEGER NOT NULL REFERENCES second_factors (user_id) ON DELETE CASCADE,
    code_hash BLOB NOT NULL,
    PRIMARY KEY (user_id, code_hash)
) STRICT, WITHOUT ROWID;

-- The tokens of the API. As with the sessions, who reads the database cannot use
-- one: it has only the hash, and the start of the token to tell it apart.
CREATE TABLE access_tokens (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         TEXT NOT NULL COLLATE NOCASE,
    token_hash   BLOB NOT NULL UNIQUE,
    start        TEXT NOT NULL,
    scope        TEXT NOT NULL CHECK (scope IN ('viewer', 'operator', 'all')),
    -- The only server that it reaches, or every one of its user.
    server_id    INTEGER REFERENCES servers (id) ON DELETE CASCADE,
    created_at   TEXT NOT NULL,
    expires_at   TEXT,
    last_used_at TEXT,
    last_remote  TEXT NOT NULL DEFAULT '',
    UNIQUE (user_id, name)
) STRICT;

CREATE INDEX access_tokens_by_server ON access_tokens (server_id);

-- What people did in the panel, and what it refused. The names are the ones of
-- that moment and not references, because the user or the server can be gone.
CREATE TABLE audit (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    at        TEXT NOT NULL,
    -- The same thing again and again, as a wrong password, is one row.
    last_at   TEXT NOT NULL,
    times     INTEGER NOT NULL DEFAULT 1,
    action    TEXT NOT NULL,
    outcome   TEXT NOT NULL CHECK (outcome IN ('done', 'refused', 'failed')),
    code      TEXT NOT NULL DEFAULT '',
    username  TEXT NOT NULL DEFAULT '',
    -- Without a session or a token, the username is only the one that somebody
    -- wrote.
    known     INTEGER NOT NULL CHECK (known IN (0, 1)),
    token     TEXT NOT NULL DEFAULT '',
    remote    TEXT NOT NULL DEFAULT '',
    server_id INTEGER NOT NULL DEFAULT 0,
    server    TEXT NOT NULL DEFAULT '',
    -- What it was about, as a list of names and values in JSON.
    facts     TEXT NOT NULL DEFAULT '[]'
) STRICT;

CREATE INDEX audit_by_moment ON audit (at);
CREATE INDEX audit_by_user ON audit (username, id);
CREATE INDEX audit_by_server ON audit (server_id, id);
CREATE INDEX audit_by_action ON audit (action, id);
