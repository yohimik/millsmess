// Package dgrrws transports MME streams using dgrr WebSocket frames.
package dgrrws

import (
	"bufio"
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	handshake "github.com/gobwas/ws"
	"github.com/yohimik/millsmess/pkg/bus"
	"github.com/yohimik/millsmess/pkg/ports"
)

const protocol = "mme.v1"

type Transport struct{ Text bool }

// Keep the buffered bytes from the HTTP upgrade. The first frame can arrive
// together with the handshake, especially on private Socket-to-Engine links.
func (t Transport) Accept(parent context.Context, run func(context.Context, ports.Stream)) http.HandlerFunc {
	upgrade := handshake.HTTPUpgrader{
		Timeout:  5 * time.Second,
		Protocol: func(p string) bool { return p == protocol },
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if origins := r.Header.Values("Origin"); len(origins) > 0 {
			u, err := url.Parse(origins[0])
			if len(origins) != 1 || err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Host, r.Host) || u.User != nil {
				http.Error(w, "origin denied", http.StatusForbidden)
				return
			}
		}
		offered := false
		for _, line := range r.Header.Values("Sec-WebSocket-Protocol") {
			for token := range strings.SplitSeq(line, ",") {
				if strings.TrimSpace(token) == protocol {
					offered = true
				}
			}
		}
		if !offered {
			http.Error(w, "version-mismatch", http.StatusBadRequest)
			return
		}
		conn, rw, hs, err := upgrade.Upgrade(r, w)
		if conn != nil {
			defer conn.Close()
		}
		if err != nil || hs.Protocol != protocol {
			return
		}
		ctx, cancel := context.WithCancel(parent)
		defer cancel()
		run(ctx, &stream{text: t.Text, conn: conn, reader: rw.Reader, writer: rw.Writer})
	}
}

func (t Transport) Dial(ctx context.Context, endpoint string, headers http.Header) (ports.Stream, error) {
	dial := handshake.Dialer{Timeout: 5 * time.Second, Protocols: []string{protocol}, Header: handshake.HandshakeHeaderHTTP(headers)}
	conn, reader, hs, err := dial.Dial(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	if hs.Protocol != protocol {
		conn.Close()
		return nil, bus.ErrPayload
	}
	if reader == nil {
		reader = bufio.NewReader(conn)
	}
	return &stream{text: t.Text, client: true, conn: conn, reader: reader, writer: bufio.NewWriter(conn)}, nil
}
