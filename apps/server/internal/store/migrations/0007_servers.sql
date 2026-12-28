-- The servers that the panel manages. See docs/adr/0011-several-servers.md.
--
-- The first one is the server of the panel, which it reaches through its
-- socket: it has no address, and no name until somebody gives it one.
CREATE TABLE servers (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL UNIQUE COLLATE NOCASE,
    address    TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
    port       INTEGER NOT NULL DEFAULT 0 CHECK (port BETWEEN 0 AND 65535),
    username   TEXT NOT NULL DEFAULT '',
    -- A list, as JSON.
    tags       TEXT NOT NULL DEFAULT '[]',
    -- The key that the server showed the first time, as SSH writes it.
    host_key   TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE (address, port),
    CHECK ((id = 1) = (address = '')),
    CHECK ((address = '') = (port = 0) AND (address = '') = (username = '') AND (address = '') = (host_key = ''))
) STRICT;

INSERT INTO servers (id, name, created_at, updated_at)
VALUES (1, '', strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), strftime('%Y-%m-%dT%H:%M:%fZ', 'now'));

-- The key that the panel enters the other servers with. Its private half is
-- encrypted with a key that is not in the database.
CREATE TABLE server_key (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    public     TEXT NOT NULL,
    secret     BLOB NOT NULL,
    created_at TEXT NOT NULL
) STRICT;

-- What each user can do on each server. An administrator is one of the whole
-- panel, and has no rows here. Whoever has no row for a server does not see
-- it. The users of before keep their role on the server of the panel.
CREATE TABLE server_roles (
    user_id   INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    server_id INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    role      TEXT NOT NULL CHECK (role IN ('operator', 'viewer')),
    PRIMARY KEY (user_id, server_id)
) STRICT, WITHOUT ROWID;

CREATE INDEX server_roles_by_server ON server_roles (server_id);

INSERT INTO server_roles (user_id, server_id, role) SELECT id, 1, role FROM users WHERE role <> 'admin';

ALTER TABLE users ADD COLUMN admin INTEGER NOT NULL DEFAULT 0 CHECK (admin IN (0, 1));
UPDATE users SET admin = 1 WHERE role = 'admin';
ALTER TABLE users DROP COLUMN role;

-- A stack is of one server, and another server can have one with its name.
CREATE TABLE new_stacks (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    server_id          INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    name               TEXT NOT NULL,
    file               TEXT NOT NULL,
    variables          TEXT NOT NULL,
    state              TEXT NOT NULL CHECK (state IN ('deploying', 'deployed', 'failed', 'interrupted')),
    -- Why the last deployment failed, as JSON.
    problem            TEXT NOT NULL DEFAULT '',
    started_at         TEXT NOT NULL,
    finished_at        TEXT,
    deployed_file      TEXT,
    deployed_variables TEXT,
    deployed_at        TEXT,
    previous_file      TEXT,
    previous_variables TEXT,
    previous_at        TEXT,
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL,
    UNIQUE (server_id, name),
    CHECK ((deployed_at IS NULL) = (deployed_file IS NULL) AND (deployed_at IS NULL) = (deployed_variables IS NULL)),
    CHECK ((previous_at IS NULL) = (previous_file IS NULL) AND (previous_at IS NULL) = (previous_variables IS NULL))
) STRICT;

INSERT INTO new_stacks (id, server_id, name, file, variables, state, problem, started_at, finished_at,
    deployed_file, deployed_variables, deployed_at, previous_file, previous_variables, previous_at, created_at, updated_at)
SELECT id, 1, name, file, variables, state, problem, started_at, finished_at,
    deployed_file, deployed_variables, deployed_at, previous_file, previous_variables, previous_at, created_at, updated_at
FROM stacks;

DROP TABLE stacks;
ALTER TABLE new_stacks RENAME TO stacks;

-- A registry is for every server, when it has none, or for one. The address
-- "localhost" is another registry on each server, so it is always of one. The
-- package registries has the same rule. Here, every address of IPv6 that starts
-- with zero is one of them, and every number that does not have four parts from 1
-- on: no other server has such an address.
CREATE TABLE new_registries (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL UNIQUE COLLATE NOCASE,
    address    TEXT NOT NULL,
    server_id  INTEGER REFERENCES servers (id) ON DELETE CASCADE,
    username   TEXT NOT NULL DEFAULT '',
    secret     BLOB,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    CHECK ((username = '') = (secret IS NULL))
) STRICT;

INSERT INTO new_registries (id, name, address, server_id, username, secret, created_at, updated_at)
SELECT id, name, address,
    CASE
        WHEN address LIKE '[:%' OR address LIKE '[0%' THEN 1
        WHEN host IN ('localhost', 'localhost4', 'localhost6', 'ip6-localhost', 'ip6-loopback') OR host LIKE '%.localhost' THEN 1
        WHEN host GLOB 'localhost.localdomain*' OR host GLOB 'localhost[46].localdomain*' THEN 1
        WHEN host NOT GLOB '*[^0-9.]*' AND (host NOT GLOB '*.*.*.*' OR host GLOB '127.*' OR host GLOB '0*' OR host GLOB '*.0[0-9]*') THEN 1
        WHEN host GLOB '*0x*' AND host NOT GLOB '*[^0-9a-fx.]*' THEN 1
    END,
    username, secret, created_at, updated_at
FROM (SELECT *, CASE instr(address, ':') WHEN 0 THEN address ELSE substr(address, 1, instr(address, ':') - 1) END AS host FROM registries);

DROP TABLE registries;
ALTER TABLE new_registries RENAME TO registries;

CREATE UNIQUE INDEX registries_by_place ON registries (address, IFNULL(server_id, 0));
