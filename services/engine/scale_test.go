package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

type fakeSlot struct {
	size, starts int
	err          error
}

func (s *fakeSlot) TargetSize(context.Context) (int, error) { return s.size, s.err }
func (s *fakeSlot) StartIfStopped(context.Context) (bool, error) {
	s.starts++
	s.size = 1
	return true, s.err
}

func TestScaleAtSustainedPressure(t *testing.T) {
	var cpu, ram string
	m := hostMeter{cores: .25, read: func(name string) ([]byte, error) {
		if name == "/proc/stat" {
			return []byte(cpu), nil
		}
		return []byte(ram), nil
	}}
	memory := func(available int) string {
		return fmt.Sprintf("MemTotal: 1000 kB\nMemFree: 90 kB\nMemAvailable: %d kB\n", available)
	}
	times := func(busy, idle int) string {
		return fmt.Sprintf("cpu  %d 0 0 %d 0 0 0 0 0 0\ncpu0 0\ncpu1 0\n", busy, idle)
	}
	cpu, ram = times(0, 100), memory(700)
	if m.sample() != 30 {
		t.Fatal("baseline")
	}
	cpu = times(15, 285)
	if m.sample() != 60 {
		t.Fatal("shared CPU budget")
	}
	cpu = times(15, 485)
	if m.sample() != 30 {
		t.Fatal("idle cpu")
	}
	p := newPool(testGame(), nil)
	p.rooms["a"] = &room{players: []*participant{{}}}
	slot := &fakeSlot{}
	sc := &scaler{next: slot, meter: m}
	now := time.Now()
	for i, free := range []int{400, 400, 410, 400, 400, 400, 400, 400} {
		ram = memory(free)
		sc.refresh(t.Context(), p, now.Add(time.Duration(i)*5*time.Second))
		if (i < 5 && slot.starts != 0) || (i >= 5 && slot.starts != 1) {
			t.Fatal(i, slot.starts)
		}
	}
	delete(p.rooms, "a")
	p.lastActive = now.Add(-time.Hour)
	if !sc.refresh(t.Context(), p, now) {
		t.Fatal("manager cannot exit before a worker")
	}
	slot.size = 0
	if sc.refresh(t.Context(), p, now) {
		t.Fatal("idle manager")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("X-Mme-Pressure", "52") }))
	sc.next = nil
	sc.previous = srv.URL
	if !sc.refresh(t.Context(), p, now) {
		t.Fatal("warm standby dropped within hysteresis")
	}
	srv.Close()
	if sc.refresh(t.Context(), p, now) {
		t.Fatal("orphaned idle worker")
	}
	sc.previous = ":"
	if sc.refresh(t.Context(), p, now) {
		t.Fatal("invalid address")
	}
}

func TestFleetConfiguration(t *testing.T) {
	cfg := Config{Zone: "test"}
	file := t.TempDir() + "/vm"
	if cfg.loadFleet(file) == nil {
		t.Fatal("missing node")
	}
	for _, data := range []string{"{}", `{"node":2,"count":2,"cores":0.25,"publicIP":"192.0.2.1"}`, `{"node":2,"count":2,"cores":0.25,"publicIP":"192.0.2.1","previous":"http://previous"}`} {
		check(t, os.WriteFile(file, []byte(data), 0600))
		if err := cfg.loadFleet(file); (err == nil) != (cfg.Fleet.Node == 2) {
			t.Fatal(data, err)
		}
	}
	w := newPool(testGame(), nil).newWorker("us-2", 32)
	check(t, w.configureFleet(t.Context(), cfg))
	if w.scaling.next != nil || cfg.ICEIP != "192.0.2.1" {
		t.Fatal(cfg)
	}
	cfg.Fleet.Node = 1
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", file+".missing")
	if w.configureFleet(t.Context(), cfg) == nil {
		t.Fatal("missing group identity")
	}
}

func TestHostMetricsUnavailable(t *testing.T) {
	for _, fail := range []string{"/proc/stat", "/proc/meminfo", "badcpu", "badmem"} {
		m := hostMeter{cores: 1, read: func(path string) ([]byte, error) {
			if path == fail {
				return nil, os.ErrNotExist
			}
			if fail == "badmem" && path == "/proc/stat" {
				return []byte("cpu 1 1 1 1 1 1 1 1"), nil
			}
			return nil, nil
		}}
		if m.sample() != 0 {
			t.Fatal(fail)
		}
	}
}
