# Build on the runner's own platform and cross-compile: the final stage
# only copies files, so no emulation is needed for other architectures.
FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/niuet ./cmd/niuet
# Mount points owned by the runtime user, so a new named volume mounted on
# /data, /run/niuet or /run/niuet-mcp (the sockets' folders) inherits that
# ownership.
RUN mkdir -p /out/data /out/backups /out/run/niuet /out/run/niuet-mcp

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/niuet /usr/local/bin/niuet
COPY --from=build --chown=nonroot:nonroot /out/data /data
COPY --from=build --chown=nonroot:nonroot /out/backups /backups
COPY --from=build --chown=nonroot:nonroot /out/run /run
USER nonroot:nonroot
# The app trusts Tailscale-User-Login, so it listens only on the socket
# Serve proxies to, never on a port (no EXPOSE): a container started
# without NIUET_ADDR still has nothing to publish.
ENV NIUET_ADDR=unix:/run/niuet/niuet.sock
HEALTHCHECK --interval=60s --timeout=5s CMD ["niuet", "healthcheck"]
ENTRYPOINT ["niuet"]
CMD ["serve"]
