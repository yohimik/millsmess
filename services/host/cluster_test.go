package host

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/pubsub/v2"
	pb "cloud.google.com/go/pubsub/v2/apiv1/pubsubpb"
	"cloud.google.com/go/pubsub/v2/pstest"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/twmb/franz-go/pkg/kfake"

	placementhttp "github.com/staringfun/millsmess/pkg/adapters/placement"
	"github.com/staringfun/millsmess/pkg/adapters/redisstore"
	"github.com/staringfun/millsmess/pkg/adapters/ws"
	c "github.com/staringfun/millsmess/pkg/contracts"
	"github.com/staringfun/millsmess/services/engine"
)

func testService(t *testing.T, cfg config) string {
	t.Helper()
	cfg.profile = testGame.Describe()
	if cfg.role == "engine" {
		cfg.module = testGame
	}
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
	exerciseRegions(t, config{role: "inspector", redis: db.Addr(), kafka: kafka.ListenAddrs()[0]})
}

func TestPubSubRegionalStack(t *testing.T) {
	t.Setenv("WS_DRIVER", "dgrr")
	srv := pstest.NewServer()
	t.Cleanup(func() { srv.Close() })
	t.Setenv("PUBSUB_EMULATOR_HOST", srv.Addr)
	const project = "counter-test"
	ctx := t.Context()
	client, err := pubsub.NewClient(ctx, project)
	check(t, err)
	defer client.Close()
	for _, region := range []string{"us", "eu"} {
		id := topic(region)
		target, err := client.TopicAdminClient.CreateTopic(ctx, &pb.Topic{Name: "projects/" + project + "/topics/" + id})
		check(t, err)
		_, err = client.SubscriptionAdminClient.CreateSubscription(ctx, &pb.Subscription{
			Name: "projects/" + project + "/subscriptions/" + id, Topic: target.Name, EnableMessageOrdering: true,
		})
		check(t, err)
	}
	exerciseRegions(t, config{role: "inspector", redis: miniredis.RunT(t).Addr(), queue: "pubsub", project: project})
	for _, m := range srv.Messages() {
		if m.OrderingKey == "" {
			t.Fatal("missing session ordering key")
		}
	}
}

func exerciseRegions(t *testing.T, cfg config) {
	t.Helper()
	dir := t.TempDir()
	for _, file := range []string{"index.html", "game.js", "demo.js", "counter.wasm"} {
		check(t, os.WriteFile(filepath.Join(dir, file), []byte(file), 0644))
	}
	t.Setenv("WEB_DIR", dir)
	t.Setenv("DEMO_PAGE", filepath.Join(dir, "index.html"))
	ins := testService(t, cfg)
	urls := map[string]string{}
	for _, region := range []string{"us", "eu"} {
		cfg.region = region
		cfg.role = "engine"
		eng := testService(t, cfg)
		urls[region] = testService(t, config{role: "socket", region: region, inspector: ins, engine: "ws" + eng[4:]})
		for _, path := range []string{"/", "/client.js", "/session.js", "/game.js", "/demo", "/demo.js", "/region", "/counter.wasm"} {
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
		code := host.query("CreateRoom", object{"gameId": "counter", "regionId": region, "idempotencyKey": id(), "settings": object{"visibility": "unlisted", "maxPlayers": 6, "maxSpectators": 0}})["roomId"]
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
	for _, cfg := range []config{{role: "inspector", redis: "unused", queue: "typo"}, {role: "inspector", redis: "unused", queue: "pubsub"}, {role: "inspector", redis: "unused"}, {role: "socket", region: "us"}, {role: "engine", region: "us"}, {role: "engine", region: "unknown"}} {
		if _, _, err := cluster(t.Context(), cfg); err == nil {
			t.Fatal(cfg)
		}
	}
	if testRun(t.Context(), []string{"-role", "bad"}) == nil || testRun(t.Context(), []string{"-listen", "invalid", "-healthcheck"}) == nil {
		t.Fatal("invalid options")
	}
	h := httptest.NewServer(http.NotFoundHandler())
	defer h.Close()
	if healthcheck(h.Listener.Addr().String()) != capacity {
		t.Fatal("false readiness")
	}
	p := &peer{}
	ctx := context.WithValue(t.Context(), peerKey{}, p)
	g := &proxy{inspector: placementhttp.HTTP{Endpoint: h.URL, Client: http.DefaultClient}}
	if g.call(ctx, nil) != capacity || g.Disconnect(ctx, &c.Disconnect{}) != nil {
		t.Fatal("placement endpoint unavailable")
	}
	h.Close()
	if g.call(ctx, nil) != capacity {
		t.Fatal("connection")
	}
	p.Player = "guest"
	if g.Connect(ctx, nil) != denied {
		t.Fatal("already connected")
	}
	w := &regionalEngine{worker: &worker{runtime: &runtime{}}}
	if w.PlaceSession(ctx, &c.PlaceSession{}) != engine.ErrRejected || w.SyncRoomMember(ctx, &c.SyncRoomMember{}) != engine.ErrRejected {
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
	check(t, testRun(ctx, []string{"-role", "socket", "-listen", "127.0.0.1:0"}))
}

func TestPrivatePlacementBoundary(t *testing.T) {
	a := testRuntime(t)
	b := &placement{runtime: a}
	srv := httptest.NewServer(b)
	defer srv.Close()
	caller := &peer{connection: id()}
	ctx := context.WithValue(t.Context(), peerKey{}, caller)
	g := proxy{inspector: placementhttp.HTTP{Endpoint: srv.URL, Client: http.DefaultClient}}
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
	store := redisstore.Open(db.Addr())

	w := &regionalEngine{worker: &worker{runtime: &runtime{region: "us", handoff: store}}}
	role := c.Role("player")
	member := &c.SyncRoomMember{RegionID: "us", ExpiresAt: stamp(time.Now().Add(time.Minute)), Data: c.SyncRoomMemberData{Role: &role, Action: "join", RoomID: "unknown"}}
	if w.SyncRoomMember(ctx, member) != engine.ErrRejected {
		t.Fatal("missing placement")
	}
	r := httptest.NewRequest("GET", "/session", nil)
	w.link(ctx, r, nil)
	r.Header.Set("X-Mme-Connection", "demo")
	r.Header.Set("X-Mme-Ticket", "demo")
	check(t, rc.RPush(ctx, "admission:us:demo", "{}").Err())
	w.link(ctx, r, nil)
	store.Close()
	w.link(ctx, r, nil)
	if _, err := (ws.Transport{}).Dial(ctx, "http://127.0.0.1:0", nil); err == nil {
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
		cfg.module = testGame
		cfg.region = "us"
		if _, _, err := cluster(cancelled, cfg); err == nil {
			t.Fatal("cancelled startup")
		}
	}
}

func TestWebSocketDriver(t *testing.T) {
	t.Setenv("WS_DRIVER", "unknown")
	if _, err := testLocal(t.Context(), 1, false); err == nil {
		t.Fatal("invalid local driver accepted")
	}
	if _, _, err := cluster(t.Context(), config{role: "socket", region: "us"}); err == nil {
		t.Fatal("invalid cluster driver accepted")
	}
}

func TestAllocationRetryAndExpiry(t *testing.T) {
	db := miniredis.RunT(t)
	store := redisstore.Open(db.Addr())
	defer store.Close()
	a := &runtime{module: testGame, profile: testGame.Describe(), region: "us", handoff: store, rooms: map[string]*room{}}
	w := &regionalEngine{worker: &worker{id: "us-1", runtime: a}}
	m := &c.PlaceSession{RegionID: "us", MessageID: id(), ExpiresAt: stamp(time.Now().Add(time.Minute)),
		Data: c.PlaceSessionData{RoomID: "room", SessionID: id(), EngineID: "us-1", Mode: "allocate", Profile: c.GameProfile{
			GameID: "counter", GameBuild: "different", TickRate: 30, SendRate: 30, SimulationEncoding: "json", MaxPlayers: 2}}}
	if w.PlaceSession(t.Context(), m) != engine.ErrRejected {
		t.Fatal("unregistered build")
	}
	m.Data.Profile.GameBuild = "test"
	check(t, w.PlaceSession(t.Context(), m))
	r := a.rooms["room"]
	game := r.game.(*counter)
	check(t, w.PlaceSession(t.Context(), m))
	if r.game != game || w.load != 1 || r.limit != 2 {
		t.Fatal("duplicate allocation")
	}
	m.Data.SessionID = id()
	if w.PlaceSession(t.Context(), m) != engine.ErrRejected {
		t.Fatal("session replaced")
	}
	w.expire(time.Now().Add(11 * time.Minute))
	if !game.ended || len(a.rooms) != 0 || w.load != 0 {
		t.Fatal("orphaned placement")
	}
}
