package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohimik/millsmess/pkg/session"
)

func TestProfile(t *testing.T) {
	args := os.Args
	defer func() { os.Args = args }()
	path := filepath.Join(t.TempDir(), "profile.json")
	os.Args = []string{"stare", "-export-profile", path}
	main()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("profile.json")
	if err != nil || !bytes.Equal(data, want) {
		t.Fatal("stale profile")
	}
}
func TestWindows(t *testing.T) {
	for _, tc := range []struct {
		frames string
		want   uint32
	}{
		{"b", 0}, {"obobobo", 3}, {"obobobob", 0}, {"obobobo" + strings.Repeat("o", 46), ready},
		{"ob" + strings.Repeat("o", 47) + "b", 0}, {"o" + strings.Repeat("b", 47) + "", 0}, {"obobobom", 0},
		{"obbo", 1}, {"ooooooooobobo", 2}, {"o" + strings.Repeat("b", 47) + "o", 0},
	} {
		var state uint32
		for i, c := range tc.frames {
			obs := map[rune]int32{'b': blink, 'o': open, 'm': missing}[c]
			state = predict(state, uint32(i+1), obs)
		}
		if state&7 != tc.want {
			t.Errorf("%s got %d", tc.frames, state)
		}
	}
	// A 45-tick gap is valid. The 46th tick starts a new streak.
	if predict(10<<4|2, 55, blink)&7 != 2 || predict(10<<4|2, 56, blink)&7 != 0 {
		t.Fatal("gap")
	}
	if predict(10<<4|3, 55, blink) != 0 || predict(10<<4|3, 56, open) != ready {
		t.Fatal("fourth blink")
	}
}

func TestMatch(t *testing.T) {
	good := []byte{80, 24, 80, 24}
	shut := []byte{80, 3, 80, 3}
	for _, tc := range []struct {
		reason  string
		payload []byte
	}{
		{"blink", shut}, {"blink", []byte{80, 3, 80, 24}}, {"blink", []byte{80, 24, 80, 3}}, {"lost", make([]byte, 4)}, {"distance", []byte{32, 5, 50, 5}}, {"multiple", []byte{0, 0, 1, 0}}, {"draw", shut}, {"timeout", nil}, {"left", nil},
	} {
		var s contest
		s.Init()
		players := []session.Player{{ID: "a", Camera: "a"}, {ID: "b", Seat: 1, Camera: "b"}}
		s.OnJoin(players[0])
		s.Tick(1)
		s.OnJoin(players[1])
		for tick := int64(1); tick <= 53; tick++ {
			for i := range players {
				data := good
				if tick <= 6 && tick%2 == 0 {
					data = shut
				}
				s.OnInput(i, tick, tick, data)
			}
			s.Tick(tick)
			if tick < 53 && s.Start != 0 {
				t.Fatal("early")
			}
		}
		if s.Start != 53 || s.Commit(session.View{Players: players})[2] != 1 {
			t.Fatal(s)
		}
		if tc.reason == "left" {
			s.OnLeave(0)
		} else {
			s.OnInput(0, 54, 54, tc.payload)
			if tc.reason == "draw" {
				s.OnInput(1, 54, 54, shut)
			}
			if tc.reason == "timeout" {
				s.OnInput(1, 69, 69, good)
				s.Tick(69)
				tc.reason = "lost"
			} else {
				s.Tick(54)
			}
		}
		s.Tick(70)
		view := session.View{Players: players}
		if tc.reason == "left" {
			view.Players = players[1:]
		}
		packet := s.Commit(view)
		if len(packet) != 7 || packet[2]&127 < 2 || (packet[2]&128 != 0) != (tc.reason != "draw") {
			t.Fatal(packet)
		}
		if s.Reason != tc.reason || (s.Reason != "draw" && s.Winner != "b") {
			t.Fatalf("%s: %+v", tc.reason, s)
		}
		s.OnLeave(1)
		s.End()
	}
}

func TestIndependentEyes(t *testing.T) {
	var s contest
	s.OnJoin(session.Player{ID: "first"})
	for i, eyes := range [][]byte{
		{80, 24, 80, 24}, {80, 3, 80, 24}, {80, 3, 80, 24}, {80, 24, 80, 24},
		{80, 24, 80, 3}, {80, 24, 80, 24},
		{80, 3, 80, 24}, {80, 3, 80, 3}, {80, 24, 80, 3}, {80, 24, 80, 24},
	} {
		s.OnInput(0, int64(i+1), int64(i+1), eyes)
	}
	p := s.Players[0]
	if p.Progress&7 != 3 || p.LeftBlinks != 2 || p.RightBlinks != 2 {
		t.Fatalf("unexpected blink totals %+v", p)
	}
}
