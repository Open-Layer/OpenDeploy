# Changelog

All notable changes to this project will be documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project follows [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- Architecture decision records for the scope, the license, the stack, the architecture, the API, the security model, the distribution and the tests.
- Apache 2.0 license.
- Roadmap and progress checklist, in `docs/ROADMAP.md`.
- Skeleton of the panel: one binary that serves the API and the embedded interface over HTTPS, with a certificate that it creates.
- SQLite database with versioned migrations. The panel copies the database before an upgrade changes it.
- API contract in `docs/openapi.json`, produced by the code together with the TypeScript types of the interface.
- Interface with a side menu, light and dark themes, English and Spanish, and a layout for phones.
- Docker image and `deploy/compose.yaml`, with the installation guide in `deploy/README.md`.
- CI jobs for the binary, the interface and the image.
- First-run setup: the first administrator is created with a setup token that the panel writes to its log.
- Native authentication: passwords stored with Argon2id, sessions in a protected cookie, and waits after repeated failed logins.
- Users and three fixed roles: administrator, operator and viewer. The server checks the permission of every operation.
- Settings of each user: name, language, theme and password. The language and the theme follow the user to every browser.
- `opendeploy admin reset-password`, to recover the access of a user from the server.
- End-to-end tests in a real browser, on a computer and on a phone.
- Dashboard: the processor, the memory and the storage of the server in real time, and the counts of the resources of Docker.
- System: information about Docker Engine, its disk usage, its events in real time, and the cleanup of unused resources for administrators.
- Integration tests against a real Docker Engine.
