module github.com/staringfun/millsmess/pkg/adapters/guestapi

go 1.27.5

require (
	github.com/graphql-go/graphql v0.8.1
	github.com/staringfun/millsmess/pkg/contracts v1.0.0-rc.0
	github.com/staringfun/millsmess/pkg/ports v1.0.0-rc.0
)

replace (
	github.com/staringfun/millsmess/pkg/contracts => ../../contracts
	github.com/staringfun/millsmess/pkg/ports => ../../ports
)
