FROM --platform=$BUILDPLATFORM node:26.15.1-trixie-slim AS workspace
WORKDIR /src
COPY go.mod ./
COPY pkg/ pkg/
COPY scripts/workspace.ts scripts/
RUN node scripts/workspace.ts

FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS source
ARG TARGETARCH
ENV GOARCH=$TARGETARCH
WORKDIR /src
COPY go.mod go.sum go.work go.work.sum ./
COPY --from=workspace /src/.dispat/workspace .dispat/workspace
ENV GOFLAGS=-overlay=/src/.dispat/workspace/overlay.json
COPY pkg/ pkg/
COPY engine/wasm/embed.go engine/wasm/
COPY engine/wasm/dist/index.js engine/wasm/dist/
COPY internal/ internal/
COPY services/ services/
COPY clients/typescript/embed.go clients/typescript/
COPY clients/typescript/dist/index.js clients/typescript/dist/

# The stock targets never copy a game or its browser assets.
FROM source AS inspector-build
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /mme ./services/inspector/cmd/inspector

FROM source AS socket-build
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /mme ./services/socket/cmd/socket

FROM source AS game
ARG GAME_DIR
COPY ${GAME_DIR}/ ${GAME_DIR}/
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /mme ./${GAME_DIR}

FROM scratch AS base
COPY --from=source /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
USER 65532:65532
EXPOSE 8080

FROM base AS inspector
COPY --from=inspector-build /mme /mme
ENTRYPOINT ["/mme", "-listen", ":8080"]

FROM base AS socket
COPY --from=socket-build /mme /mme
ENTRYPOINT ["/mme", "-listen", ":8080"]

FROM base AS engine
COPY --from=game /mme /mme
ENTRYPOINT ["/mme", "-listen", ":8080"]
