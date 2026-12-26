package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/services/socket"
	"github.com/twmb/franz-go/pkg/kfake"
)

func testService(t *testing.T, cfg config) string {
	t.Helper()
	h, stop, err := cluster(t.Context(), cfg)
	check(t, err)
	t.Cleanup(stop)
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	check(t, healthcheck(server.Listener.Addr().String()))
	return server.URL
}

func TestRegionalStack(t *testing.T) {
	db := miniredis.RunT(t)
	kafka, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, topic("us"), topic("eu")))
	check(t, err)
	t.Cleanup(kafka.Close)
	cfg := config{role: "inspector", redis: db.Addr(), kafka: kafka.ListenAddrs()[0]}
	ins := testService(t, cfg)
	urls := map[string]string{}
	for _, region := range []string{"us", "eu"} {
		cfg.region = region
		cfg.role = "engine"
		eng := testService(t, cfg)
		urls[region] = testService(t, config{role: "socket", region: region, inspector: ins, engine: "ws" + eng[4:]})
		for _, path := range []string{"/", "/client.js", "/session.js", "/game.js", "/demo", "/demo.js", "/region", "/skiff.wasm"} {
			resp, err := http.Get(urls[region] + path)
			check(t, err)
			b, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			check(t, err)
			if resp.StatusCode != 200 || len(b) == 0 || path == "/region" && string(b) != region {
				t.Fatal(region, path, resp.Status)
			}
		}
	}
	for region, url := range urls {
		host := guest(t, url)
		code := host.query("CreateRoom", object{"gameId": "skiff", "regionId": region, "idempotencyKey": id(), "settings": object{"visibility": "unlisted", "maxPlayers": 6, "maxSpectators": 0}})["roomId"]
		if result := host.query("StartSession", object{"roomId": code, "idempotencyKey": id()}); result["engineId"] != region+"-1" {
			t.Fatal(result)
		}
		host.join(code)
		if state := host.state("0", 1); state.Node != region+"-1" {
			t.Fatal(state)
		}
		for otherRegion, addr := range urls {
			visitor := guest(t, addr)
			if otherRegion != region {
				visitor.command(0, "JoinRoom", object{"roomId": code, "role": "player", "simulationEncodings": []string{"json"}, "idempotencyKey": id()})
				var reply struct {
					Data struct{ Error struct{ Code string } }
				}
				visitor.read(0, &reply)
				if reply.Data.Error.Code != "room-closed" {
					t.Fatal(reply)
				}
			} else {
				visitor.join(code)
				host.state("0", 2)
			}
			visitor.command(0, "Disconnect", object{})
		}
		host.state("0", 1)
		host.command(0, "Disconnect", object{})
	}
	for _, raw := range []string{"{", `{"type":"VerifyToken","data":{"token":"bad"}}`, `{"type":"JoinRoom"}`, `{"type":"VerifyToken","data":"invalid"}`} {
		req, err := http.NewRequest("POST", ins+"/us/placement", strings.NewReader(raw))
		check(t, err)
		req.Header.Set("X-Mme-Connection", "test")
		resp, err := http.DefaultClient.Do(req)
		check(t, err)
		var reply response
		check(t, json.NewDecoder(resp.Body).Decode(&reply))
		resp.Body.Close()
		if reply.Error == "" {
			t.Fatal(raw)
		}
	}
}

func TestInvalidRuntime(t *testing.T) {
	for _, cfg := range []config{{role: "socket", region: "us"}, {role: "engine", region: "us"}, {role: "engine", region: "unknown"}} {
		if _, _, err := cluster(t.Context(), cfg); err == nil {
			t.Fatal(cfg)
		}
	}
	if run(t.Context(), []string{"-role", "bad"}) == nil || run(t.Context(), []string{"-listen", "invalid", "-healthcheck"}) == nil {
		t.Fatal("invalid options")
	}
	h := httptest.NewServer(http.NotFoundHandler())
	defer h.Close()
	if healthcheck(h.Listener.Addr().String()) != capacity {
		t.Fatal("false readiness")
	}
	p := &peer{}
	ctx := context.WithValue(t.Context(), peerKey{}, p)
	g := &proxy{inspector: h.URL}
	if g.call(ctx, nil) != invalid || g.Disconnect(ctx, &c.Disconnect{}) != nil {
		t.Fatal("malformed response")
	}
	h.Close()
	if g.call(ctx, nil) != capacity {
		t.Fatal("connection")
	}
	p.Player = "guest"
	if g.Connect(ctx, nil) != denied {
		t.Fatal("already connected")
	}
	w := &regionalEngine{worker: &worker{arena: &arena{queue: &inbox{}}}}
	if w.PlaceSession(ctx, &c.PlaceSession{}) != denied || w.SyncRoomMember(ctx, &c.SyncRoomMember{}) != denied {
		t.Fatal("expired command")
	}
	cancelCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := cluster(cancelCtx, config{role: "socket", region: "us", inspector: "http://localhost", engine: "ws://localhost"}); err == nil {
		t.Fatal("cancelled")
	}
	t.Setenv("REGION", "us")
	t.Setenv("INSPECTOR_URL", h.URL)
	t.Setenv("ENGINE_URL", "ws://localhost")
	ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	check(t, run(ctx, []string{"-role", "socket", "-listen", "127.0.0.1:0"}))
}

func TestPrivatePlacementBoundary(t *testing.T) {
	a := testArena(t)
	b := &placement{arena: a}
	srv := httptest.NewServer(b)
	defer srv.Close()
	caller := &peer{connection: id()}
	ctx := context.WithValue(t.Context(), peerKey{}, caller)
	g := proxy{inspector: srv.URL}
	grant, err := a.ins.IssueGuestToken.Call(ctx, &c.IssueGuestToken{})
	check(t, err)
	verify := &c.VerifyToken{Type: "VerifyToken", Data: c.VerifyTokenData{Token: grant.Token}}
	check(t, g.call(ctx, verify))
	if g.call(ctx, verify) == nil {
		t.Fatal("duplicate accepted")
	}
	for _, msg := range []any{&c.ReportPresence{Type: "ReportPresence"}, &c.Connect{Type: "Connect"}} {
		if g.call(ctx, msg) == nil {
			t.Fatal("malformed call")
		}
	}
	v, _ := b.peers.Load(string(caller.connection))
	existing := v.(*peer)
	existing.request.Lock()
	existing.Expiry = time.Now().Add(-1 * time.Second)
	existing.request.Unlock()
	if g.call(ctx, &c.JoinRoom{Type: "JoinRoom"}) == nil {
		t.Fatal("expired principal")
	}
	check(t, g.Disconnect(ctx, &c.Disconnect{}))
	if _, ok := b.peers.Load(string(caller.connection)); ok {
		t.Fatal("session leak")
	}
}

func TestHandoffFailures(t *testing.T) {
	ctx := t.Context()
	db := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: db.Addr()})
	defer rc.Close()
	q := &inbox{db: rc, region: "us"}
	w := &regionalEngine{worker: &worker{arena: &arena{region: "us", queue: q}}}
	role := c.Role("player")
	member := &c.SyncRoomMember{RegionID: "us", ExpiresAt: stamp(time.Now().Add(time.Minute)), Data: c.SyncRoomMemberData{Role: &role, Action: "join", RoomID: "unknown"}}
	if w.SyncRoomMember(ctx, member) != denied {
		t.Fatal("missing placement")
	}
	r := httptest.NewRequest("GET", "/session", nil)
	w.link(ctx, r, socket.Stream{})
	r.Header.Set("X-Mme-Connection", "demo")
	r.Header.Set("X-Mme-Ticket", "demo")
	check(t, rc.RPush(ctx, "admission:us:demo", "{}").Err())
	w.link(ctx, r, socket.Stream{})
	rc.Close()
	w.link(ctx, r, socket.Stream{})
	if _, err := socket.Dial(ctx, "http://127.0.0.1:0", nil); err == nil {
		t.Fatal("unreachable upstream")
	}
	if w.dispatch(ctx, &peer{}, header{}, 0, nil) != denied {
		t.Fatal("control on engine link")
	}
	kafka, err := kfake.NewCluster(kfake.SeedTopics(1, topic("us")))
	check(t, err)
	defer kafka.Close()
	cfg := config{role: "inspector", redis: db.Addr(), kafka: kafka.ListenAddrs()[0]}
	h, stop, err := cluster(ctx, cfg)
	check(t, err)
	defer stop()
	srv := httptest.NewServer(h)
	defer srv.Close()
	db.Close()
	if healthcheck(srv.Listener.Addr().String()) == nil {
		t.Fatal("missing database")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	for _, role := range []string{"inspector", "engine"} {
		cfg.role = role
		cfg.region = "us"
		if _, _, err := cluster(cancelled, cfg); err == nil {
			t.Fatal("cancelled startup")
		}
	}
}
