# Releases

How a maintainer prepares a version of OpenDeploy, checks it and publishes it. The decisions are in [ADR 0007](adr/0007-distribution-as-a-container.md) and [ADR 0008](adr/0008-testing-strategy-and-ci.md).

A version is an image for `linux/amd64` and another one for `linux/arm64`. The release workflow builds them and publishes nothing.

> **Pending:** the registry where the images are published. No version can be published until the maintainers choose it and record it in an ADR.

## Prepare the version

In a pull request:

1. Choose the number with [Semantic Versioning](https://semver.org/).
2. In `CHANGELOG.md`, move what is in `Unreleased` to the new version, with its date: `## [0.1.0] - 2026-12-31`. The release workflow reads the number from there.
3. Write the same number in `version`, in `apps/web/package.json`, and run `npm install --package-lock-only` in `apps/web`. Write it too in `ContractVersion`, in `apps/server/internal/api/api.go`, and run `make generate`.
4. Run `make notices`. If `THIRD_PARTY_NOTICES.txt` changes, check that the [license policy](adr/0002-license-and-reference-policy.md) accepts what is new.
5. Run `make check`, `make audit` and `make e2e`. On a disposable machine, run also `make integration`, `make integration-ssh` and `make e2e` with Docker.
6. Check that `docs/ROADMAP.md` says what the version includes.

## Build the images

1. When the pull request is in `main`, and its CI passes, start the workflow:

   ```bash
   gh workflow run release.yml -R Open-Layer/OpenDeploy
   ```

2. Download the files of the run. GitHub deletes them after 30 days.

   ```bash
   gh run download -R Open-Layer/OpenDeploy --pattern 'opendeploy-*'
   ```

## Check them

CI cannot prove what happens on every server, so each version is installed on a clean one before it is published.

1. Check the files, in the directory of each platform:

   ```bash
   sha256sum --check *.sha256
   ```

2. On a clean server with Docker, load the image:

   ```bash
   docker load --input opendeploy-0.1.0-linux-amd64.tar.gz
   ```

3. Follow [deploy/README.md](../deploy/README.md) with the source code of the version and its number in `OPENDEPLOY_VERSION`. Use `--no-build` in place of `--build`, so the panel is the image that you loaded.
4. Upgrade a panel of the previous version, and go back to it.
5. Use the panel: create a container, read its logs, open its terminal, and delete it. Deploy a stack, update it, and delete it.
6. Install every template of the catalog, on a disposable machine: `make templates`. Their images change on their own. If a newer version of one of them exists, change its template first.

## Publish

Only a maintainer publishes, and after all of the above.

1. Create the tag of the commit that the workflow built, as `v0.1.0`.
2. Publish the images in the registry, when it exists.
3. Create the release in GitHub, with the text of `CHANGELOG.md` and the `sha256` files.

If a version has a serious problem, publish a new one that fixes it. Never replace the image or the tag of a version that somebody can have.
