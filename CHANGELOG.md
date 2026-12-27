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
