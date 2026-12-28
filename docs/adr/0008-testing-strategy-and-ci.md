# 0008 — Testing strategy and CI/CD

- Status: Accepted
- Date: 2026-12-26
- Approval: The maintainer approved this decision directly on 2026-12-26, without a decision issue.

## Context

The maintainer requires unit, integration and end-to-end tests, GitHub Actions for CI/CD and Conventional Commits. Before this decision, CI only ran the governance and secret scanning workflows of the organization.

Tests that manage real containers can damage what runs on a machine, and `AGENTS.md` forbids access to production infrastructure without authorization.

## Options

- **Only unit tests with a simulated Docker.** Fast and safe, but they do not prove that the panel works with a real Docker Engine.
- **Three levels.** Unit tests with a simulated Docker, integration tests with a real one, and end-to-end tests in a browser against the complete panel.

## Decision

**Levels**

1. **Unit tests** run without Docker and without network. The code reaches Docker through an interface, and the tests replace it. They cover the access control, the sessions, the encryption, the migrations and each handler of the API.
2. **Integration tests** use a real Docker Engine. They only run when they are asked for, with the `integration` build tag. Since v0.4.0 they run twice: with Docker, and through a real OpenSSH, as if that Docker were the one of another server ([ADR 0011](0011-several-servers.md)).
3. **End-to-end tests** drive a real browser with Playwright against a panel started for the test, with an empty data directory. When there is a Docker, some of them use a second server, a container that has its own SSH and Docker.

**Safeguards**

- Integration and end-to-end tests run only on a disposable machine or on a CI runner, never on a server that runs something else.
- Every resource that a test creates carries the label `io.opendeploy.test`, and the tests only change or delete resources with it. The tests of prune are the exception, which is why they need a disposable machine.
- Test data uses invented names, and credentials created for the test. The repository holds no real credentials.

**Checks that do not depend on a person**

- A test goes through every operation of the API and fails if one has no permission ([ADR 0006](0006-security-model.md)).
- A test fails if `docs/openapi.json` is not the document that the code produces ([ADR 0005](0005-rest-api-contract.md)).
- A test fails if a text exists in one language and not in the other.

**CI on every pull request**

- Backend: format, `go vet`, build, unit tests with the race detector, and a scan of known vulnerabilities.
- Interface: type check, unit tests and build.
- Image: build of the `Dockerfile`, then the integration and end-to-end tests against it on the runner.
- The existing governance and secret scanning workflows.

The workflows use only the official actions of GitHub and the reusable workflows of the organization, pinned by commit.

**Releases**

- A release workflow, started by hand, builds the image of the version that is in `main`. It publishes nothing by itself ([ADR 0007](0007-distribution-as-a-container.md)).
- Commits and the titles of pull requests follow Conventional Commits. The changelog follows Keep a Changelog.

## Consequences

- CI cannot prove every difference between versions of Docker, so each release is also installed on a clean server by following `deploy/README.md`.
- The end-to-end tests are the slowest part of CI.
- The checks are added to `.github/workflows/ci.yml` together with the project skeleton.
