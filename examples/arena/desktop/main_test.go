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

func TestPredictLocalOnly(t *testing.T) {
	b := board{Players: []game.Pilot{{ID: "other", X: 60, Y: 60}, {ID: "me", X: 40, Y: 60}}}
	b.predict("me", 100, 60)
	if b.Players[0].X != 60 || b.Players[1].X != 48 {
		t.Fatal(b)
	}
}
