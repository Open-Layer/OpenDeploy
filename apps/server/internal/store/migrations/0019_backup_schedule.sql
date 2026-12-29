-- When a backup runs, as a line of cron with five fields, in UTC. The ones that
-- somebody wrote with v1.0.0 have none, and go on with their old columns. See
-- docs/adr/0028-one-file-backups.md.
ALTER TABLE backup_plans ADD COLUMN schedule TEXT NOT NULL DEFAULT '';

-- What the requests to a storage of S3 also have, as "--s3-storage-class
-- STANDARD_IA". A list in JSON.
ALTER TABLE backup_places ADD COLUMN flags TEXT NOT NULL DEFAULT '[]';
