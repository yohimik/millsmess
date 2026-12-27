package redisstore

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	c "github.com/yohimik/millsmess/pkg/contracts"
)

func TestPlacementAndAdmissionLifetimes(t *testing.T) {
	db := miniredis.RunT(t)
	s := Open(db.Addr())
	defer s.Close()
	ctx := t.Context()
	if s.Admit(ctx, "us", nil) == nil {
		t.Fatal("accepted invalid membership")
	}
	db.RPush("admission:us:bad", "{")
	if _, err := s.Take(ctx, "us", "bad"); err == nil {
		t.Fatal("corrupt admission")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Take(cancelled, "us", "missing"); err != context.Canceled {
		t.Fatal(err)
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
		member := &c.SyncRoomMember{Data: c.SyncRoomMemberData{ConnectionID: "c1"}}
		member.RegionID = c.ID(region)
		if err := s.Admit(ctx, region, member); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Take(ctx, "us", "c1")
	if err != nil || got.RegionID != "us" || db.Exists("admission:us:c1") {
		t.Fatal(got, err)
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
