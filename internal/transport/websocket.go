package transport

import (
	"errors"

	"github.com/yohimik/millsmess/pkg/adapters/dgrrws"
	"github.com/yohimik/millsmess/pkg/adapters/ws"
	"github.com/yohimik/millsmess/pkg/ports"
)

type webSocket interface {
	ports.Acceptor
	ports.Dialer
}

func WebSocket(driver string, public bool) (webSocket, error) {
	switch driver {
	case "", "coder":
		return ws.Transport{Text: public}, nil
	case "dgrr":
		return dgrrws.Transport{Text: public}, nil
	default:
		return nil, errors.New("WS_DRIVER must be coder or dgrr")
	}
}
