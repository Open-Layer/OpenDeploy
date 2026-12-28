-- A project groups what a server has: its stacks, and its containers that are
-- of no stack. They are named by their name, as everywhere in the panel, and
-- each one is in one project at most. See docs/adr/0020-projects.md.
CREATE TABLE projects (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    server_id   INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    name        TEXT NOT NULL COLLATE NOCASE,
    description TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    UNIQUE (server_id, name)
) STRICT;

CREATE TABLE project_items (
    server_id  INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('stack', 'container')),
    name       TEXT NOT NULL,
    project_id INTEGER NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    PRIMARY KEY (server_id, kind, name)
) STRICT, WITHOUT ROWID;

CREATE INDEX project_items_project ON project_items (project_id);
