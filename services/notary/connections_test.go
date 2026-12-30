package notary

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

func TestConcurrentGlobalAdmission(t *testing.T) {
	a := testRuntime(t, WithConnectionsPerPrincipal(3))
	player := Principal{Player: c.PlayerID(rand.Text()), Expiry: time.Now().Add(time.Hour)}
	other := Principal{Player: c.PlayerID(rand.Text()), Expiry: player.Expiry}
	newRequest := func() *c.AdmitConnection {
		return &c.AdmitConnection{Data: c.AdmitConnectionData{ConnectionID: c.ConnectionID(rand.Text()), Generation: "1"}}
	}
	unrelated, err := a.connections.admit(t.Context(), newRequest(), other)
	check(t, err)
	type grant struct {
		id     c.ConnectionID
		events <-chan []byte
	}
	grants := make([]grant, 48)
	var wg sync.WaitGroup
	for i := range grants {
		wg.Go(func() {
			m := newRequest()
			events, err := a.connections.admit(t.Context(), m, player)
			if err != nil {
				t.Error(err)
				return
			}
			grants[i] = grant{m.Data.ConnectionID, events}
		})
	}
	wg.Wait()
	active := 0
	for _, g := range grants {
		select {
		case raw := <-g.events:
			var event c.ConnectionSuperseded
			check(t, json.Unmarshal(raw, &event))
			if event.Data.ConnectionID != g.id || event.Data.Generation != "1" {
				t.Fatal("misdirected eviction")
			}
		default:
			active++
		}
	}
	if active != 3 {
		t.Fatal("wrong number of live connections", active)
	}
	select {
	case <-unrelated:
		t.Fatal("another user was evicted")
	default:
	}
	aborted, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.connections.admit(aborted, newRequest(), player); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestAdmissionStartsStreamBeforeRevocation(t *testing.T) {
	a := testRuntime(t)
	server := httptest.NewServer(http.HandlerFunc(a.watch))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	m := c.AdmitConnection{MessageID: newMessageID(), Type: c.MessageTypeAdmitConnection, Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: c.CorrelationID(rand.Text()),
		Data: c.AdmitConnectionData{ConnectionID: c.ConnectionID(rand.Text()), Generation: "1", Token: a.guest(c.PlayerID(rand.Text())).Token}}
	raw, err := json.Marshal(m)
	check(t, err)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/connections", strings.NewReader(string(raw)))
	check(t, err)
	res, err := server.Client().Do(req)
	check(t, err)
	defer res.Body.Close()
	var start [1]byte
	_, err = io.ReadFull(res.Body, start[:])
	check(t, err)
	if res.StatusCode != http.StatusOK || start[0] != '\n' {
		t.Fatal("expected a blank line before the first revocation")
	}
}

func TestAdmissionRejectsInvalidToken(t *testing.T) {
	b := testRuntime(t)
	req := c.AdmitConnection{MessageID: newMessageID(), Type: c.MessageTypeAdmitConnection, Version: c.ProtocolVersion, OccurredAt: now(), CorrelationID: c.CorrelationID(rand.Text()), Data: c.AdmitConnectionData{ConnectionID: c.ConnectionID(rand.Text()), Generation: "1", Token: "invalid"}}
	raw, _ := json.Marshal(req)
	for status, body := range map[int]string{403: string(raw), 400: strings.Repeat("x", 65537)} {
		w := httptest.NewRecorder()
		b.watch(w, httptest.NewRequest("POST", "/connections", strings.NewReader(body)))
		if w.Code != status || len(b.connections.(*connectionLimit).users) != 0 {
			t.Fatal(w.Code)
		}
	}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func testRuntime(t *testing.T, options ...Option) *Authority {
	t.Helper()
	a, err := NewAuthority(t.Context(), [32]byte{}, options...)
	check(t, err)
	t.Cleanup(func() { a.Service().HardStop() })
	return a
}
func TestGlobalConnectionLimits(t *testing.T) {
	const key = "MILLSMESS_NOTARY_CONNECTIONS_PER_PRINCIPAL"
	for _, raw := range []string{"", "1.5", "-1", "0", "17"} {
		t.Setenv(key, raw)
		if _, err := NewAuthority(t.Context(), [32]byte{}); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	t.Setenv(key, "invalid")
	if a := testRuntime(t, WithConnectionsPerPrincipal(3)); a.maxConnections != 3 {
		t.Fatal("explicit limit must override the environment")
	}
	t.Setenv(key, "1")
	one := testRuntime(t)
	many := testRuntime(t, WithConnectionsPerPrincipal(16))
	player := Principal{Player: c.PlayerID(rand.Text()), Expiry: time.Now().Add(time.Hour)}
	for lobby, limit := range map[*Authority]int{one: 1, many: 16} {
		var active []<-chan []byte
		for i := 0; i <= limit; i++ {
			m := &c.AdmitConnection{Data: c.AdmitConnectionData{ConnectionID: c.ConnectionID(rand.Text()), Generation: c.Counter(strconv.Itoa(i + 1))}}
			done, err := lobby.connections.admit(t.Context(), m, player)
			check(t, err)
			if _, err := lobby.connections.admit(t.Context(), m, player); err != denied {
				t.Fatal("duplicate", err)
			}
			active = append(active, done)
		}
		for i, done := range active {
			select {
			case raw := <-done:
				var event c.ConnectionSuperseded
				if i != 0 || json.Unmarshal(raw, &event) != nil || event.Data.Generation != "1" {
					t.Fatal("wrong connection evicted", i)
				}
			default:
				if i == 0 {
					t.Fatal("oldest still active", limit)
				}
			}
		}
	}
}
