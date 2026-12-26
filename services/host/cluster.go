package host

import (
	"context"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/staringfun/millsmess/pkg/adapters/gcpubsub"
	"github.com/staringfun/millsmess/pkg/adapters/guestapi"
	"github.com/staringfun/millsmess/pkg/adapters/kafka"
	placementhttp "github.com/staringfun/millsmess/pkg/adapters/placement"
	"github.com/staringfun/millsmess/pkg/adapters/redisstore"
	"github.com/staringfun/millsmess/pkg/ports"
	"github.com/staringfun/millsmess/pkg/session"
	"github.com/staringfun/millsmess/services/engine"
	"github.com/staringfun/millsmess/services/inspector"
	"github.com/staringfun/millsmess/services/socket"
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

type config struct {
	role, region, inspector, engine, redis, kafka, queue, project string
	profile                                                       session.Profile
	module                                                        engine.Module
}

func environment(role string) config {
	return config{
		role: role, region: os.Getenv("REGION"), inspector: os.Getenv("INSPECTOR_URL"), engine: os.Getenv("ENGINE_URL"),
		redis: os.Getenv("REDIS_ADDR"), kafka: os.Getenv("KAFKA_ADDR"), queue: os.Getenv("QUEUE_DRIVER"), project: os.Getenv("GOOGLE_CLOUD_PROJECT"),
	}
}

func openQueue(ctx context.Context, cfg config) (ports.Queue, error) {
	var inbox string
	if cfg.role == "engine" {
		inbox = topic(cfg.region)
	}
	switch cfg.queue {
	case "", "kafka":
		if cfg.kafka == "" {
			return nil, invalid
		}
		return kafka.Open(strings.Split(cfg.kafka, ","), inbox)
	case "pubsub":
		if inbox != "" {
			return gcpubsub.Open(ctx, cfg.project, inbox)
		}
		return gcpubsub.Open(ctx, cfg.project, "", topic("us"), topic("eu"))
	default:
		return nil, invalid
	}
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
	var db ports.Handoff
	var broker ports.Queue
	var stopped atomic.Bool
	transport, err := webSocketTransport()
	if err != nil {
		return fail(err)
	}
	if cfg.role != "inspector" && ((cfg.role != "socket" && cfg.role != "engine") || (cfg.region != "us" && cfg.region != "eu")) {
		return fail(invalid)
	}
	if cfg.role == "engine" {
		cfg.profile = cfg.module.Describe()
		if err := cfg.profile.Validate(); err != nil {
			return fail(err)
		}
	}
	if cfg.role == "socket" {
		base, err := url.Parse(cfg.inspector)
		if err != nil || base.Host == "" || cfg.engine == "" {
			return fail(invalid)
		}
		svc, err := socket.New(ctx, &proxy{inspector: placementhttp.HTTP{Endpoint: cfg.inspector + "/" + cfg.region + "/placement", Client: http.DefaultClient}, dialer: transport, engine: cfg.engine})
		if err != nil {
			return fail(err)
		}
		closers = append(closers, svc.Stop)
		app := &runtime{sock: svc}
		mux.HandleFunc("GET /ws", svc.Gateway(transport, app.play))
		mux.Handle("POST /graphql", httputil.NewSingleHostReverseProxy(base))
		mountWeb(mux, cfg.region)
	} else {
		if cfg.redis == "" {
			return fail(invalid)
		}
		db = redisstore.Open(cfg.redis)
		closers = append(closers, db.Close)
		var err error
		broker, err = openQueue(ctx, cfg)
		if err != nil {
			return fail(err)
		}
		closers = append(closers, broker.Close)
		var guests *inspector.Guests
		if cfg.role == "inspector" {
			guests = inspector.NewGuests([32]byte{})
		}
		for _, region := range []string{"us", "eu"} {
			a := &runtime{profile: cfg.profile, module: cfg.module, region: region, rooms: map[string]*room{}, online: map[string]*peer{}}
			w := &worker{id: region + "-1", runtime: a}
			a.workers = []*worker{w}
			if cfg.role == "inspector" {
				a.commands = &inspector.EngineCommands{Topic: topic(region), Publisher: broker, Confirmations: db}
				a.Guests = guests
				a.ins, err = inspector.New(ctx, a)
				if err != nil {
					return fail(err)
				}
				closers = append(closers, a.ins.Stop)
				if region == "us" {
					mux.HandleFunc("POST /graphql", guests.PublicAPI(guestapi.GraphQL{}, a.ins))
				}
				mux.Handle("POST /"+region+"/placement", &placement{runtime: a})
			} else if region == cfg.region {
				a.handoff = db
				w.service, err = engine.New(ctx, &regionalEngine{worker: w})
				if err != nil {
					return fail(err)
				}
				closers = append(closers, w.service.Stop)
				go w.run()
				done := make(chan struct{})
				go func() {
					defer close(done)
					if err := w.service.ConsumeInbox(ctx, broker); err != nil && ctx.Err() == nil {
						log.Printf("engine inbox stopped: %v", err)
					}
					stopped.Store(true)
				}()
				closers = append(closers, func() { <-done })
				mux.HandleFunc("GET /session", func(out http.ResponseWriter, r *http.Request) {
					transport.Accept(ctx, func(ctx context.Context, s socket.Stream) { w.link(ctx, r, s) })(out, r)
				})
			}
		}
	}
	mux.HandleFunc("GET /healthz", func(out http.ResponseWriter, r *http.Request) {
		probe, stop := context.WithTimeout(r.Context(), 2*time.Second)
		defer stop()
		if db != nil && (stopped.Load() || db.Ping(probe) != nil || broker.Ping(probe) != nil) {
			http.Error(out, "unavailable", 503)
			return
		}
		out.WriteHeader(200)
	})
	return mux, closeAll, nil
}
