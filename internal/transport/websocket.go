package transport

import (
	"errors"

	"github.com/yohimik/millsmess/pkg/adapters/dgrrws"
	"github.com/yohimik/millsmess/pkg/ports"
)

type webSocket interface {
	ports.Acceptor
	ports.Dialer
}

func WebSocket(driver string, public bool) (webSocket, error) {
	if driver != "" && driver != "dgrr" {
		return nil, errors.New("WS_DRIVER must be dgrr")
	}
	return dgrrws.Transport{Text: public}, nil
}
