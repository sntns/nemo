# syntax=docker/dockerfile:1

# gill, the installer in the image of every bundle that nemo builds. Built from
# the root of the repository: docker build -f next/build/gill/Dockerfile .
FROM --platform=$BUILDPLATFORM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Declared after the download, so that both architectures share its layer.
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/cnab/app/run ./next/cmd/gill && \
    ln -s /cnab/app/run /out/gill

# Root, so that it can use the Docker socket the runtime mounts.
FROM gcr.io/distroless/static-debian12
LABEL org.opencontainers.image.title="gill" \
      org.opencontainers.image.description="The installer of nemo bundles: deploys their compose project with Compose or Swarm" \
      org.opencontainers.image.source="https://github.com/sntns/nemo" \
      org.opencontainers.image.licenses="Apache-2.0"
# /cnab/app/run for CNAB, and /gill for the drivers and the nodes of a Swarm.
COPY --from=build /out/ /
CMD ["/cnab/app/run"]
