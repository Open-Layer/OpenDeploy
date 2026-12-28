-- The monitoring: how much the servers and their containers used, the alerts,
-- the health checks, and who receives the notifications. See
-- docs/adr/0015-monitoring-and-notifications.md.

-- What has a history: a server, or a container of one by its name.
CREATE TABLE usage_series (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    server_id    INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    -- Empty is the server itself.
    container    TEXT NOT NULL,
    -- What the server has, in bytes.
    memory_total INTEGER NOT NULL DEFAULT 0,
    disk_total   INTEGER NOT NULL DEFAULT 0,
    -- The moment of its last point.
    seen_at      INTEGER NOT NULL,
    UNIQUE (server_id, container)
) STRICT;

-- The moments are seconds since 1970, because there are many of them.
CREATE TABLE usage_points (
    series_id  INTEGER NOT NULL REFERENCES usage_series (id) ON DELETE CASCADE,
    -- How many minutes the point is of.
    span       INTEGER NOT NULL CHECK (span IN (1, 15)),
    at         INTEGER NOT NULL,
    cpu        REAL,
    cpu_max    REAL,
    memory     INTEGER,
    memory_max INTEGER,
    disk       INTEGER,
    PRIMARY KEY (series_id, span, at)
) STRICT, WITHOUT ROWID;

CREATE TABLE alerts (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    server_id   INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    kind        TEXT NOT NULL,
    -- What tells it apart from the others of its kind, and how people know it.
    subject_key TEXT NOT NULL,
    subject     TEXT NOT NULL,
    -- What it says, as the names and values of an object in JSON.
    facts       TEXT NOT NULL DEFAULT '{}',
    started_at  TEXT NOT NULL,
    ended_at    TEXT,
    -- The last time that it was sent to somebody.
    told_at     TEXT,
    silenced_by TEXT NOT NULL DEFAULT '',
    silenced_at TEXT
) STRICT;

-- Something has one open alert of each kind at most.
CREATE UNIQUE INDEX alerts_open ON alerts (server_id, kind, subject_key) WHERE ended_at IS NULL;
CREATE INDEX alerts_by_server ON alerts (server_id, id);

CREATE TABLE health_checks (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    server_id       INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    name            TEXT NOT NULL COLLATE NOCASE,
    kind            TEXT NOT NULL CHECK (kind IN ('http', 'tcp')),
    -- The address of a page, or a name and a port.
    target          TEXT NOT NULL,
    -- Minutes between two visits, and seconds that one can take.
    every           INTEGER NOT NULL CHECK (every BETWEEN 1 AND 1440),
    timeout         INTEGER NOT NULL CHECK (timeout BETWEEN 1 AND 20),
    -- The status that it has to have, or zero for any good one, and a text that
    -- the page has to have, or empty.
    status          INTEGER NOT NULL DEFAULT 0,
    text            TEXT NOT NULL DEFAULT '',
    -- Whether it accepts a certificate that nobody signed.
    any_certificate INTEGER NOT NULL DEFAULT 0 CHECK (any_certificate IN (0, 1)),
    -- How many times in a row it fails before there is an alert.
    tries           INTEGER NOT NULL DEFAULT 3 CHECK (tries BETWEEN 1 AND 10),
    enabled         INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    -- Whether its address is of a private network, and an administrator let it be
    -- visited.
    private         INTEGER NOT NULL DEFAULT 0 CHECK (private IN (0, 1)),
    -- How it is now. Empty is not known yet.
    state           TEXT NOT NULL DEFAULT '' CHECK (state IN ('', 'up', 'down')),
    problem         TEXT NOT NULL DEFAULT '',
    misses          INTEGER NOT NULL DEFAULT 0,
    took            INTEGER NOT NULL DEFAULT 0,
    answered        INTEGER NOT NULL DEFAULT 0,
    checked_at      TEXT,
    changed_at      TEXT,
    certificate_at  TEXT,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    UNIQUE (server_id, name)
) STRICT;

-- Each visit for one day, and each hour for a month.
CREATE TABLE health_points (
    check_id INTEGER NOT NULL REFERENCES health_checks (id) ON DELETE CASCADE,
    span     INTEGER NOT NULL CHECK (span IN (1, 60)),
    at       INTEGER NOT NULL,
    total    INTEGER NOT NULL,
    good     INTEGER NOT NULL,
    -- Milliseconds, of all the good ones together.
    took     INTEGER NOT NULL,
    PRIMARY KEY (check_id, span, at)
) STRICT, WITHOUT ROWID;

-- The ways to tell people.
CREATE TABLE notification_channels (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL UNIQUE COLLATE NOCASE,
    kind        TEXT NOT NULL CHECK (kind IN ('email', 'telegram', 'webhook')),
    enabled     INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    language    TEXT NOT NULL CHECK (language IN ('en', 'es')),
    -- The alerts that it receives, as a list in JSON. An empty one is all.
    kinds       TEXT NOT NULL DEFAULT '[]',
    all_servers INTEGER NOT NULL DEFAULT 1 CHECK (all_servers IN (0, 1)),
    -- What each kind needs, as an object in JSON.
    settings    TEXT NOT NULL DEFAULT '{}',
    -- The password, the token or the key of the signature, encrypted.
    secret      BLOB,
    -- Why the last message did not go out.
    problem     TEXT NOT NULL DEFAULT '',
    detail      TEXT NOT NULL DEFAULT '',
    failed_at   TEXT,
    sent_at     TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;

CREATE TABLE notification_channel_servers (
    channel_id INTEGER NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
    server_id  INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    PRIMARY KEY (channel_id, server_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX notification_channel_servers_by_server ON notification_channel_servers (server_id);

-- The messages that did not go out yet.
CREATE TABLE notification_queue (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    channel_id INTEGER NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
    message    TEXT NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    due_at     TEXT NOT NULL
) STRICT;

CREATE INDEX notification_queue_by_channel ON notification_queue (channel_id, id);

-- The audit log looks for the same problem of the last hour each time that there
-- is one.
CREATE INDEX audit_problems ON audit (username, at) WHERE outcome <> 'done';
