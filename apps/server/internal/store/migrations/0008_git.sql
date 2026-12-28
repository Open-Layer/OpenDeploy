-- The stacks whose code comes from a Git repository. See
-- docs/adr/0012-deployments-from-git.md.
--
-- An account enters a server of repositories. Its token is encrypted with a
-- key that is not in the database. One without a token only sees what is
-- public there.
CREATE TABLE git_accounts (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL UNIQUE COLLATE NOCASE,
    kind       TEXT NOT NULL CHECK (kind IN ('github', 'gitlab', 'gitea')),
    address    TEXT NOT NULL,
    -- Whose the token is.
    login      TEXT NOT NULL DEFAULT '',
    secret     BLOB,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    CHECK ((login = '') = (secret IS NULL))
) STRICT;

-- Where the code of a stack is. Without an account, it is a public repository.
CREATE TABLE stack_repositories (
    stack_id    INTEGER PRIMARY KEY REFERENCES stacks (id) ON DELETE CASCADE,
    account_id  INTEGER REFERENCES git_accounts (id) ON DELETE SET NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('github', 'gitlab', 'gitea')),
    address     TEXT NOT NULL,
    repository  TEXT NOT NULL,
    branch      TEXT NOT NULL,
    folder      TEXT NOT NULL DEFAULT '',
    -- The Compose file of the repository, or nothing when the panel has it.
    file        TEXT NOT NULL DEFAULT '',
    -- What builds without a Dockerfile, or nothing for the one of the panel.
    builder     TEXT NOT NULL DEFAULT '',
    -- The webhook: the random part of its address, the whole address, its
    -- secret, encrypted, and its identifier in the server when the panel
    -- created it there.
    hook        TEXT UNIQUE,
    hook_url    TEXT NOT NULL DEFAULT '',
    hook_secret BLOB,
    hook_id     TEXT NOT NULL DEFAULT '',
    -- Whether that server accepts the certificate that the panel makes.
    hook_any    INTEGER NOT NULL DEFAULT 0,
    -- The last commit of the branch that the panel tried to deploy, so an old
    -- notice changes nothing.
    seen        TEXT NOT NULL DEFAULT '',
    CHECK ((hook IS NULL) = (hook_secret IS NULL))
) STRICT;

CREATE INDEX stack_repositories_by_account ON stack_repositories (account_id);

-- The deployments of those stacks. Each one has what it needs to go back to it.
CREATE TABLE stack_releases (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    stack_id       INTEGER NOT NULL REFERENCES stacks (id) ON DELETE CASCADE,
    number         INTEGER NOT NULL,
    state          TEXT NOT NULL CHECK (state IN ('deploying', 'deployed', 'failed', 'interrupted')),
    -- Why it failed, as JSON.
    problem        TEXT NOT NULL DEFAULT '',
    origin         TEXT NOT NULL CHECK (origin IN ('person', 'push', 'rollback')),
    -- Who started it, and which one it goes back to.
    username       TEXT NOT NULL DEFAULT '',
    goes_back      INTEGER NOT NULL DEFAULT 0,
    branch         TEXT NOT NULL DEFAULT '',
    commit_hash    TEXT NOT NULL DEFAULT '',
    commit_message TEXT NOT NULL DEFAULT '',
    commit_author  TEXT NOT NULL DEFAULT '',
    commit_at      TEXT,
    file           TEXT NOT NULL DEFAULT '',
    variables      TEXT NOT NULL DEFAULT '',
    -- The images that the panel built, as JSON.
    images         TEXT NOT NULL DEFAULT '[]',
    -- What the builds wrote.
    log            TEXT NOT NULL DEFAULT '',
    started_at     TEXT NOT NULL,
    finished_at    TEXT,
    UNIQUE (stack_id, number)
) STRICT;
