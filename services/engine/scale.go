package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/yohimik/millsmess/pkg/adapters/gce"
)

// FleetConfig is provided by the VM, independent of the Swarm task ID.
type FleetConfig struct {
	Node, Count        int
	Cores              float64
	PublicIP, Previous string
}

type scaleTarget interface {
	TargetSize(context.Context) (int, error)
	StartIfStopped(context.Context) (bool, error)
}

type scaler struct {
	next     scaleTarget
	previous string
	meter    hostMeter
	hot      int
	retry    time.Time
}

type hostMeter struct {
	read        func(string) ([]byte, error)
	cores       float64
	busy, total uint64
}

func (m *hostMeter) sample() int {
	cpu, err := m.read("/proc/stat")
	if err != nil {
		return 0
	}
	mem, err := m.read("/proc/meminfo")
	if err != nil {
		return 0
	}
	var user, nice, system, idle, wait, irq, soft, steal uint64
	if _, err := fmt.Sscanf(string(cpu), "cpu %d %d %d %d %d %d %d %d", &user, &nice, &system, &idle, &wait, &irq, &soft, &steal); err != nil {
		return 0
	}
	var ram, free, available uint64
	if _, err := fmt.Sscanf(string(mem), "MemTotal: %d kB\nMemFree: %d kB\nMemAvailable: %d kB", &ram, &free, &available); err != nil || ram == 0 || available > ram {
		return 0
	}
	busy := user + nice + system + irq + soft
	total := busy + idle + wait + steal
	usage := int(100 * (ram - available) / ram)
	// /proc/stat covers the whole host. A shared-core VM sustains only a
	// fraction of its visible CPUs. Exclude guest time (already in user).
	if m.total != 0 && total > m.total && busy >= m.busy {
		cpus := strings.Count(string(cpu), "\ncpu")
		usage = max(usage, int(100*float64(busy-m.busy)*float64(cpus)/(float64(total-m.total)*m.cores)))
	}
	m.busy, m.total = busy, total
	return min(100, usage)
}

func (cfg *Config) loadFleet(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var f FleetConfig
	if json.Unmarshal(data, &f) != nil || f.Node < 1 || f.Node > f.Count || f.Cores <= 0 || f.PublicIP == "" || cfg.Zone == "" || f.Node > 1 && f.Previous == "" {
		return errors.New("invalid VM fleet configuration")
	}
	cfg.Fleet = f
	cfg.ICEIP = f.PublicIP
	return nil
}

func (n *worker) configureFleet(ctx context.Context, cfg Config) error {
	f := cfg.Fleet
	s := &scaler{previous: f.Previous, meter: hostMeter{read: os.ReadFile, cores: f.Cores}}
	if f.Node < f.Count {
		target := cfg.Backends.QueueConfig
		target.Node = f.Node + 1
		vm, err := gce.New(ctx, target.Project, cfg.Zone, target.Group(cfg.Region))
		if err != nil {
			return err
		}
		s.next = vm
	}
	n.scaling = s
	return nil
}

// One predecessor per slot prevents parallel scale-out decisions. Keep
// parents alive while descendants need the region's manager and Redis.
func (s *scaler) refresh(ctx context.Context, p *pool, now time.Time) bool {
	p.mu.Lock()
	active := p.occupied()
	idle := !p.lastActive.IsZero() && now.Sub(p.lastActive) >= time.Minute
	rooms := len(p.rooms)
	p.mu.Unlock()
	usage := s.meter.sample()
	p.pressure.Store(int32(usage))
	if active && usage >= 60 {
		s.hot++
	} else {
		s.hot = 0
	}
	check, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if s.next != nil && s.hot >= 3 && !now.Before(s.retry) {
		s.retry = now.Add(30 * time.Second)
		if _, err := s.next.StartIfStopped(check); err != nil {
			s.retry = now.Add(5 * time.Second)
		}
	}
	if active || !idle {
		return false
	}
	if s.next != nil {
		if size, err := s.next.TargetSize(check); err != nil || size > 0 {
			return true
		}
	}
	if rooms == 0 && s.previous != "" {
		req, err := http.NewRequestWithContext(check, http.MethodGet, s.previous+"/occupancy", nil)
		if err != nil {
			return false
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return false
		}
		res.Body.Close()
		pressure, _ := strconv.Atoi(res.Header.Get("X-Mme-Pressure"))
		return res.StatusCode == http.StatusOK && pressure >= 50
	}
	return false
}
