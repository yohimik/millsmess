package native

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"net"
	"sync"

	"github.com/yohimik/millsmess/pkg/ports"
)

// One key per verified attachment. TCP and UDP and both directions use
// independent keys. The first eight bytes identify a record without exposing
// the key. Sequence numbers are authenticated before updating the watermark.
type Records struct {
	ID             [8]byte
	tx, rx         cipher.AEAD
	mu             sync.Mutex
	sent, received uint64
}

func NewRecords(secret []byte, network string, client bool) *Records {
	key := func(direction string) cipher.AEAD {
		k, _ := hkdf.Key(sha256.New, secret, nil, "mme/session/v1/"+network+"/"+direction, 32)
		b, _ := aes.NewCipher(k)
		a, _ := cipher.NewGCMWithRandomNonce(b)
		return a
	}
	id := sha256.Sum256(secret)
	r := &Records{ID: [8]byte(id[:8]), tx: key("server"), rx: key("client")}
	if client {
		r.tx, r.rx = r.rx, r.tx
	}
	return r
}

func (r *Records) Seal(body []byte) []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent++
	header := binary.BigEndian.AppendUint64(r.ID[:], r.sent)
	return r.tx.Seal(header, nil, body, header)
}

func (r *Records) Open(frame []byte) []byte {
	if len(frame) < 45 || len(frame) > 1200 || [8]byte(frame[:8]) != r.ID {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	n := binary.BigEndian.Uint64(frame[8:])
	if n <= r.received {
		return nil
	}
	body, err := r.rx.Open(nil, nil, frame[16:], frame[:16])
	if err != nil {
		return nil
	}
	r.received = n
	return body
}

// A persistent UDP socket permits server push between incoming datagrams.
func (Native) ListenGame(ctx context.Context, addr string, receive ports.GamePacket) (net.Addr, error) {
	conn, err := net.ListenPacket("udp", addr)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { conn.Close() })
	go func() {
		var buf [1201]byte
		for {
			n, remote, err := conn.ReadFrom(buf[:])
			if err != nil {
				return
			}
			if n > 1200 {
				continue
			}
			receive(remote.String(), buf[:n], func(data []byte) bool {
				_, err := conn.WriteTo(data, remote)
				return err == nil
			})
		}
	}()
	return conn.LocalAddr(), nil
}
