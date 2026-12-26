module github.com/staringfun/millsmess/pkg/adapters/ws

go 1.27.5

require (
	github.com/coder/websocket v1.8.17
	github.com/staringfun/millsmess/pkg/bus v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/ports v1.0.0-rc.0
)

require (
	github.com/mattn/go-colorable v0.1.14 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/pelletier/go-toml/v2 v2.2.4 // indirect
	github.com/rs/zerolog v1.35.1 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/staringfun/millsmess/pkg/contracts v1.0.0-rc.0 // indirect
	github.com/yohimik/kit/pkg/clock v1.0.0-rc.2 // indirect
	github.com/yohimik/kit/pkg/config v1.0.0-rc.2 // indirect
	github.com/yohimik/kit/pkg/flags v1.0.0-rc.1 // indirect
	github.com/yohimik/kit/pkg/graceful v1.0.0-rc.2 // indirect
	github.com/yohimik/kit/pkg/logger v1.0.0-rc.2 // indirect
	github.com/yohimik/kit/pkg/pubsub v1.0.0-rc.1 // indirect
	github.com/yohimik/kit/pkg/service v1.0.0-rc.3 // indirect
	golang.org/x/sys v0.47.0 // indirect
	golang.org/x/text v0.14.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace (
	github.com/staringfun/millsmess/pkg/bus => ../../bus
	github.com/staringfun/millsmess/pkg/contracts => ../../contracts
	github.com/staringfun/millsmess/pkg/ports => ../../ports
)
