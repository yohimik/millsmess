package server

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"testing"
	"time"
)

func serve(t *testing.T, app *Server) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { done <- app.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return ln.Addr().String()
}

func TestUpgradeKeepsReadAhead(t *testing.T) {
	app := New(context.Background())
	app.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		if _, _, err := http.NewResponseController(w).Hijack(); err != http.ErrHijacked {
			t.Error("second hijack", err)
		}
		conn.SetDeadline(time.Now().Add(time.Second))
		var frame [3]byte
		if _, err := io.ReadFull(rw, frame[:]); err != nil {
			t.Error(err)
			return
		}
		if _, err := conn.Write(frame[:]); err != nil {
			t.Error(err)
		}
	})
	addr := serve(t, app)
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	const frame = "\x81\x01x"
	fmt.Fprintf(conn, "GET /ws HTTP/1.1\r\nHost: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n%s", addr, frame)
	var got [3]byte
	if _, err := io.ReadFull(conn, got[:]); err != nil || string(got[:]) != frame {
		t.Fatal("lost first frame", err)
	}
}

func TestStreamWriteAfterDisconnect(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	client.Close()
	w := &streamWriter{conn: server}
	w.Flush()
	if n, err := w.Write([]byte("event")); n != 0 || err == nil {
		t.Fatal("lost flush error", n, err)
	}
}

type failedStart struct{ lifecycle }

func (l *failedStart) Start() error { return l.err }

func TestServeRollsBackFailedStartup(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	app := New(t.Context())
	svc := &failedStart{lifecycle{err: context.Canceled}}
	app.Manage(svc)
	var closed int
	app.OnClose(func() { closed++ })
	if err := app.Serve(t.Context(), ln); err != svc.err {
		t.Fatal(err)
	}
	app.Close()
	if closed != 1 || svc.forced.Load() != 1 || ln.Close() == nil {
		t.Fatal("startup rollback failed")
	}
}

func TestStreamDisconnect(t *testing.T) {
	app := New(context.Background())
	released := make(chan struct{})
	app.HandleStream("POST /watch", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(released)
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Write([]byte{'\n'})
		http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}))
	addr := serve(t, app)
	res, err := (&http.Client{Timeout: 3 * time.Second}).Post("http://"+addr+"/watch", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	res.Body.Close()
	if line != "\n" || err != nil {
		t.Fatal(line, err)
	}
	select {
	case <-released:
	case <-time.After(time.Second):
		app.Close()
		t.Fatal("client disconnect did not release stream")
	}
}

func TestCleanupEvents(t *testing.T) {
	s := New(t.Context())
	var calls []int
	if s.OnClose(nil) {
		t.Fatal("nil listener")
	}
	for i := range 3 {
		if !s.OnClose(func() { calls = append(calls, i) }) {
			t.Fatal("listener rejected")
		}
	}
	if err := s.SoftStop(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if !slices.Equal(calls, []int{2, 1, 0}) || s.OnClose(func() {}) {
		t.Fatal(calls)
	}
}
