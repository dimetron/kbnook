# syntax=docker/dockerfile:1

# The build stage always runs on the builder's own architecture and
# cross-compiles for the target, so a multi-arch build needs no emulation.
FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETOS TARGETARCH
# The release version, reported by `kbnook --version`. Empty for local builds.
ARG VERSION=
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/kbnook ./cmd/kbnook
# The runtime image has no shell to create the data directory with.
RUN mkdir /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/kbnook /usr/local/bin/kbnook
COPY --from=build --chown=nonroot:nonroot /out/data /data
# In a container the server is a network service: Streamable HTTP on 8080,
# notebooks on the /data volume. Set KBNOOK_DATA=s3://bucket/prefix for S3.
ENV KBNOOK_HTTP=:8080 \
    KBNOOK_DATA=/data
EXPOSE 8080
VOLUME /data
ENTRYPOINT ["/usr/local/bin/kbnook"]
