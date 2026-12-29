// Package client connects native games to the regional gateway and session.
package client

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gobwas/ws"
	"github.com/pion/webrtc/v4"
	"github.com/yohimik/millsmess/pkg/adapters/dgrrws"
	"github.com/yohimik/millsmess/pkg/adapters/native"
	"github.com/yohimik/millsmess/pkg/adapters/tcpserver"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/regions"
	"github.com/yohimik/millsmess/pkg/session"
)

type Protocol = c.SessionTransport

const (
	WebSocket    Protocol = "websocket"
	TCP          Protocol = "tcp"
	UDP          Protocol = "udp"
	OrderedRTC   Protocol = "webrtc-ordered"
	UnorderedRTC Protocol = "webrtc-unordered"
)

func Select(platform string, ordered bool) (Protocol, error) {
	switch platform {
	case "web":
		if ordered {
			return WebSocket, nil
		}
		return UnorderedRTC, nil
	case "desktop", "mobile":
		if ordered {
			return TCP, nil
		}
		return UDP, nil
	}
	return "", errors.New("unknown platform")
}

type Config struct {
	BaseURL, Region, SocketURL, Room, GameID string
	MaxPlayers                               int
	Compact                                  bool
	Protocol                                 Protocol
	// Probe alternatives as well as the selected game path.
	Compare bool
}
type State struct {
	Tick, Ack uint32
	Payload   []byte
}
type Session struct {
	Room, Player string
	Updates      <-chan State
	states       chan State
	ctx          context.Context
	cancel       context.CancelFunc
	ws           ports.Stream
	mode         Protocol
	mu           sync.Mutex
	links        map[Protocol]func([]byte) error
	probes       map[Protocol]probe
	times        map[Protocol]time.Duration
	latest       uint32
	nextResync   time.Time
	compact      bool
	view         []byte
}
type probe struct {
	id    uint32
	start time.Time
}

type object = map[string]any

func request(ctx context.Context, base, path, body string, v any) error {
	method := "GET"
	if body != "" {
		method = "POST"
	}
	r, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, strings.NewReader(body))
	if err != nil {
		return err
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return errors.New(res.Status)
	}
	if v == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(v)
}

func Directory(ctx context.Context, base string) (regions.Directory, error) {
	var d regions.Directory
	err := request(ctx, base, "/regions", "", &d)
	return d, err
}

// Ping excludes DNS, TCP and TLS setup, even for the first Notary request.
func Ping(ctx context.Context, base string) (time.Duration, error) {
	start := time.Now()
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { start = time.Now() }}
	err := request(httptrace.WithClientTrace(ctx, trace), base, "/ping", "", nil)
	if err != nil {
		return 0, err
	}
	return time.Since(start), nil
}

func SocketURL(base, path string) string {
	if strings.HasPrefix(path, "/") {
		path = strings.TrimRight(base, "/") + path
	}
	return strings.Replace(path, "http", "ws", 1)
}

// Probe uses control frames on a single upgraded connection. It never signs
// in, occupies a player slot, or includes connection setup in the samples.
func Probe(ctx context.Context, endpoint string) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	conn, buffered, handshake, err := (ws.Dialer{Protocols: []string{"mme.v1"}}).Dial(ctx, endpoint)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	if handshake.Protocol != "mme.v1" {
		return 0, errors.New("invalid socket protocol")
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	var reader io.Reader = conn
	if buffered != nil {
		reader = buffered
		defer ws.PutReader(buffered)
	}
	start := time.Now()
	if err := ws.WriteFrame(conn, ws.MaskFrame(ws.NewPingFrame(nil))); err != nil {
		return 0, err
	}
	h, err := ws.ReadHeader(reader)
	if err != nil {
		return 0, err
	}
	if h.OpCode != ws.OpPong || !h.Fin || h.Masked || h.Rsv != 0 || h.Length != 0 {
		return 0, errors.New("invalid socket pong")
	}
	return time.Since(start), nil
}

func (s *Session) send(name string, data object) error {
	raw, err := json.Marshal([2]any{name, data})
	if err != nil {
		return err
	}
	return s.ws.Write(s.ctx, 0, raw)
}
func (s *Session) read() (string, json.RawMessage, error) {
	_, raw, err := s.ws.Read(s.ctx)
	if err != nil {
		return "", nil, err
	}
	var pair [2]json.RawMessage
	var name string
	if json.Unmarshal(raw, &pair) != nil || json.Unmarshal(pair[0], &name) != nil {
		return "", nil, errors.New("invalid socket message")
	}
	return name, pair[1], nil
}

type response struct {
	Region                               string
	Player                               c.ConnectedPlayer
	CreatedRoom                          struct{ RoomID string }
	JoinedRoom                           struct{ Ticket, SchemaHash string }
	Error                                struct{ Code string }
	TransportKey, NativeAddress, Options string
}

func (s *Session) call(name string, data object) (response, error) {
	for {
		var r response
		if err := s.send(name, data); err != nil {
			return r, err
		}
		typ, body, err := s.read()
		if err != nil {
			return r, err
		}
		if err = json.Unmarshal(body, &r); err != nil {
			return r, err
		}
		if r.Error.Code == "engine-starting" {
			select {
			case <-s.ctx.Done():
				return r, s.ctx.Err()
			case <-time.After(3 * time.Second):
				continue
			}
		}
		if r.Error.Code != "" {
			return r, errors.New(r.Error.Code)
		}
		expected := name
		if name == c.MessageTypeConnect {
			expected = c.MessageTypePlayerConnected
		}
		if name == c.MessageTypeAttach {
			expected = c.MessageTypeAttachAck
		}
		if typ != expected {
			return r, fmt.Errorf("unexpected reply %s", typ)
		}
		return r, nil
	}
}

// Connect authenticates once. All gameplay paths share one attachment and seat.
func Connect(ctx context.Context, cfg Config) (*Session, error) {
	if cfg.Protocol == "" {
		cfg.Protocol = TCP
	}
	if len(cfg.Room) >= 2 {
		switch cfg.Room[:2] {
		case "00":
			cfg.Region = "us"
		case "01":
			cfg.Region = "eu"
		}
	}
	// Guest issuance and regional discovery are independent HTTP requests.
	var guest struct {
		Data struct{ IssueGuestToken c.GuestAccess }
	}
	auth, stop := context.WithCancel(ctx)
	defer stop()
	issued := make(chan error, 1)
	go func() {
		issued <- request(auth, cfg.BaseURL, "/graphql", `{"query":"mutation { issueGuestToken { playerId token expiresAt } }"}`, &guest)
	}()
	if cfg.SocketURL == "" {
		d, err := Directory(ctx, cfg.BaseURL)
		if err != nil {
			return nil, err
		}
		if cfg.Region == "" {
			cfg.Region = d.Default
		}
		for _, e := range d.Regions {
			if e.ID == cfg.Region && len(e.Sockets) > 0 {
				cfg.SocketURL = SocketURL(cfg.BaseURL, e.Sockets[0])
			}
		}
	}
	if err := <-issued; err != nil {
		return nil, err
	}
	if guest.Data.IssueGuestToken.Token == "" {
		return nil, errors.New("guest access refused")
	}
	ws, err := (dgrrws.Transport{Text: true}).Dial(ctx, cfg.SocketURL, nil)
	if err != nil {
		return nil, err
	}
	live, cancel := context.WithCancel(ctx)
	updates := make(chan State, 1)
	s := &Session{compact: cfg.Compact, ctx: live, cancel: cancel, mode: cfg.Protocol, ws: ws, states: updates, Updates: updates, links: make(map[Protocol]func([]byte) error), probes: make(map[Protocol]probe), times: make(map[Protocol]time.Duration)}
	context.AfterFunc(live, ws.Close)
	if err = s.attach(cfg, guest.Data.IssueGuestToken.Token); err != nil {
		cancel()
		return nil, err
	}
	return s, nil
}

func (s *Session) attach(cfg Config, token string) error {
	encoding := "json"
	if cfg.Compact {
		encoding = "binary"
	}
	p, err := s.call(c.MessageTypeConnect, object{"token": token})
	if err != nil {
		return err
	}
	s.Player = string(p.Player.PlayerID)
	s.Room = cfg.Room
	if s.Room == "" {
		result, err := s.call(c.MessageTypeCreateRoom, object{"gameId": cfg.GameID, "regionId": p.Region, "idempotencyKey": rand.Text(), "settings": object{"visibility": "unlisted", "maxPlayers": cfg.MaxPlayers, "maxSpectators": 0}})
		if err != nil {
			return err
		}
		s.Room = result.CreatedRoom.RoomID
		if _, err = s.call(c.MessageTypeStartSession, object{"roomId": s.Room, "idempotencyKey": rand.Text()}); err != nil {
			return err
		}
	}
	join, err := s.call(c.MessageTypeJoinRoom, object{"roomId": s.Room, "idempotencyKey": rand.Text(), "role": "player", "simulationEncodings": []string{encoding}})
	if err != nil {
		return err
	}
	ticket := join.JoinedRoom.Ticket
	ack, err := s.call(c.MessageTypeAttach, object{"ticket": ticket, "protocol": 1, "supported": []int{1}, "schemaHash": join.JoinedRoom.SchemaHash, "clientBuild": "native", "simulationEncodings": []string{encoding}, "nextInputSequence": "1", "stream": 1, "transport": s.mode})
	if err != nil {
		return err
	}
	if s.mode == TCP || s.mode == UDP {
		if err = s.openNative(ack, s.mode); err != nil {
			return err
		}
	}
	// Start the selected path first. A blocked comparison port must never
	// hold up admission or delay the first frame from the selected transport.
	if cfg.Compare {
		for _, mode := range []Protocol{TCP, UDP} {
			if mode != s.mode {
				go s.openNative(ack, mode)
			}
		}
	}
	answer := make(chan *webrtc.PeerConnection, 1)
	if s.mode == OrderedRTC || s.mode == UnorderedRTC {
		pc, err := s.offer(ticket)
		if err != nil {
			return err
		}
		answer <- pc
	} else if cfg.Compare {
		go func() {
			pc, _ := s.offer(ticket)
			answer <- pc
		}()
	} else {
		close(answer)
	}
	go s.receive(answer)
	go s.measure()
	return nil
}
func (s *Session) Close()                { s.cancel() }
func (s *Session) Done() <-chan struct{} { return s.ctx.Done() }
func (s *Session) bind(mode Protocol, send func([]byte) error) {
	s.mu.Lock()
	s.links[mode] = send
	s.mu.Unlock()
	s.ping(mode, send)
}
func (s *Session) openNative(ack response, mode Protocol) error {
	secret, err := base64.StdEncoding.DecodeString(ack.TransportKey)
	if err != nil || len(secret) != 32 {
		return errors.New("native transport unavailable")
	}
	codec := native.NewRecords(secret, string(mode), true)
	// Compact game frames and probes share the listener's direct datagram
	// path. Avoid KCP's initial stream setup and OOB transmit queue.
	if mode == UDP && ack.Options == native.KCPOptions && !s.compact {
		send, err := native.DialGame(s.ctx, ack.NativeAddress, codec.ID, func(data []byte) {
			s.packet(UDP, codec.Open(data))
		})
		if err != nil {
			return err
		}
		var mu sync.Mutex
		s.bind(mode, func(data []byte) error {
			mu.Lock()
			defer mu.Unlock()
			return send(codec.Seal(data))
		})
		return nil
	}
	conn, err := (&net.Dialer{Timeout: 4 * time.Second}).DialContext(s.ctx, string(mode), ack.NativeAddress)
	if err != nil {
		return err
	}
	context.AfterFunc(s.ctx, func() { conn.Close() })
	var mu sync.Mutex
	s.bind(mode, func(data []byte) error {
		mu.Lock()
		defer mu.Unlock()
		frame := codec.Seal(data)
		if mode == TCP {
			frame = tcpserver.Record(frame)
		}
		conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
		_, err := conn.Write(frame)
		return err
	})
	go func() {
		defer conn.Close()
		var buf [1201]byte
		for {
			var n int
			if mode == TCP {
				if _, err := io.ReadFull(conn, buf[:5]); err != nil {
					return
				}
				n = int(binary.BigEndian.Uint32(buf[:])) - 1
				if n < 1 || n > 1200 || buf[4] != 1 {
					return
				}
				if _, err := io.ReadFull(conn, buf[:n]); err != nil {
					return
				}
			} else {
				size, err := conn.Read(buf[:])
				if err != nil {
					return
				}
				n = size
			}
			s.packet(mode, codec.Open(buf[:n]))
		}
	}()
	return nil
}
func (s *Session) offer(ticket string) (*webrtc.PeerConnection, error) {
	pc, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return nil, err
	}
	context.AfterFunc(s.ctx, func() { pc.Close() })
	for _, mode := range []Protocol{OrderedRTC, UnorderedRTC} {
		opts := &webrtc.DataChannelInit{}
		if mode == UnorderedRTC {
			ordered, limit := false, uint16(0)
			opts.Ordered = &ordered
			opts.MaxRetransmits = &limit
		}
		dc, err := pc.CreateDataChannel(string(mode), opts)
		if err != nil {
			return nil, err
		}
		dc.OnMessage(func(m webrtc.DataChannelMessage) { s.packet(mode, m.Data) })
		dc.OnOpen(func() { s.bind(mode, dc.Send) })
	}
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		return nil, err
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if err = pc.SetLocalDescription(offer); err != nil {
		return nil, err
	}
	select {
	case <-gathered:
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
	return pc, s.send(c.MessageTypeMediaDescription, object{"stream": 65535, "ticket": ticket, "description": object{"type": "offer", "sdp": pc.LocalDescription().SDP}})
}

func (s *Session) receive(answered <-chan *webrtc.PeerConnection) {
	var pc *webrtc.PeerConnection
	defer s.cancel()
	for {
		name, body, err := s.read()
		if err != nil {
			return
		}
		switch name {
		case c.MessageTypeMediaDescription:
			if answered != nil {
				select {
				case pc = <-answered:
					answered = nil
				case <-s.ctx.Done():
					return
				}
			}
			var answer c.MediaDescriptionData
			if pc != nil && json.Unmarshal(body, &answer) == nil {
				pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer.Description.Sdp})
			}
		case c.MessageTypePingSession:
			var msg struct{ RequestID string }
			if json.Unmarshal(body, &msg) == nil {
				n, _ := strconv.ParseUint(msg.RequestID, 10, 32)
				s.pong(WebSocket, uint32(n), 0)
			}
		case c.MessageTypeStateUpdate:
			var frame struct {
				Tick, Payload string
				Ack           c.StateAck
			}
			if json.Unmarshal(body, &frame) != nil {
				continue
			}
			tick, _ := strconv.ParseUint(frame.Tick, 10, 32)
			ack, _ := strconv.ParseUint(string(frame.Ack.AckInputSequence), 10, 32)
			data, err := base64.StdEncoding.DecodeString(frame.Payload)
			if err == nil {
				s.update(State{uint32(tick), uint32(ack), data})
			}
		}
	}
}
func (s *Session) packet(mode Protocol, data []byte) {
	if len(data) > 0 && data[0] == 3 && mode == s.mode && s.compact {
		tick, n := binary.Uvarint(data[1:])
		if n <= 0 || tick > 1<<32-1 {
			return
		}
		ack, m := binary.Uvarint(data[1+n:])
		if m <= 0 || ack > 1<<32-1 {
			return
		}
		s.update(State{uint32(tick), uint32(ack), data[1+n+m:]})
		return
	}
	if len(data) < 9 {
		return
	}
	id, ack := binary.BigEndian.Uint32(data[1:]), binary.BigEndian.Uint32(data[5:])
	if data[0] == 0 {
		s.pong(mode, id, ack)
	}
	if !s.compact && data[0] == 2 && mode == s.mode {
		s.update(State{id, ack, append([]byte(nil), data[9:]...)})
	}
}
func (s *Session) update(state State) {
	s.mu.Lock()
	if state.Tick <= s.latest {
		s.mu.Unlock()
		return
	}
	if s.compact {
		view := session.ApplyDelta(s.view, state.Payload, state.Tick-s.latest)
		if view == nil {
			s.mu.Unlock()
			s.resync(state.Tick)
			return
		}
		s.view = view
		state.Payload = append([]byte(nil), view...)
	}
	s.latest = state.Tick
	s.nextResync = time.Time{}
	select {
	case <-s.states:
	default:
	}
	s.states <- state
	s.mu.Unlock()
}

// A lost delta invalidates its successors too. Allow a baseline to arrive
// before retrying instead of sending a request for every frame in the gap.
func (s *Session) resync(tick uint32) {
	s.mu.Lock()
	send := s.links[s.mode]
	now := time.Now()
	if send == nil || tick <= s.latest || now.Before(s.nextResync) {
		s.mu.Unlock()
		return
	}
	s.nextResync = now.Add(max(200*time.Millisecond, 2*s.times[s.mode]))
	s.mu.Unlock()
	send([]byte{255})
}

func (s *Session) ping(mode Protocol, send func([]byte) error) {
	p := probe{uint32(time.Now().UnixMilli()), time.Now()}
	s.mu.Lock()
	s.probes[mode] = p
	s.mu.Unlock()
	if mode == WebSocket {
		s.send(c.MessageTypePingSession, object{"stream": 1, "messageId": strconv.FormatUint(uint64(p.id), 10)})
		return
	}
	send(binary.BigEndian.AppendUint32([]byte{0}, p.id))
}

func (s *Session) pong(mode Protocol, id, tick uint32) {
	s.mu.Lock()
	p, ok := s.probes[mode]
	if !ok || id != p.id {
		s.mu.Unlock()
		return
	}
	delete(s.probes, mode)
	s.times[mode] = time.Since(p.start)
	s.mu.Unlock()
	if mode == s.mode && tick > 0 {
		s.resync(tick)
	}
}

func (s *Session) measure() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	// Each direct link already sent its first probe when it opened.
	s.ping(WebSocket, nil)
	for {
		select {
		case <-ticker.C:
		case <-s.ctx.Done():
			return
		}
		s.mu.Lock()
		paths := map[Protocol]func([]byte) error{WebSocket: nil}
		for k, v := range s.links {
			paths[k] = v
		}
		for k := range s.probes {
			delete(s.times, k)
		}
		s.mu.Unlock()
		for mode, send := range paths {
			s.ping(mode, send)
		}
	}
}

func (s *Session) Latency(mode Protocol) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.times[mode]
}

func (s *Session) Input(sequence uint32, data []byte) error {
	if len(data) == 0 || len(data) > 1151 {
		return errors.New("invalid input length")
	}
	s.mu.Lock()
	send, tick := s.links[s.mode], s.latest
	s.mu.Unlock()
	if s.mode == WebSocket {
		return s.send(c.MessageTypeInputFrame, object{"stream": 1, "lane": "unreliable-sequenced", "generation": "1", "sequence": fmt.Sprint(sequence), "tick": fmt.Sprint(tick), "ack": object{"ackSequence": fmt.Sprint(tick), "ackBits": 0}, "entries": []object{{"tickBack": 0, "payload": base64.StdEncoding.EncodeToString(data)}}, "resync": false})
	}
	if send == nil {
		return errors.New("session channel not ready")
	}
	if s.compact {
		return send(append(binary.AppendUvarint([]byte{4}, uint64(sequence)), data...))
	}
	return send(append(binary.BigEndian.AppendUint32([]byte{1}, sequence), data...))
}
