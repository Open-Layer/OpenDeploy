-- The stacks: applications of several containers that a Compose file
-- describes. The file and its variables are plain text, by decision of the
-- maintainer. See docs/adr/0009-docker-compose.md.
--
-- Each stack has the text that somebody wrote last, the one that is deployed,
-- and the one that was deployed before, to go back to it. They are the same
-- when the last deployment worked.
CREATE TABLE stacks (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    name               TEXT NOT NULL UNIQUE,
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
    CHECK ((deployed_at IS NULL) = (deployed_file IS NULL) AND (deployed_at IS NULL) = (deployed_variables IS NULL)),
    CHECK ((previous_at IS NULL) = (previous_file IS NULL) AND (previous_at IS NULL) = (previous_variables IS NULL))
) STRICT;
