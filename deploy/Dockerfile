# The image of OpenDeploy: one static binary in an empty image. It is built from
# the root of the repository: docker build --file deploy/Dockerfile .
#
# See docs/adr/0007-distribution-as-a-container.md.

# The interface. Its build writes to apps/server/internal/webui/dist,
# which the binary embeds. Its files are the same for every platform, so this stage runs on
# the platform of the builder.
FROM --platform=$BUILDPLATFORM node:26-alpine@sha256:5f34ae846dc28d3666d2929d94301a3cf79ca946c36f467525ee869dfb171e33 AS web
WORKDIR /src/apps/web
COPY apps/web/package.json apps/web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY apps/web/ ./
RUN npm run build

# The binary. The SQLite driver is C code, so the build needs a C compiler.
# It links everything statically, because the final image has no libraries.
FROM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
RUN apk add --no-cache gcc musl-dev
WORKDIR /src/apps/server
COPY apps/server/go.mod apps/server/go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY apps/server/ ./
COPY --from=web /src/apps/server/internal/webui/dist/ internal/webui/dist/
ARG VERSION=dev
# The caches keep what the compiler already built, as SQLite, between builds
# on the same machine. They are not part of the image.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -trimpath \
        -tags "netgo osusergo sqlite_omit_load_extension" \
        -ldflags "-s -w -linkmode external -extldflags '-static' -X github.com/Open-Layer/OpenDeploy/apps/server/internal/version.Version=${VERSION}" \
        -o /out/opendeploy ./cmd/opendeploy
# The data directory belongs to the user of the panel. A new volume takes its
# owner and its permissions from here.
RUN mkdir -p /out/data && chown 10001:10001 /out/data && chmod 0700 /out/data

FROM scratch
ARG VERSION=dev
LABEL org.opencontainers.image.title="OpenDeploy" \
      org.opencontainers.image.description="Self-hosted panel to manage Docker" \
      org.opencontainers.image.source="https://github.com/Open-Layer/OpenDeploy" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.version="${VERSION}"
COPY LICENSE NOTICE THIRD_PARTY_NOTICES.txt /licenses/
# The authorities that say whether the certificate of another server is good,
# as the one of GitHub. They are the list of Mozilla, from Alpine.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/opendeploy /opendeploy
# The panel of before gives it to its server when somebody updates it with the
# button: see docs/adr/0033-update-the-panel.md.
COPY deploy/install.sh /install.sh
COPY --from=build --chown=10001:10001 /out/data /data
USER 10001:10001
ENV OPENDEPLOY_DATA_DIR=/data
VOLUME /data
EXPOSE 9700
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 CMD ["/opendeploy", "healthcheck"]
ENTRYPOINT ["/opendeploy"]
CMD ["serve"]
