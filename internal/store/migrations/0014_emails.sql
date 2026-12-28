-- A user logs in with its email. The ones of before keep their name here until
-- somebody writes their address. See docs/adr/0019-email-as-the-user.md.
ALTER TABLE users RENAME COLUMN username TO email;
