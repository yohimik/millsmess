FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS build
ARG TARGETARCH
ENV GOARCH=$TARGETARCH
WORKDIR /src
COPY go.mod go.sum go.work go.work.sum ./
COPY pkg/ pkg/
# The build context includes all workspace manifests and just this service's source.
COPY services/ services/
RUN sed -i -E '/^([[:space:]]*|require )github[.]com\/yohimik\/millsmess\/(pkg|services)\//d' \
    go.mod pkg/*/go.mod pkg/adapters/*/go.mod services/*/go.mod

COPY examples/classroom/ examples/classroom/
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /mme ./examples/classroom

FROM debian:trixie-slim
# Recording workers pipe native Pion parts through FFmpeg only when configured.
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates ffmpeg \
    && rm -rf /var/lib/apt/lists/*
USER 65532:65532
EXPOSE 8080

COPY --from=build /mme /mme
ENTRYPOINT ["/mme", "-listen", ":8080"]
