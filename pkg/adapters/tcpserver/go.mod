module github.com/staringfun/millsmess/pkg/adapters/tcpserver

go 1.27.5

require (
	github.com/maurice2k/tcpserver v1.2.0
	github.com/staringfun/millsmess/pkg/ports v1.0.0-rc.0
)

require (
	github.com/maurice2k/ultrapool v1.1.1 // indirect
	github.com/staringfun/millsmess/pkg/contracts v1.0.0-rc.0 // indirect
)

replace (
	github.com/staringfun/millsmess/pkg/contracts => ../../contracts
	github.com/staringfun/millsmess/pkg/ports => ../../ports
)
