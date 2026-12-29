package main

import (
	"bytes"
	"github.com/yohimik/millsmess/examples/arena/game"
	"os"
	"path/filepath"
	"testing"

	"github.com/yohimik/millsmess/pkg/session"
)

func TestProfile(t *testing.T) {
	args := os.Args
	defer func() { os.Args = args }()
	file := filepath.Join(t.TempDir(), "profile.json")
	os.Args = []string{"skiff", "-export-profile", file}
	main()
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("profile.json")
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal("refresh profile.json with dispat run generate --package star-skiff --since all")
	}
}

func TestSkiff(t *testing.T) {
	var s skiff
	s.Init()
	p := session.Player{ID: "first", Seat: 1}
	s.OnJoin(p)
	s.OnInput(1, 1, 1, []byte{1})
	s.OnInput(1, 2, 1, game.Point(940, 20))
	s.stars[0] = [2]int64{480, 200}
	s.Tick(1)
	p.Camera = "camera"
	data := s.Commit(session.View{Node: "test", Epoch: 2, Players: []session.Player{p}})
	snap, ok := game.Unpack(data)
	if !ok || len(snap.Players) != 1 {
		t.Fatal("decode")
	}
	got := snap.Players[0]
	if got.X <= 480 || got.Y >= 200 || got.ID != p.ID || got.Camera != p.Camera || got.Score != 1 || s.stars[0] == [2]int64{480, 200} {
		t.Fatal(got)
	}
	s.OnLeave(1)
	if s.ships[1] != nil {
		t.Fatal("seat retained")
	}
	s.End()
}

func TestStableSeatOrder(t *testing.T) {
	var s skiff
	s.Init()
	a, b := session.Player{ID: "first", Seat: 0}, session.Player{ID: "second", Seat: 5}
	s.OnJoin(b)
	s.OnJoin(a)
	before := s.Commit(session.View{Players: []session.Player{a, b}})
	after := s.Commit(session.View{Players: []session.Player{b, a}})
	if !bytes.Equal(before, after) {
		t.Fatal("roster iteration changed the wire view")
	}
}
