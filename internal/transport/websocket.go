package transport

import (
	"errors"

	"github.com/staringfun/millsmess/pkg/adapters/dgrrws"
	"github.com/staringfun/millsmess/pkg/adapters/ws"
	"github.com/staringfun/millsmess/pkg/ports"
)

type webSocket interface {
	ports.Acceptor
	ports.Dialer
}

func WebSocket(driver string) (webSocket, error) {
	switch driver {
	case "", "coder":
		return ws.Transport{}, nil
	case "dgrr":
		return dgrrws.Transport{}, nil
	default:
		return nil, errors.New("WS_DRIVER must be coder or dgrr")
	}
}
