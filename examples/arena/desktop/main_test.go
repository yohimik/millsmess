package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	client "github.com/yohimik/millsmess/clients/go"
	"github.com/yohimik/millsmess/examples/arena/game"
	"github.com/yohimik/millsmess/pkg/adapters/dgrrws"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

// A loopback Notary and Socket expose a deterministic two-ship board.
func fixture(t *testing.T, inputs chan<- string, scenario string) string {
	mux := http.NewServeMux()
	mux.HandleFunc("/ping", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("/regions", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"regions":[{"regionId":"us","socketAddresses":["/ws"]},{"regionId":"eu","socketAddresses":["/offline"]},{"regionId":"empty"}]}`)
	})
	mux.HandleFunc("/graphql", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"data":{"issueGuestToken":{"token":"guest"}}}`)
	})
	mux.HandleFunc("/ws", (dgrrws.Transport{Text: true}).Accept(t.Context(), func(ctx context.Context, s ports.Stream) {
		defer s.Close()
		if scenario == "warming" {
			defer func() { inputs <- "closed" }()
		}
		send := func(name string, v any) { b, _ := json.Marshal([2]any{name, v}); s.Write(ctx, 0, b) }
		payload := append([]byte{0}, game.Pack(game.Board{Players: []game.Pilot{{ID: "other"}, {ID: "me", Seat: 1}}, Stars: [][2]int{{50, 50}}})...)
		state := func(tick int, seq string) {
			send(c.MessageTypeStateUpdate, map[string]any{"tick": fmt.Sprint(tick), "ack": map[string]string{"ackInputSequence": seq}, "payload": payload})
		}
		for {
			_, b, err := s.Read(ctx)
			if err != nil {
				return
			}
			var pair [2]json.RawMessage
			var name string
			var data struct{ MessageID, Sequence string }
			if json.Unmarshal(b, &pair) != nil || json.Unmarshal(pair[0], &name) != nil || json.Unmarshal(pair[1], &data) != nil {
				return
			}
			switch name {
			case c.MessageTypeConnect:
				send(c.MessageTypePlayerConnected, map[string]any{"region": "us", "player": map[string]string{"playerId": "me"}})
			case c.MessageTypeCreateRoom:
				if scenario == "warming" {
					send(name, map[string]any{"error": map[string]string{"code": "engine-starting"}})
					inputs <- "waiting"
					continue
				}
				send(name, map[string]any{"createdRoom": map[string]string{"roomId": "00ABCDEFGH"}})
			case c.MessageTypeStartSession:
				send(name, struct{}{})
			case c.MessageTypeJoinRoom:
				send(name, map[string]any{"joinedRoom": map[string]string{"ticket": "t"}})
			case c.MessageTypeAttach:
				send(c.MessageTypeAttachAck, struct{}{})
			case c.MessageTypePingSession:
				switch scenario {
				case "slow":
					time.Sleep(350 * time.Millisecond)
				case "broken":
					payload = []byte{0, 123}
				case "disconnect":
					return
				}

				send(name, map[string]string{"requestId": data.MessageID})
				state(1, "0")
			case c.MessageTypeInputFrame:
				if scenario == "slow" && len(inputs) == 0 {
					inputs <- data.Sequence
					continue
				}
				inputs <- data.Sequence
				state(2, data.Sequence)
			}
		}
	}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server.URL
}

type terminal struct {
	tcell.Screen
	ready    chan struct{}
	quitOnly bool
	initErr  error
}

func (s *terminal) Init() error {
	if s.initErr != nil {
		return s.initErr
	}
	return s.Screen.Init()
}
func (s *terminal) SetContent(x, y int, r rune, extra []rune, style tcell.Style) {
	s.Screen.SetContent(x, y, r, extra, style)
	if r == '◆' {
		select {
		case s.ready <- struct{}{}:
		default:
		}
	}
}
func (s *terminal) ChannelEvents(events chan<- tcell.Event, quit <-chan struct{}) {
	esc := tcell.NewEventKey(tcell.KeyEscape, 0, 0)
	if !s.quitOnly {
		for _, r := range "eu51" {
			events <- tcell.NewEventKey(tcell.KeyRune, r, 0)
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-quit:
			return
		}
		events <- tcell.NewEventKey(tcell.KeyEnter, 0, 0)
		select {
		case <-s.ready:
		case <-time.After(8 * time.Second):
			events <- esc
			return
		case <-quit:
			return
		}
		for _, r := range "wasdz" {
			events <- tcell.NewEventKey(tcell.KeyRune, r, 0)
		}
		events <- tcell.NewEventMouse(5, 10, tcell.Button1, 0)
	}
	events <- esc
}
func TestTerminal(t *testing.T) {
	inputs := make(chan string, 8)
	base := fixture(t, inputs, "play")
	newScreen := func() (tcell.Screen, error) {
		return &terminal{Screen: tcell.NewSimulationScreen("UTF-8"), ready: make(chan struct{}, 1)}, nil
	}
	if err := command([]string{"-server", base}, newScreen); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 5; i++ {
		select {
		case seq := <-inputs:
			if seq != fmt.Sprint(i) {
				t.Fatal(seq)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing input", i)
		}
	}
}
func TestSmoke(t *testing.T) {
	inputs := make(chan string, 2)
	before := os.Args
	defer func() { os.Args = before }()
	os.Args = []string{"arena", "-server", fixture(t, inputs, "slow"), "-protocol", "websocket", "-smoke"}
	main()
	if <-inputs != "1" || <-inputs != "1" {
		t.Fatal("missing smoke input")
	}
}
func TestQuitAndErrors(t *testing.T) {
	failure := errors.New("screen")
	if command([]string{"-invalid"}, nil) == nil || command([]string{"-server", ":", "-smoke"}, nil) == nil {
		t.Fatal("invalid configuration")
	}
	if command(nil, func() (tcell.Screen, error) { return nil, failure }) != failure || command(nil, func() (tcell.Screen, error) { return &terminal{initErr: failure}, nil }) != failure {
		t.Fatal("screen error")
	}
	if err := command([]string{"-server", ":"}, func() (tcell.Screen, error) {
		return &terminal{Screen: tcell.NewSimulationScreen("UTF-8"), quitOnly: true}, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestUnexpectedEnd(t *testing.T) {
	for _, scenario := range []string{"broken", "disconnect"} {
		if err := command([]string{"-smoke", "-protocol", "websocket", "-server", fixture(t, nil, scenario)}, nil); err == nil {
			t.Fatal(scenario)
		}
	}
}

func TestDelayedMovement(t *testing.T) {
	// Six ticks in flight at 30 Hz is a 200 ms round trip. The same target
	// can stay active for many ticks after its sequence was acknowledged.
	for _, repeat := range []bool{false, true} {
		var p prediction
		p.reconcile(1, 0, 100, 100)
		p.steer(500, 100)
		for n := 1; n <= 40; n++ {
			if repeat && n > 1 {
				p.steer(p.x+55, 100)
			}
			if n > 6 && n%5 != 0 {
				seq := uint32(1)
				if repeat {
					seq = uint32(n - 6)
				}
				p.reconcile(uint32(n-6+1), seq, 100+(n-6)*8, 100)
				p.reconcile(uint32(n-6), seq, 300, 300) // delayed duplicate
			}
			p.advance()
			if p.x != 100+8*n || p.y != 100 {
				t.Fatalf("tick %d, repeat %v: got %d,%d", n, repeat, p.x, p.y)
			}
		}
		p.reconcile(80, p.seq, p.tx, 100)
		if len(p.history) != 0 || p.x != p.tx {
			t.Fatal(p)
		}
	}
}

func TestTurnAndCorrection(t *testing.T) {
	var p prediction
	p.reconcile(1, 0, 40, 60)
	p.steer(100, 60)
	p.advance()
	p.advance()
	p.steer(56, 180)
	p.advance()
	p.reconcile(2, 1, 48, 60)
	if p.x != 56 || p.y != 68 {
		t.Fatal(p)
	}
	p.reconcile(3, 1, 53, 60) // authoritative correction, replay the turn
	if p.x != 53 || p.y != 68 {
		t.Fatal(p)
	}
	p.reconcile(4, 2, 53, 68)
	p.reconcile(5, 1, 20, 20)
	if p.ack != 2 || p.x != 53 || p.y != 68 {
		t.Fatal(p)
	}
	p.steer(2000, -10)
	for range 200 {
		p.advance()
	}
	if p.x != 940 || p.y != 20 || len(p.history) != 96 {
		t.Fatal(p)
	}
}

func TestPredictLocalOnly(t *testing.T) {
	b := board{Players: []game.Pilot{{ID: "other", X: 60, Y: 60, Seat: 1}, {ID: "me", X: 40, Y: 60}}}
	var p prediction
	var screen display
	p.reconcile(1, 0, 40, 60)
	p.steer(100, 60)
	p.advance()
	f := screen.frame(b, "me", &p)
	if f.Players[0].X != 60 || f.Players[1].X != 48 || b.Players[1].X != 40 {
		t.Fatal(f)
	}
	p.reconcile(2, 1, 120, 60)
	b.Players[0].X = 100
	b.Players[1].Score = 3
	f = screen.frame(b, "me", &p)
	if f.Players[0].X != 70 || f.Players[1].X != 58 || f.Players[1].Score != 3 {
		t.Fatal(f)
	}
	b.Players[0].ID = "replacement"
	f = screen.frame(b, "me", &p)
	if f.Players[0].X != 100 {
		t.Fatal(f)
	}
}

func TestTwoSecondDelayAndTurn(t *testing.T) {
	var p prediction
	var k keyboard
	now := time.Now()
	p.reconcile(1, 0, 100, 100)
	for i := range 75 {
		if i == 0 || i >= 12 {
			p.steer(k.aim(now.Add(time.Duration(i)*time.Second/30), &p, 1, 0))
		}
		p.advance()
		if i >= 60 {
			p.reconcile(uint32(i-58), uint32(max(1, i-70)), 100+(i-59)*8, 100)
		}
		if p.x != 108+i*8 {
			t.Fatalf("tick %d, x %d", i, p.x)
		}
	}
	p.steer(k.aim(now.Add(2500*time.Millisecond), &p, -1, 0))
	p.advance()
	if p.x != 692 {
		t.Fatal(p.x)
	}
}

func TestTerminalMotion(t *testing.T) {
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	s.SetSize(80, 24)
	drawShip(s, 30, 12, 100, 100, tcell.ColorBlue)
	s.Clear()
	drawShip(s, 80, 24, 360, 200, tcell.ColorBlue)
	s.Show()
	pixels, _, _ := s.GetContents()
	first := fmt.Sprint(pixels)
	s.Clear()
	drawShip(s, 80, 24, 360, 212, tcell.ColorBlue)
	s.Show()
	pixels, _, _ = s.GetContents()
	if first == fmt.Sprint(pixels) {
		t.Fatal("vertical motion lost")
	}
}

func TestNoRewindAtStop(t *testing.T) {
	var p prediction
	p.reconcile(1, 0, 100, 100)
	p.steer(116, 100)
	p.advance()
	p.advance()
	p.reconcile(2, 0, 100, 100)
	p.reconcile(3, 1, 108, 100)
	if p.x != 116 {
		t.Fatal("rewound at stop", p)
	}
	p.reconcile(6, 1, 110, 100)
	if p.x != 110 {
		t.Fatal("missed correction", p)
	}
}

func TestQuitDuringStartup(t *testing.T) {
	status := make(chan string, 2)
	base := fixture(t, status, "warming")
	events := make(chan tcell.Event, 1)
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	go func() { done <- play(ctx, nil, events, client.Config{BaseURL: base, Region: "us", Protocol: client.WebSocket}) }()
	for _, want := range []string{"waiting", "closed"} {
		select {
		case got := <-status:
			if got != want {
				t.Fatal(got)
			}
		case <-ctx.Done():
			t.Fatal("timeout waiting for", want)
		}
		if want == "waiting" {
			events <- tcell.NewEventKey(tcell.KeyEscape, 0, 0)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
