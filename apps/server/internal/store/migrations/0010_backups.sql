-- The backups: where they go, what each one has and when it runs, and what
-- happened with each one. See docs/adr/0014-backups.md.

-- A place where copies go.
CREATE TABLE backup_places (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL UNIQUE COLLATE NOCASE,
    kind       TEXT NOT NULL CHECK (kind IN ('ssh', 'rsync', 'folder', 's3')),
    -- The only server that can use it. Null is every server.
    server_id  INTEGER REFERENCES servers (id) ON DELETE CASCADE,
    -- The other server, or the address of the storage.
    address    TEXT NOT NULL DEFAULT '',
    port       INTEGER NOT NULL DEFAULT 0 CHECK (port BETWEEN 0 AND 65535),
    -- The user, or the public one of the two keys of the storage.
    username   TEXT NOT NULL DEFAULT '',
    -- The module of rsync, or the bucket.
    area       TEXT NOT NULL DEFAULT '',
    region     TEXT NOT NULL DEFAULT '',
    path       TEXT NOT NULL DEFAULT '',
    -- The password or the private key, encrypted.
    secret     BLOB,
    -- The public half of the key of SSH, and the one of the other server.
    public     TEXT NOT NULL DEFAULT '',
    host_key   TEXT NOT NULL DEFAULT '',
    -- What the place can keep of each file, as its test found.
    keeps      TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;

-- What is copied from a server, where it goes and when.
CREATE TABLE backup_plans (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    server_id   INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    name        TEXT NOT NULL COLLATE NOCASE,
    -- Its folder in every place. It never changes.
    folder      TEXT NOT NULL UNIQUE,
    kind        TEXT NOT NULL CHECK (kind IN ('volumes', 'stack', 'server', 'panel')),
    stack       TEXT NOT NULL DEFAULT '',
    -- A list in JSON.
    volumes     TEXT NOT NULL DEFAULT '[]',
    mode        TEXT NOT NULL CHECK (mode IN ('versions', 'mirror')),
    keep        INTEGER NOT NULL CHECK (keep BETWEEN 1 AND 1000),
    -- What rsync does not copy, as a list in JSON, how fast it goes in KiB each
    -- second, or zero, and whether it compresses what it sends.
    exclude     TEXT NOT NULL DEFAULT '[]',
    bandwidth   INTEGER NOT NULL DEFAULT 0 CHECK (bandwidth >= 0),
    compress    INTEGER NOT NULL DEFAULT 0 CHECK (compress IN (0, 1)),
    -- Whether it stops the containers that use the volumes.
    stop        INTEGER NOT NULL DEFAULT 0 CHECK (stop IN (0, 1)),
    enabled     INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    -- Empty is only by hand.
    every       TEXT NOT NULL DEFAULT '' CHECK (every IN ('', 'hour', 'day', 'week', 'month')),
    minute      INTEGER NOT NULL DEFAULT 0 CHECK (minute BETWEEN 0 AND 59),
    hour        INTEGER NOT NULL DEFAULT 0 CHECK (hour BETWEEN 0 AND 23),
    -- Zero is Sunday.
    weekday     INTEGER NOT NULL DEFAULT 0 CHECK (weekday BETWEEN 0 AND 6),
    day         INTEGER NOT NULL DEFAULT 1 CHECK (day BETWEEN 1 AND 31),
    zone        TEXT NOT NULL DEFAULT 'UTC',
    due_at      TEXT,
    -- Whether whoever wrote it could copy what has access to the server.
    host_access INTEGER NOT NULL DEFAULT 0 CHECK (host_access IN (0, 1)),
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    UNIQUE (server_id, name)
) STRICT;

CREATE TABLE backup_plan_places (
    plan_id  INTEGER NOT NULL REFERENCES backup_plans (id) ON DELETE CASCADE,
    place_id INTEGER NOT NULL REFERENCES backup_places (id),
    PRIMARY KEY (plan_id, place_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX backup_plan_places_by_place ON backup_plan_places (place_id);

-- Each copy in each place, and each restoration.
CREATE TABLE backup_runs (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    server_id   INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    action      TEXT NOT NULL CHECK (action IN ('copy', 'restore')),
    -- The copy that a restoration is of.
    source_id   INTEGER REFERENCES backup_runs (id) ON DELETE SET NULL,
    plan_id     INTEGER REFERENCES backup_plans (id) ON DELETE SET NULL,
    place_id    INTEGER REFERENCES backup_places (id) ON DELETE SET NULL,
    -- They stay when the plan or the place are gone.
    plan_name   TEXT NOT NULL,
    place_name  TEXT NOT NULL,
    folder      TEXT NOT NULL,
    stamp       TEXT NOT NULL,
    kind        TEXT NOT NULL,
    origin      TEXT NOT NULL CHECK (origin IN ('person', 'schedule', 'search')),
    username    TEXT NOT NULL DEFAULT '',
    state       TEXT NOT NULL CHECK (state IN ('waiting', 'running', 'done', 'failed', 'canceled')),
    -- Whether the place has something of it.
    kept        INTEGER NOT NULL DEFAULT 0 CHECK (kept IN (0, 1)),
    -- As the one of a plan. A copy that somebody found in a place has it, so
    -- only an administrator restores it.
    host_access INTEGER NOT NULL DEFAULT 0 CHECK (host_access IN (0, 1)),
    problem     TEXT NOT NULL DEFAULT '',
    detail      TEXT NOT NULL DEFAULT '',
    -- The bytes of the data, and the ones that had to be sent.
    size        INTEGER NOT NULL DEFAULT 0,
    sent        INTEGER NOT NULL DEFAULT 0,
    -- What the copy has, or what the restoration writes, in JSON.
    content     TEXT NOT NULL DEFAULT '{}',
    -- The containers that it stopped and did not start yet, in JSON.
    stopped     TEXT NOT NULL DEFAULT '[]',
    created_at  TEXT NOT NULL,
    started_at  TEXT,
    ended_at    TEXT
) STRICT;

CREATE INDEX backup_runs_by_server ON backup_runs (server_id, created_at, id);
CREATE INDEX backup_runs_by_place ON backup_runs (place_id, folder, stamp);
CREATE INDEX backup_runs_by_plan ON backup_runs (plan_id);
CREATE INDEX backup_runs_by_source ON backup_runs (source_id);

-- The volumes whose last restoration did not end well. They have a part of a
-- copy, so nobody copies them. Whoever deletes that restoration from the
-- history says that they are good.
CREATE TABLE backup_half_restored (
    server_id INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    volume    TEXT NOT NULL,
    run_id    INTEGER NOT NULL REFERENCES backup_runs (id) ON DELETE CASCADE,
    PRIMARY KEY (server_id, volume)
) STRICT, WITHOUT ROWID;

CREATE INDEX backup_half_restored_by_run ON backup_half_restored (run_id);
