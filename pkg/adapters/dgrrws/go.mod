module github.com/staringfun/millsmess/pkg/adapters/dgrrws

go 1.27.5

require (
	github.com/dgrr/websocket v0.1.1
	github.com/gobwas/ws v1.6.1
	github.com/staringfun/millsmess/pkg/bus v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/ports v1.0.0-rc.0
)

require (
	github.com/gobwas/httphead v0.1.0 // indirect
	github.com/klauspost/compress v1.21.0 // indirect
	github.com/mattn/go-colorable v0.1.14 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/molecule-man/go-brrr v1.3.2-0.20261101111244-7f3bd1ff320b // indirect
	github.com/pelletier/go-toml/v2 v2.2.4 // indirect
	github.com/rs/zerolog v1.35.1 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/staringfun/millsmess/pkg/contracts v1.0.0-rc.0 // indirect
	github.com/valyala/bytebufferpool v1.0.0 // indirect
	github.com/valyala/fasthttp v1.84.0 // indirect
	github.com/yohimik/kit/pkg/clock v1.0.0-rc.2 // indirect
	github.com/yohimik/kit/pkg/config v1.0.0-rc.2 // indirect
	github.com/yohimik/kit/pkg/flags v1.0.0-rc.1 // indirect
	github.com/yohimik/kit/pkg/graceful v1.0.0-rc.2 // indirect
	github.com/yohimik/kit/pkg/logger v1.0.0-rc.2 // indirect
	github.com/yohimik/kit/pkg/pubsub v1.0.0-rc.1 // indirect
	github.com/yohimik/kit/pkg/service v1.0.0-rc.3 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace (
	github.com/staringfun/millsmess/pkg/bus => ../../bus
	github.com/staringfun/millsmess/pkg/contracts => ../../contracts
	github.com/staringfun/millsmess/pkg/ports => ../../ports
)
