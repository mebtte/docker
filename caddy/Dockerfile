ARG CADDY_VERSION=2.11.9
FROM --platform=$BUILDPLATFORM caddy:${CADDY_VERSION}-builder AS builder

COPY basic-auth-cooldown /src/basic-auth-cooldown
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    cd /src/basic-auth-cooldown && go test ./...

ARG TARGETOS
ARG TARGETARCH
# Cross-compile on the native builder using the CADDY_VERSION set by the base image.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOOS="$TARGETOS" GOARCH="$TARGETARCH" CGO_ENABLED=0 \
    xcaddy build --with github.com/mebtte/docker/caddy/basic-auth-cooldown=/src/basic-auth-cooldown

FROM caddy:${CADDY_VERSION}
COPY --from=builder /usr/bin/caddy /usr/bin/caddy

# Verify the embedded Caddy and exercise Basic Auth on each target architecture.
RUN test "$(caddy version | cut -d ' ' -f 1)" = "${CADDY_VERSION}" \
    && caddy list-modules --skip-standard | grep -Fxq 'http.handlers.basic_auth_cooldown'
# Give each platform's HTTP tests their own loopback ports.
RUN --network=none \
    --mount=type=bind,source=test-basic-auth-cooldown.sh,target=/test-basic-auth-cooldown.sh \
    --mount=type=tmpfs,target=/tmp \
    XDG_CONFIG_HOME=/tmp/config XDG_DATA_HOME=/tmp/data sh /test-basic-auth-cooldown.sh

LABEL org.opencontainers.image.title="caddy" \
    org.opencontainers.image.authors="mebtte<hi@mebtte.com>" \
    org.opencontainers.image.source="https://github.com/mebtte/docker"

CMD ["caddy", "run", "--config", "/etc/caddy/Caddyfile", "--adapter", "caddyfile-cooldown"]
