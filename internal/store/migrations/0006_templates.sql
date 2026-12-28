-- The templates that the administrators write for the catalog. The ones of the
-- project are files of the binary. See docs/adr/0010-application-catalog.md.
--
-- The file is plain text, as the one of a stack.
CREATE TABLE templates (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL UNIQUE COLLATE NOCASE,
    file       TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
) STRICT;
