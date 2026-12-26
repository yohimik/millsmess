module github.com/staringfun/millsmess/pkg/sessionengine

go 1.27.5

require (
	github.com/staringfun/millsmess/pkg/contracts v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/ports v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/session v1.0.0-rc.0
	golang.org/x/time v0.16.0
)

replace (
	github.com/staringfun/millsmess/pkg/contracts => ../contracts
	github.com/staringfun/millsmess/pkg/ports => ../ports
	github.com/staringfun/millsmess/pkg/session => ../session
)
