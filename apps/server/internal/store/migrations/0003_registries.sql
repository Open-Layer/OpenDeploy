-- The registries that the images come from. A public one has no credentials.
-- The secret is encrypted with a key that is not in the database.
CREATE TABLE registries (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL UNIQUE COLLATE NOCASE,
    address    TEXT NOT NULL UNIQUE,
    username   TEXT NOT NULL DEFAULT '',
    secret     BLOB,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    CHECK ((username = '') = (secret IS NULL))
) STRICT;
