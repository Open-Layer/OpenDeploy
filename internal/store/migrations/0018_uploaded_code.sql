-- The code of a stack can be one that somebody uploaded, without a repository.
-- See docs/adr/0024-code-without-git.md.

CREATE TABLE new_stack_repositories (
    stack_id    INTEGER PRIMARY KEY REFERENCES stacks (id) ON DELETE CASCADE,
    account_id  INTEGER REFERENCES git_accounts (id) ON DELETE SET NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('github', 'gitlab', 'gitea', 'upload')),
    address     TEXT NOT NULL,
    repository  TEXT NOT NULL,
    branch      TEXT NOT NULL,
    folder      TEXT NOT NULL DEFAULT '',
    -- The Compose file of the code, or nothing when the panel has it.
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
    -- The last commit of the branch, or the last code, that the panel tried to
    -- deploy.
    seen        TEXT NOT NULL DEFAULT '',
    CHECK ((hook IS NULL) = (hook_secret IS NULL)),
    -- Nobody pushes to code that somebody uploads.
    CHECK (kind <> 'upload' OR (account_id IS NULL AND address = '' AND repository = '' AND branch = '' AND hook IS NULL))
) STRICT;

INSERT INTO new_stack_repositories (stack_id, account_id, kind, address, repository, branch, folder, file, builder, hook, hook_url, hook_secret, hook_id, hook_any, seen)
SELECT stack_id, account_id, kind, address, repository, branch, folder, file, builder, hook, hook_url, hook_secret, hook_id, hook_any, seen FROM stack_repositories;

DROP TABLE stack_repositories;
ALTER TABLE new_stack_repositories RENAME TO stack_repositories;

CREATE INDEX stack_repositories_by_account ON stack_repositories (account_id);
