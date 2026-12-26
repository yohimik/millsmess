# Shared Go libraries

The `go-libraries` package uses the repository's [Go module](../go.mod). Run `go test ./pkg/...` from the root.

- [contracts](contracts) contains generated wire structs, constants, an embedded JSON Schema and round-trip tests. Refresh it with `pnpm generate:go`.
- [bus](bus) contains the Kit dispatcher generated from the [service generator template](../eventcatalog/generators/services/bus.go.tmpl). Refresh it and all three services with `pnpm generate:services`. The bus runs inside each service process.
