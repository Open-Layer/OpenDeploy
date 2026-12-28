-- A session has two halves: the token, which is in a cookie, and the key,
-- which only the pages of the panel have. A browser sends a cookie to every
-- port of a server, so other applications there can receive the first half.
-- The table has the hash of both.
--
-- The sessions of before have no key, so their users log in again.
DELETE FROM sessions;
ALTER TABLE sessions ADD COLUMN key_hash BLOB NOT NULL DEFAULT x'';
