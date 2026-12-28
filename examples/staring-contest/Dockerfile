FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS build
ARG TARGETARCH
ENV GOARCH=$TARGETARCH
WORKDIR /src
COPY go.mod go.sum go.work go.work.sum ./
COPY pkg/ pkg/
# Internal dependencies are already supplied by go.work in this build context.
RUN sed -i -E '/^([[:space:]]*|require )github[.]com\/yohimik\/millsmess\/pkg\//d' go.mod pkg/*/go.mod pkg/adapters/*/go.mod
COPY services/engine/ services/engine/

COPY examples/staring-contest/ examples/staring-contest/
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /mme ./examples/staring-contest

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
USER 65532:65532
EXPOSE 8080

COPY --from=build /mme /mme
ENTRYPOINT ["/mme", "-listen", ":8080"]
