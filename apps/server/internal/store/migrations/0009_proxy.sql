-- The proxy of each server, and the domains of its applications. See
-- docs/adr/0013-domains-and-certificates.md.
--
-- A server without a row has no proxy.
CREATE TABLE proxies (
    server_id      INTEGER PRIMARY KEY REFERENCES servers (id) ON DELETE CASCADE,
    -- The address of the server where it listens, or nothing for all of them.
    address        TEXT NOT NULL DEFAULT '',
    http_port      INTEGER NOT NULL CHECK (http_port BETWEEN 1 AND 65535),
    https_port     INTEGER NOT NULL CHECK (https_port BETWEEN 1 AND 65535 AND https_port <> http_port),
    -- Who signs the certificates, or nothing for Let's Encrypt, and the
    -- certificate that proves who it is when nobody else knows it.
    authority      TEXT NOT NULL DEFAULT '',
    authority_root TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL,
    CHECK (authority <> '' OR authority_root = '')
) STRICT;

-- The certificates that people bring. The key is encrypted with a key that is
-- not in the database.
CREATE TABLE certificates (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    server_id   INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    -- The names that it is good for, as JSON.
    names       TEXT NOT NULL,
    issuer      TEXT NOT NULL DEFAULT '',
    chain       TEXT NOT NULL,
    secret      BLOB NOT NULL,
    starts_at   TEXT NOT NULL,
    ends_at     TEXT NOT NULL,
    -- As the one of a domain.
    host_access INTEGER NOT NULL DEFAULT 0 CHECK (host_access IN (0, 1)),
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
) STRICT;

CREATE INDEX certificates_by_server ON certificates (server_id);

CREATE TABLE domains (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    server_id      INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    host           TEXT NOT NULL,
    kind           TEXT NOT NULL CHECK (kind IN ('service', 'container', 'panel', 'redirect')),
    stack          TEXT NOT NULL DEFAULT '',
    service        TEXT NOT NULL DEFAULT '',
    container      TEXT NOT NULL DEFAULT '',
    port           INTEGER NOT NULL DEFAULT 0 CHECK (port BETWEEN 0 AND 65535),
    -- The domain that it sends to.
    redirect       TEXT NOT NULL DEFAULT '',
    tls            TEXT NOT NULL CHECK (tls IN ('automatic', 'own', 'internal', 'none')),
    certificate_id INTEGER REFERENCES certificates (id),
    -- Whether whoever wrote it could give a name to an application with access
    -- to the server.
    host_access    INTEGER NOT NULL DEFAULT 0 CHECK (host_access IN (0, 1)),
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL,
    UNIQUE (server_id, host),
    CHECK ((kind = 'service') = (stack <> '') AND (kind = 'service') = (service <> '')),
    CHECK ((kind = 'container') = (container <> '') AND (kind = 'redirect') = (redirect <> '')),
    CHECK ((kind IN ('service', 'container')) = (port > 0)),
    CHECK ((tls = 'own') = (certificate_id IS NOT NULL)),
    CHECK (kind <> 'panel' OR (server_id = 1 AND tls <> 'none'))
) STRICT;

CREATE INDEX domains_by_certificate ON domains (certificate_id);

-- The names that the panel had. The browsers keep its session for them, so an
-- operator cannot give one to another application.
CREATE TABLE panel_names (
    host       TEXT PRIMARY KEY,
    created_at TEXT NOT NULL
) STRICT, WITHOUT ROWID;

-- The ports where the proxy received them. An operator cannot publish an
-- application there either, also when the proxy is off.
CREATE TABLE panel_ports (
    port INTEGER PRIMARY KEY CHECK (port BETWEEN 1 AND 65535)
) STRICT;
