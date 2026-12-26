package main

import (
	"context"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/staringfun/millsmess/services/engine"
	"github.com/staringfun/millsmess/services/inspector"
	"github.com/staringfun/millsmess/services/socket"
	"github.com/twmb/franz-go/pkg/kgo"
)

func healthcheck(addr string) error {
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Get("http://" + addr + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return capacity
	}
	return nil
}

func topic(region string) string { return "mme." + region + ".engine.node-1" }

type config struct{ role, region, inspector, engine, redis, kafka string }

func environment(role string) config {
	return config{role, os.Getenv("REGION"), os.Getenv("INSPECTOR_URL"), os.Getenv("ENGINE_URL"), os.Getenv("REDIS_ADDR"), os.Getenv("KAFKA_ADDR")}
}

func cluster(parent context.Context, cfg config) (http.Handler, func(), error) {
	ctx, cancel := context.WithCancel(parent)
	closers := []func(){}
	closeAll := func() {
		cancel()
		for i := len(closers) - 1; i >= 0; i-- {
			closers[i]()
		}
	}
	fail := func(err error) (http.Handler, func(), error) { closeAll(); return nil, nil, err }
	mux := http.NewServeMux()
	var db *redis.Client
	var broker *kgo.Client
	if cfg.role != "inspector" && ((cfg.role != "socket" && cfg.role != "engine") || (cfg.region != "us" && cfg.region != "eu")) {
		return fail(invalid)
	}
	if cfg.role == "socket" {
		base, err := url.Parse(cfg.inspector)
		if err != nil || base.Host == "" || cfg.engine == "" {
			return fail(invalid)
		}
		svc, err := socket.New(ctx, &proxy{inspector: cfg.inspector + "/" + cfg.region, engine: cfg.engine})
		if err != nil {
			return fail(err)
		}
		closers = append(closers, svc.Stop)
		app := &arena{sock: svc}
		mux.HandleFunc("GET /ws", svc.Gateway(app.play))
		mux.Handle("POST /graphql", httputil.NewSingleHostReverseProxy(base))
		mountWeb(mux, cfg.region)
	} else {
		if cfg.redis == "" || cfg.kafka == "" {
			return fail(invalid)
		}
		db = redis.NewClient(&redis.Options{Addr: cfg.redis, ContextTimeoutEnabled: true})
		closers = append(closers, func() { db.Close() })
		opts := []kgo.Opt{kgo.SeedBrokers(cfg.kafka), kgo.AllowAutoTopicCreation()}
		if cfg.role == "engine" {
			name := topic(cfg.region)
			opts = append(opts, kgo.ConsumeTopics(name), kgo.ConsumerGroup(name), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
		}
		var err error
		broker, err = kgo.NewClient(opts...)
		if err != nil {
			return fail(err)
		}
		closers = append(closers, broker.Close)
		var guests *inspector.Guests
		if cfg.role == "inspector" {
			guests = inspector.NewGuests([32]byte{})
		}
		for _, region := range []string{"us", "eu"} {
			q := &inbox{db: db, broker: broker, region: region}
			a := &arena{region: region, queue: q, rooms: map[string]*room{}, online: map[string]*peer{}}
			w := &worker{id: region + "-1", arena: a}
			a.workers = []*worker{w}
			if cfg.role == "inspector" {
				a.Guests = guests
				a.ins, err = inspector.New(ctx, a)
				if err != nil {
					return fail(err)
				}
				closers = append(closers, a.ins.Stop)
				if region == "us" {
					mux.HandleFunc("POST /graphql", guests.GraphQL(a.ins))
				}
				mux.Handle("POST /"+region+"/placement", &placement{arena: a})
			} else if region == cfg.region {
				w.service, err = engine.New(ctx, &regionalEngine{worker: w})
				if err != nil {
					return fail(err)
				}
				closers = append(closers, w.service.Stop)
				go w.run()
				go q.consume(ctx, w.service)
				mux.HandleFunc("GET /session", func(out http.ResponseWriter, r *http.Request) {
					socket.Accept(ctx, func(ctx context.Context, s socket.Stream) { w.link(ctx, r, s) })(out, r)
				})
			}
		}
	}
	mux.HandleFunc("GET /healthz", func(out http.ResponseWriter, r *http.Request) {
		probe, stop := context.WithTimeout(r.Context(), 2*time.Second)
		defer stop()
		if db != nil && (db.Ping(probe).Err() != nil || broker.Ping(probe) != nil) {
			http.Error(out, "unavailable", 503)
			return
		}
		out.WriteHeader(200)
	})
	return mux, closeAll, nil
}
