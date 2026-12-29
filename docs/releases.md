# Releases

How a maintainer prepares a version of OpenDeploy, checks it and publishes it. The decisions are in [ADR 0007](adr/0007-distribution-as-a-container.md), [ADR 0008](adr/0008-testing-strategy-and-ci.md) and [ADR 0026](adr/0026-installer.md).

A version is an image for `linux/amd64` and another one for `linux/arm64`, in `ghcr.io/open-layer/opendeploy`.

## Prepare the version

In a pull request:

1. Choose the number with [Semantic Versioning](https://semver.org/).
2. In `CHANGELOG.md`, move what is in `Unreleased` to the new version, with its date: `## [0.1.0] - 2026-12-31`. The release workflow reads the number from there.
3. Write the same number in `version`, in `apps/web/package.json`, and run `npm install --package-lock-only` in `apps/web`. Write it too in `ContractVersion`, in `apps/server/internal/api/api.go`, and run `make generate`.
4. Run `make notices`. If `THIRD_PARTY_NOTICES.txt` changes, check that the [license policy](adr/0002-license-and-reference-policy.md) accepts what is new.
5. Run `make check`, `make audit` and `make e2e`. On a disposable machine, run also `make install-test`, `make integration`, `make integration-ssh`, `make integration-podman` and `make e2e` with Docker.
6. Run the end-to-end tests with the engines of Firefox and Safari, which `npx playwright install firefox webkit` downloads in `apps/web`: `ODTEST_BROWSER=firefox make e2e` and `ODTEST_BROWSER=webkit make e2e`. If something of the [requirements](../deploy/README.md#requirements) changed, change also `apps/website/src/requirements.ts`.
7. Check that `docs/ROADMAP.md` says what the version includes.

8. If the interface changed much, take the images of the website again with `make shots`.

## Check it before publishing

CI cannot prove what happens on every server, so each version is installed on a clean one before it is published.

1. Build the image from the commit of the version, on a clean server with Docker, and install it with the script:

   ```bash
   make image VERSION=1.0.0 IMAGE=opendeploy:1.0.0 && sudo sh deploy/install.sh --image opendeploy --version 1.0.0
   ```

2. Upgrade a panel of the previous version, and go back to it.
3. Use the panel: create a container, read its logs, open its terminal, and delete it. Deploy a stack, update it, and delete it.
4. Install every template of the catalog, on a disposable machine: `make templates`. Their images change on their own. If a newer version of one of them exists, change its template first.

## Publish

Only a maintainer publishes, and after all of the above. When the pull request is in `main`, and its CI passes, start the workflow:

```bash
gh workflow run release.yml -R Open-Layer/OpenDeploy
```

It builds each image in its own processor and installs it with the script. When both work, it gives them the name of the version, and `latest` when the version is a final one. Then it installs the published image without a password, as anybody does. From that moment, the script of the website installs this version.

**The first time**, the last job fails when the package is private. A maintainer makes it public in GitHub, in **Package settings**, **Change visibility**, and runs that job again.

Then create the tag of the commit that the workflow built, as `v1.0.0`, and the release in GitHub, with the text of `CHANGELOG.md`.

If a version has a serious problem, publish a new one that fixes it. The workflow refuses to publish a version again: never replace the image or the tag of one that somebody can have.
