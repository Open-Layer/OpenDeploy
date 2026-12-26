# 0002 — Apache 2.0 license and reference policy

- Status: Accepted
- Date: 2026-12-26
- Approval: The maintainer chose Apache 2.0 and the copyright holder directly on 2026-12-26, without a decision issue.

## Context

The repository was public without a license, so nobody could legally use, modify or redistribute it. Other open source projects manage containers and deploy applications, with different licenses, and OpenDeploy must not include code that its own license does not allow.

## Options

- **Apache 2.0.** Permissive, with an explicit patent grant. It is the license of OpenSMS and Fast Actions in this organization.
- **MIT.** Permissive and shorter, without the patent grant.
- **AGPL 3.0.** It requires anyone who offers a modified version as a service to publish the changes. It reduces adoption inside companies.

## Decision

OpenDeploy is licensed under Apache 2.0.

- The root `LICENSE` file is the unmodified official text.
- The root `NOTICE` file names the product and its copyright holder, Grupo EFE, S.A.
- OpenDeploy is an independent implementation. It is not a fork of another project.

**References to other projects**

- Allowed: using other products, observing their behavior, reading their public documentation and listing their features.
- Not allowed: copying, translating or adapting source code, layouts, texts, icons or other resources from projects with a copyleft, non-commercial or source-available license. This includes the output of AI tools that received that code as input.
- Code from a project with a permissive license can be adapted only with maintainer approval. Its original notices are preserved and its origin is recorded in `NOTICE`.

**Dependencies**

- Accepted: Apache 2.0, MIT, BSD, ISC and public domain.
- Case by case, with maintainer approval: MPL 2.0 and LGPL.
- Rejected: GPL, AGPL, and non-commercial or source-available licenses.

[ADR 0003](0003-technology-stack-and-dependencies.md) lists the dependencies and why each one exists.

## Consequences

- Anyone can use, modify and redistribute OpenDeploy, also in closed products.
- The image contains third-party code, so every release includes the license notices of its dependencies.
- Reviewers check the license of each new dependency and the origin of adapted code.
