-- The panel makes a network for each project, and this is its name. It is empty
-- for a project of before, and for one that was created without the engine. See
-- docs/adr/0020-projects.md.
ALTER TABLE projects ADD COLUMN network TEXT NOT NULL DEFAULT '';
