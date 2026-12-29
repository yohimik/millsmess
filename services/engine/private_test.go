package engine

import (
	"context"
	"fmt"
	"testing"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/session"
	"github.com/yohimik/millsmess/pkg/sessionengine"
)

type privateGame struct {
	counter
	teams map[int]session.TeamID
	flush func(session.PrivateEvents)
}

func (g *privateGame) Team(seat int) session.TeamID { return g.teams[seat] }
func (g *privateGame) AllowMedia(a, b int, video bool) bool {
	return g.teams[a] == g.teams[b] && !video
}
func (g *privateGame) Packet(seat int, ordered bool, raw []byte) {
	if ordered {
		g.teams[seat] = session.TeamID(raw)
	}
}
func (g *privateGame) Flush(events session.PrivateEvents) { g.flush(events) }

func TestPrivateEventRecipients(t *testing.T) {
	g := &privateGame{teams: map[int]session.TeamID{}}
	r := &room{game: sessionengine.New(g)}
	w := newPool(testGame(), nil).newWorker("node", 1)
	r.node.Store(w)
	inbox := map[string]string{}
	join := func(id, team string) *peer {
		p := &peer{room: r, attached: true, Player: c.PlayerID(id)}
		reserveSeat(r, p)
		r.game.Join(p.player.member())
		w.paths.bind(t.Context(), p, &c.AttachAckData{})
		send := func(data []byte) bool { inbox[id] += string(data); return true }
		p.receiveGame(t.Context(), "webrtc-ordered", []byte(team), send)
		p.receiveGame(t.Context(), "webrtc-unordered", []byte("ignored"), send)
		p.receiveGame(t.Context(), "tcp", []byte("ignored"), send)
		return p
	}
	a := join("a", "red")
	b := join("b", "red")
	join("c", "blue")
	g.flush = func(out session.PrivateEvents) {
		if out.Team("", false, nil) != 0 || out.Team("absent", false, nil) != 0 || out.Player("absent", true, nil) {
			t.Fatal("missing recipient was accepted")
		}
		if out.Team("red", false, []byte("T")) != 2 || !out.Player("b", true, []byte("P")) {
			t.Fatal("delivery failed")
		}
	}
	r.step(w)
	if inbox["a"] != "T" || inbox["b"] != "TP" || inbox["c"] != "" {
		t.Fatal(inbox)
	}
	w.release(b)
	replacement := join("replacement", "blue")
	if replacement.player.Seat != b.player.Seat {
		t.Fatal("seat was not reused")
	}
	g.teams[a.player.Seat] = "blue"
	g.flush = func(out session.PrivateEvents) {
		if out.Player("b", true, []byte("private")) || out.Team("red", true, []byte("old")) != 0 || out.Team("blue", true, []byte("new")) != 3 {
			t.Fatal("stale audience")
		}
	}
	r.step(w)
	if inbox["replacement"] != "new" || inbox["a"] != "Tnew" || inbox["b"] != "TP" {
		t.Fatal(inbox)
	}
}

func TestOpenSessionSeats(t *testing.T) {
	w := newPool(testGame(), nil).newWorker("node", 1)
	r := &room{epoch: 1}
	r.node.Store(w)
	for i := range 600 {
		id := c.PlayerID(fmt.Sprint(i))
		p := &peer{Player: id, room: r}
		m := &c.SyncRoomMember{OwnerEpoch: "1", Data: c.SyncRoomMemberData{PlayerID: id}}
		if err := w.seat(p, m); err != nil || p.player.Seat != i {
			t.Fatal(i, err)
		}
	}
}

type filteredSource struct {
	ports.Publication
	allow  func(bool) bool
	closed int
}

func (s *filteredSource) Close() error { s.closed++; return nil }
func (s *filteredSource) SubscribeFiltered(_ context.Context, _ string, allow func(bool) bool) (ports.MediaPeer, string, error) {
	s.allow = allow
	return s, "answer", nil
}
func TestExistingFeedRevocation(t *testing.T) {
	g := &privateGame{teams: map[int]session.TeamID{0: "red", 1: "red"}}
	r := &room{game: sessionengine.New(g)}
	w := newPool(testGame(), nil).newWorker("node", 1)
	p := &peer{Player: "one", room: r, signalStream: 4}
	source := &filteredSource{}
	publisher := &peer{Player: "two", room: r, media: conference{publisher: source}}
	reserveSeat(r, p)
	reserveSeat(r, publisher)
	publisher.player.Camera = "camera"
	ctx := context.WithValue(t.Context(), peerKey{}, p)
	key := c.MediaSourceID("camera")
	msg := &c.MediaDescription{Data: c.MediaDescriptionData{Ticket: &p.ticket, Description: c.MediaSDP{Type: "offer", Source: &key}}}
	check(t, w.MediaDescription(ctx, msg))
	if !source.allow(false) || source.allow(true) {
		t.Fatal("wrong media filter")
	}
	g.teams[1] = "blue"
	if source.allow(false) {
		t.Fatal("existing audio survived move")
	}
	g.teams[1] = "red"
	publisher.player.Camera = "replaced"
	if source.allow(false) {
		t.Fatal("stale camera")
	}
	publisher.player.Camera = "camera"
	check(t, w.MediaDescription(ctx, msg))
	check(t, w.StopMedia(ctx, &c.StopMedia{}))
	check(t, w.StopMedia(ctx, &c.StopMedia{}))
	if source.closed != 2 || len(p.media.feeds) != 0 {
		t.Fatal("stream cleanup")
	}
}
