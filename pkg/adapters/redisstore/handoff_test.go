package redisstore

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

func TestPlacementAndAdmissionLifetimes(t *testing.T) {
	db := miniredis.RunT(t)
	s := Open(db.Addr())
	defer s.Close()
	ctx := t.Context()
	if s.RegisterLimit(ctx, "us-1", 3) != nil {
		t.Fatal("register")
	}
	if n, err := s.SessionLimit(ctx, "us-1"); err != nil || n != 3 {
		t.Fatal(n, err)
	}
	if s.Refuse(ctx, "m2") != nil || s.WaitPlaced(ctx, "m2") == nil {
		t.Fatal("refusal")
	}
	if err := s.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Place(ctx, "session", "room", "m1"); err != nil {
		t.Fatal(err)
	}
	if err := s.WaitPlaced(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if db.Exists("placed:m1") {
		t.Fatal("confirmation was not consumed")
	}
	for _, region := range []string{"us", "eu"} {
		if err := s.Admit(ctx, region, "c1", []byte(region)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Take(ctx, "us", "c1")
	if err != nil || string(got) != "us" || db.Exists("admission:us:c1") {
		t.Fatal(string(got), err)
	}
	db.FastForward(11 * time.Second)
	if db.Exists("admission:eu:c1") {
		t.Fatal("admission did not expire")
	}
	if room, err := s.Room(ctx, "session"); err != nil || room != "room" {
		t.Fatal(room, err)
	}
	db.FastForward(11 * time.Minute)
	if room, err := s.Room(ctx, "session"); err != nil || room != "" {
		t.Fatal(room, err)
	}
}
