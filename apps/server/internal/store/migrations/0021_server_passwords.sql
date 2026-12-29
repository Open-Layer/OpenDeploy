-- The password of the user of SSH, encrypted with the key of the panel. It is null
-- when the panel enters the server with its own key. See
-- docs/adr/0031-password-of-ssh.md.
ALTER TABLE servers ADD COLUMN password BLOB;
