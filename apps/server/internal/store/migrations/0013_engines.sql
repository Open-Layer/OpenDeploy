-- Which engine a server has: Docker, or Podman. See docs/adr/0017-podman.md.
--
-- It is where the engine listens on the server, and one of the places that the
-- package remote knows. It is empty for the server of the panel, and for a
-- server whose engine nobody has found yet: the panel stores the first one that
-- it can use, and does not change it by itself after that.
ALTER TABLE servers ADD COLUMN socket TEXT NOT NULL DEFAULT '';

-- Until now, every stack was in Docker.
UPDATE servers SET socket = '/var/run/docker.sock'
WHERE id <> 1 AND EXISTS (SELECT 1 FROM stacks WHERE stacks.server_id = servers.id);
