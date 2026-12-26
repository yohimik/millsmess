FROM golang:1.26.12-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY pkg/ pkg/
COPY engine/wasm/embed.go engine/wasm/
COPY engine/wasm/dist/index.js engine/wasm/dist/
COPY services/ services/
COPY clients/typescript/embed.go clients/typescript/
COPY clients/typescript/dist/index.js clients/typescript/dist/
COPY examples/web/ examples/web/
COPY examples/arena/ examples/arena/
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /mme ./examples/arena

FROM scratch AS base
COPY --from=build /mme /mme
USER 65532:65532
EXPOSE 8080

FROM base AS engine
ENTRYPOINT ["/mme", "-role", "engine", "-listen", ":8080"]

FROM base AS inspector
ENTRYPOINT ["/mme", "-role", "inspector", "-listen", ":8080"]

FROM base AS socket
ENTRYPOINT ["/mme", "-role", "socket", "-listen", ":8080"]
