package integration_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cloud.google.com/go/pubsub/v2"
	pb "cloud.google.com/go/pubsub/v2/apiv1/pubsubpb"
	"cloud.google.com/go/pubsub/v2/pstest"
	"github.com/alicebob/miniredis/v2"
	"github.com/twmb/franz-go/pkg/kfake"
	gameclient "github.com/yohimik/millsmess/clients/go"
	"github.com/yohimik/millsmess/pkg/bus"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
	"github.com/yohimik/millsmess/pkg/queue"
	"github.com/yohimik/millsmess/pkg/server"
	"github.com/yohimik/millsmess/services/engine"
	"github.com/yohimik/millsmess/services/inspector"
	"github.com/yohimik/millsmess/services/notary"
	"github.com/yohimik/millsmess/services/socket"
)

func testService(t *testing.T, app *server.Server, err error, websocket ...bool) string {
	t.Helper()
	check(t, err)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	check(t, err)
	url := "http://" + ln.Addr().String()
	done := make(chan error, 1)
	go func() { done <- app.Serve(context.Background(), ln) }()
	t.Cleanup(func() {
		// Release pooled loopback connections before shutting the listener.
		// A speculative dial can otherwise outlive fasthttp's first-read grace.
		http.DefaultClient.CloseIdleConnections()
		app.Close()
		if err := <-done; err != nil {
			t.Errorf("shutdown %s: %v", url, err)
		}
	})
	if len(websocket) > 0 && websocket[0] {
		return url
	}
	resp, err := http.Get(url + "/healthz")
	check(t, err)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatal(resp.Status)
	}
	return url
}

func TestRegionalStack(t *testing.T) {
	kafka, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, queue.Topic("us"), queue.Topic("eu")))
	check(t, err)
	t.Cleanup(kafka.Close)
	t.Setenv("QUEUE_DRIVER", "kafka")
	t.Setenv("KAFKA_ADDR", kafka.ListenAddrs()[0])
	exerciseRegions(t)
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
		id := queue.Topic(region)
		target, err := client.TopicAdminClient.CreateTopic(ctx, &pb.Topic{Name: "projects/" + project + "/topics/" + id})
		check(t, err)
		_, err = client.SubscriptionAdminClient.CreateSubscription(ctx, &pb.Subscription{
			Name: "projects/" + project + "/subscriptions/" + id, Topic: target.Name, EnableMessageOrdering: true,
		})
		check(t, err)
	}
	t.Setenv("QUEUE_DRIVER", "pubsub")
	t.Setenv("GOOGLE_CLOUD_PROJECT", project)
	exerciseRegions(t)
	for _, m := range srv.Messages() {
		if m.OrderingKey == "" {
			t.Fatal("missing session ordering key")
		}
	}
}

func exerciseRegions(t *testing.T) {
	t.Helper()

	t.Setenv("MILLSMESS_ENGINE_MAX_SESSIONS", "1")
	stores := map[string]*miniredis.Miniredis{}
	var sockets, inspectors, engines atomic.Int32
	count := func(counter *atomic.Int32) func(context.Context, bus.Client) (context.Context, error) {
		return func(ctx context.Context, client bus.Client) (context.Context, error) {
			if client.PlayerID == "" || client.ConnectionID == "" {
				t.Error("unverified client")
			}
			counter.Add(1)
			return ctx, nil
		}
	}
	for _, region := range []string{"us", "eu"} {
		stores[region] = miniredis.RunT(t)
		t.Setenv("REDIS_ADDR", stores[region].Addr())
		t.Setenv("REGION", region)
		cfg := engine.FromEnv()
		cfg.ICEAddr = ":0"
		cfg.NativeAddr = "127.0.0.1:0"
		cfg.Hooks = []engine.RegisterHooks{func(s *engine.Service) { s.OnClient(count(&engines)) }}
		app, err := engine.NewServer(t.Context(), testGame(), cfg)
		t.Setenv("ENGINE_HTTP_"+strings.ToUpper(region), testService(t, app, err))
	}
	t.Setenv("REDIS_ADDR", "")
	t.Setenv("AUTH_SIGNING_KEY", strings.Repeat("12", 32))
	var ins string
	urls := map[string]string{}
	admitted := make(chan *socket.Socket, 8)
	t.Setenv("MILLSMESS_NOTARY_CONNECTIONS_PER_PRINCIPAL", "2")
	t.Setenv("REGION", "us")
	t.Setenv("REGION_DIRECTORY", testRegions("http://inspector-us", "http://inspector-eu"))
	auth, err := notary.NewServer(t.Context())
	authority := testService(t, auth, err)
	t.Setenv("NOTARY_URL", authority)
	t.Setenv("AUTH_SIGNING_KEY", "")
	for _, region := range []string{"us", "eu"} {
		t.Setenv("REGION", region)
		eng := os.Getenv("ENGINE_HTTP_" + strings.ToUpper(region))
		t.Setenv("ENGINE_HTTP", eng)
		app, err := inspector.NewServer(t.Context(), testGame().Describe(), queue.FromEnv(), inspector.WithHooks(func(s *inspector.Service) { s.OnClient(count(&inspectors)) }))
		addr := testService(t, app, err)
		if region == "us" {
			ins = addr
		}
		t.Setenv("INSPECTOR_URL", addr)
		t.Setenv("ENGINE_URL", "ws"+eng[4:])
		cfg := socket.FromEnv()
		cfg.Hooks = []socket.RegisterHooks{func(s *socket.Service) { s.OnClient(count(&sockets)) }}
		cfg.OnConnect = func(sockService *socket.Service, sock *socket.Socket) {
			select {
			case admitted <- sock:
			default:
			}
		}
		app, err = socket.NewServer(t.Context(), cfg)
		urls[region] = testService(t, app, err, true)
		for _, path := range []string{"/healthz", "/graphql", "/regions", "/region", "/ws", "/client.js", "/demo", "/other"} {
			resp, err := http.Get(urls[region] + path)
			check(t, err)
			resp.Body.Close()
			if resp.StatusCode != 404 {
				t.Fatal(region, path, resp.Status)
			}
		}
	}
	t.Run("global connection replacement", func(t *testing.T) {
		token := guestToken(t, authority)
		open := func(region string) (client, *socket.Socket) {
			cl := connect(t, urls[region])
			cl.command(0, c.MessageTypeConnect, object{"token": token})
			select {
			case sock := <-admitted:
				d := cl.connected()
				if string(d.Region) != region || d.Player.ConnectionID != sock.ID() || d.Player.PlayerID != sock.UserID() {
					t.Fatal("unexpected admission", d)
				}
				return cl, sock
			case <-cl.ctx.Done():
				t.Fatal("admission failed", region)
				return client{}, nil
			}
		}
		first, us := open("us")
		second, eu := open("eu")
		europe, next := open("eu")
		if _, _, err := first.Read(first.ctx); err == nil || first.ctx.Err() != nil {
			t.Fatal("oldest socket was not disconnected", err)
		}
		select {
		case <-us.Done():
		case <-first.ctx.Done():
			t.Fatal("oldest socket retained subscriptions")
		}
		america, last := open("us")
		if _, _, err := second.Read(second.ctx); err == nil || second.ctx.Err() != nil {
			t.Fatal("oldest EU socket did not disconnect", err)
		}
		for _, sock := range []*socket.Socket{next, last} {
			if sock.UserID() != eu.UserID() {
				t.Fatal("wrong user")
			}
			check(t, sock.Trigger(t.Context(), socket.SocketDraining(c.SocketDrainingData{Deadline: "2027-01-01T00:00:00.000Z"})))
		}

		america.packet()
		europe.packet()
		america.command(0, c.MessageTypeDeleteAccount, object{"idempotencyKey": id()})
		_, name, result := america.packet()
		if name != c.MessageTypeDeleteAccount || result["deletedAccount"] == nil {
			t.Fatal("missing account confirmation", result)
		}
		retry := connect(t, urls["eu"])
		retry.command(0, c.MessageTypeConnect, object{"token": token})
		for _, cl := range []client{america, europe, retry} {
			if _, _, err := cl.Read(cl.ctx); err == nil || cl.ctx.Err() != nil {
				t.Fatal("guest retained access", err)
			}
		}
	})
	// Exercise the second region with the first region's store offline. Even
	// the US Socket must still be able to authenticate and reject an EU room.
	for _, region := range []string{"us", "eu"} {
		if region == "eu" {
			stores["us"].Close()
		}
		url := urls[region]
		host := guest(t, url, authority)
		code := host.query(c.MessageTypeCreateRoom, object{"gameId": "counter", "regionId": region, "idempotencyKey": id(), "settings": object{"visibility": "unlisted", "maxPlayers": 6, "maxSpectators": 0}})["roomId"]
		if len(code.(string)) != 10 || !strings.HasPrefix(code.(string), map[string]string{"us": "00", "eu": "01"}[region]) {
			t.Fatal("bad room ID", code)
		}
		result := host.query(c.MessageTypeStartSession, object{"roomId": code, "idempotencyKey": id()})
		if result["engineId"] != region+"-1" {
			t.Fatal(result)
		}
		for other, db := range stores {
			if db.Exists("{session:"+result["sessionId"].(string)+"}:index") != (other == region) {
				t.Fatal("incorrect regional storage", region, other)
			}
		}
		host.join(code)
		waiting := guest(t, url, authority)
		second := waiting.query(c.MessageTypeCreateRoom, object{"gameId": "counter", "regionId": region, "idempotencyKey": id(), "settings": object{"visibility": "unlisted", "maxPlayers": 2, "maxSpectators": 0}})["roomId"]
		waiting.command(0, c.MessageTypeStartSession, object{"roomId": second, "idempotencyKey": id()})
		var refused struct {
			Data struct{ Error struct{ Code string } }
		}
		waiting.read(0, &refused)
		if refused.Data.Error.Code != "capacity-exhausted" {
			t.Fatal("full engine accepted a second session", refused)
		}
		if state := host.state("0", 1); state.Node != region+"-1" {
			t.Fatal(state)
		}
		for otherRegion, addr := range urls {
			visitor := guest(t, addr, authority)
			if otherRegion != region {
				visitor.command(0, c.MessageTypeJoinRoom, object{"roomId": code, "role": "player", "simulationEncodings": []string{"json"}, "idempotencyKey": id()})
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
			visitor.command(0, c.MessageTypeDisconnect, object{})
		}
		host.state("0", 1)
		host.command(0, c.MessageTypeDisconnect, object{})
		waiting.startWhenAvailable(second)
		// Closing before the first JoinRoom must also recover the only slot.
		waiting.command(0, c.MessageTypeDisconnect, object{})
		replacement := guest(t, url, authority)
		room := replacement.query(c.MessageTypeCreateRoom, object{"gameId": "counter", "regionId": region, "idempotencyKey": id(), "settings": object{"visibility": "unlisted", "maxPlayers": 2, "maxSpectators": 0}})["roomId"]
		replacement.startWhenAvailable(room)
		replacement.join(room)
		replacement.command(0, c.MessageTypeDisconnect, object{})
	}
	// Each successful join tries an invalid ticket first. Only the valid one reaches OnClient.
	if engines.Load() != 6 || sockets.Load() != 14 || inspectors.Load() != 14 {
		t.Fatal("unexpected admission counts", engines.Load(), sockets.Load(), inspectors.Load())
	}
	t.Run("transport", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		_, err := gameclient.Ping(ctx, authority)
		check(t, err)
		host := guest(t, urls["eu"], authority)
		room := host.query(c.MessageTypeCreateRoom, object{"gameId": "counter", "regionId": "eu", "idempotencyKey": id(), "settings": object{"visibility": "unlisted", "maxPlayers": 8, "maxSpectators": 0}})["roomId"].(string)
		host.startWhenAvailable(room)
		for _, mode := range []gameclient.Protocol{gameclient.WebSocket, gameclient.TCP, gameclient.UDP, gameclient.OrderedRTC, gameclient.UnorderedRTC} {
			t.Log("start", mode)
			link, err := gameclient.Connect(ctx, gameclient.Config{BaseURL: authority, SocketURL: gameclient.SocketURL(urls["eu"], "/"), Room: room, Protocol: mode})
			check(t, err)
			defer link.Close()
			next := func() gameclient.State {
				select {
				case state := <-link.Updates:
					return state
				case <-link.Done():
					t.Fatal("no state", mode, link.Latency(mode))
					return gameclient.State{}
				}
			}
			next()
			check(t, link.Input(1, []byte{1}))
			for next().Ack == 0 {
			}
			// A state update and an independent probe can arrive in either order.
			for deadline := time.Now().Add(3 * time.Second); link.Latency(mode) <= 0 && time.Now().Before(deadline); {
				time.Sleep(10 * time.Millisecond)
			}
			if link.Latency(mode) <= 0 {
				t.Fatal("no RTT", mode)
			}
		}
	})
	for _, raw := range []string{"{", `{"type":"VerifyToken","data":{"token":"bad"}}`, `{"type":c.MessageTypeJoinRoom}`, `{"type":"VerifyToken","data":"invalid"}`} {
		req, err := http.NewRequest("POST", ins+"/us/placement", strings.NewReader(raw))
		check(t, err)
		req.Header.Set("X-Mme-Connection", "test")
		resp, err := http.DefaultClient.Do(req)
		check(t, err)
		var reply ports.PlacementResponse
		check(t, json.NewDecoder(resp.Body).Decode(&reply))
		resp.Body.Close()
		if reply.Error == "" {
			t.Fatal(raw)
		}
	}
}

func (p client) startWhenAvailable(code any) {
	p.t.Helper()
	for {
		p.command(0, c.MessageTypeStartSession, object{"roomId": code, "idempotencyKey": id()})
		var reply struct {
			Data struct {
				Result object `json:"startedSession"`
				Error  struct{ Code string }
			}
		}
		p.read(0, &reply)
		if reply.Data.Result != nil {
			return
		}
		if reply.Data.Error.Code != "capacity-exhausted" {
			p.t.Fatal(reply)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestUnavailableStorage(t *testing.T) {
	db := miniredis.RunT(t)
	t.Setenv("REDIS_ADDR", db.Addr())
	t.Setenv("QUEUE_DRIVER", "kafka")
	kafka, err := kfake.NewCluster(kfake.SeedTopics(1, queue.Topic("us")))
	check(t, err)
	defer kafka.Close()
	t.Setenv("KAFKA_ADDR", kafka.ListenAddrs()[0])
	t.Setenv("REGION", "us")
	t.Setenv("ENGINE_ZONE", "us-central1-a")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", t.TempDir()+"/missing.json")
	if _, err := engine.NewServer(t.Context(), testGame(), engine.FromEnv()); err == nil {
		t.Fatal("missing Engine power credentials")
	}
	t.Setenv("ENGINE_ZONE", "")
	eng, err := engine.NewServer(t.Context(), testGame(), engine.FromEnv())
	check(t, err)
	defer eng.Close()
	t.Setenv("AUTH_SIGNING_KEY", strings.Repeat("12", 32))
	t.Setenv("REGION_DIRECTORY", testRegions("http://us", "http://eu"))
	t.Setenv("ENGINE_HTTP", "")
	if _, err := inspector.NewServer(t.Context(), testGame().Describe(), queue.FromEnv()); err == nil {
		t.Fatal("missing regional endpoint")
	}
	t.Setenv("ENGINE_HTTP", "http://engine-us")
	for _, driver := range []string{"kafka", "unknown"} {
		cfg := queue.Config{Driver: driver}
		if host, err := inspector.NewServer(t.Context(), testGame().Describe(), cfg); err == nil || host != nil {
			t.Fatal("inspector admitted invalid queue", driver)
		}
		engCfg := engine.FromEnv()
		engCfg.Backends.QueueConfig = cfg
		if host, err := engine.NewServer(t.Context(), testGame(), engCfg); err == nil || host != nil {
			t.Fatal("engine admitted invalid queue", driver)
		}
	}
	t.Setenv("ENGINE_ZONE", "us-central1-a")
	if _, err := inspector.NewServer(t.Context(), testGame().Describe(), queue.FromEnv()); err == nil {
		t.Fatal("missing Inspector power credentials")
	}
	t.Setenv("ENGINE_ZONE", "")
	t.Setenv("AUTH_SIGNING_KEY", "")
	if _, err := notary.NewServer(t.Context()); err == nil {
		t.Fatal("shared key required")
	}
	t.Setenv("AUTH_SIGNING_KEY", strings.Repeat("12", 32))
	t.Setenv("SITE_BUCKET", "site")
	if _, err := notary.NewServer(t.Context()); err == nil {
		t.Fatal("unprotected Notary")
	}
	t.Setenv("SOCKET_SERVICE_ACCOUNT", "socket@example.org")
	t.Setenv("NOTARY_AUDIENCE", "https://notary")
	app, err := notary.NewServer(t.Context())
	check(t, err)
	defer app.Close()

	regional, err := inspector.NewServer(t.Context(), testGame().Describe(), queue.FromEnv())
	check(t, err)
	defer regional.Close()
	for _, tc := range []struct {
		app  *server.Server
		path string
		want int
	}{
		{app, "/connections", 403}, {app, "/verify", 403}, {app, "/us/placement", 405},
		{regional, "/us/placement", 200}, {regional, "/graphql", 404}, {regional, "/verify", 404}, {regional, "/connections", 404},
	} {
		w := httptest.NewRecorder()
		tc.app.ServeHTTP(w, httptest.NewRequest("POST", tc.path, nil))
		if w.Code != tc.want {
			t.Fatal(tc.path, w.Code)
		}
	}
	public := httptest.NewRecorder()
	app.ServeHTTP(public, httptest.NewRequest("GET", "/regions", nil))
	if public.Code != 200 || strings.Contains(public.Body.String(), "inspectorAddress") {
		t.Fatal(public.Body)
	}
	guestAPI := httptest.NewServer(app)
	defer guestAPI.Close()
	guestToken(t, guestAPI.URL)
	db.Close()
	w := httptest.NewRecorder()
	regional.ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	if w.Code != 200 {
		t.Fatal("inspector unavailable", w.Code)
	}
	for _, path := range []string{"/healthz", "/us/capacity", "/us/placements/id"} {
		method := "GET"
		if strings.Contains(path, "placements") {
			method = "POST"
		}
		w = httptest.NewRecorder()
		eng.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		if w.Code != 503 {
			t.Fatal(path, w.Code)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	t.Setenv("REGION", "us")
	if _, err := engine.NewServer(ctx, testGame(), engine.FromEnv()); err == nil {
		t.Fatal("cancelled engine")
	}
	if _, err := inspector.NewServer(ctx, testGame().Describe(), queue.FromEnv()); err == nil {
		t.Fatal("cancelled inspector")
	}
}

func testRegions(us, eu string) string {
	return `{"defaultId":"us","directoryRevision":1,"regions":[{"regionId":"us","inspectorAddress":"` + us + `","socketAddresses":["/us/"]},{"regionId":"eu","inspectorAddress":"` + eu + `","socketAddresses":["/eu/"]}]}`
}

// Two independent Engine processes share regional storage, never an inbox.
// A new room can spill to a worker while the old one retains its seats.
func TestGrowingRoomAcrossEngineSlots(t *testing.T) {
	t.Setenv("REGION", "us")
	t.Setenv("REDIS_ADDR", miniredis.RunT(t).Addr())
	t.Setenv("QUEUE_DRIVER", "kafka")
	t.Setenv("MILLSMESS_NAMESPACE", "")
	first, second := queue.Config{Node: 1}, queue.Config{Node: 2}
	kafka, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, first.Topic("us"), second.Topic("us")))
	check(t, err)
	t.Cleanup(kafka.Close)
	t.Setenv("KAFKA_ADDR", kafka.ListenAddrs()[0])
	var endpoints, ws []string
	for node := 1; node <= 2; node++ {
		cfg := engine.FromEnv()
		cfg.MaxSessions = 1
		cfg.Fleet.Node = node
		app, err := engine.NewServer(t.Context(), testGame(), cfg)
		endpoint := testService(t, app, err)
		endpoints = append(endpoints, endpoint)
		ws = append(ws, "ws"+endpoint[4:])
	}
	t.Setenv("AUTH_SIGNING_KEY", strings.Repeat("12", 32))
	t.Setenv("REGION_DIRECTORY", testRegions("http://inspector-us", "http://inspector-eu"))
	auth, err := notary.NewServer(t.Context())
	base := testService(t, auth, err)
	t.Setenv("NOTARY_URL", base)
	t.Setenv("ENGINE_HTTP", strings.Join(endpoints, ","))
	t.Setenv("ENGINE_URL", strings.Join(ws, ","))
	inspectorServer, err := inspector.NewServer(t.Context(), testGame().Describe(), queue.FromEnv())
	t.Setenv("INSPECTOR_URL", testService(t, inspectorServer, err))
	gateway, err := socket.NewServer(t.Context(), socket.FromEnv())
	url := testService(t, gateway, err, true)
	start := func(want string) (client, any) {
		host := guest(t, url, base)
		room := host.query(c.MessageTypeCreateRoom, object{"gameId": "counter", "regionId": "us", "idempotencyKey": id(), "settings": object{"visibility": "unlisted", "maxPlayers": 6, "maxSpectators": 0}})["roomId"]
		reply := host.query(c.MessageTypeStartSession, object{"roomId": room, "idempotencyKey": id()})
		if reply["engineId"] != want {
			t.Fatal(reply)
		}
		host.join(room)
		if state := host.state("0", 1); state.Node != want {
			t.Fatal(state)
		}
		return host, room
	}
	host, room := start("us-1")
	other, secondRoom := start("us-2")
	for _, code := range []any{room, secondRoom} {
		visitor := guest(t, url, base)
		visitor.join(code)
	}
	if host.state("0", 2).Node != "us-1" || other.state("0", 2).Node != "us-2" {
		t.Fatal("split room")
	}
}
