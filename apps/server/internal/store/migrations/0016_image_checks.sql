-- What the registry of an image answered when the panel asked for the one that
-- has a name now. digests is a list separated by spaces, and it stays when the
-- next question fails. See docs/adr/0021-image-updates.md.
CREATE TABLE image_checks (
    server_id  INTEGER NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    image      TEXT NOT NULL,
    digests    TEXT NOT NULL,
    problem    TEXT NOT NULL,
    checked_at TEXT NOT NULL,
    PRIMARY KEY (server_id, image)
) STRICT, WITHOUT ROWID;
