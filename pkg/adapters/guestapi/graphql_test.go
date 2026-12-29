package guestapi

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/valyala/fasthttp"
	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/server"
)

func TestRegistrationAfterStartup(t *testing.T) {
	r := server.NewRouter()
	r.Freeze()
	defer func() {
		if recover() == nil {
			t.Fatal("registration after startup")
		}
	}()
	GraphQL{Router: r}.Handler(0, nil)
}

func TestFastHandlerConcurrentOperations(t *testing.T) {
	handler := GraphQL{}.FastHandler(time.Minute, func(ctx context.Context, remote string) (c.GuestAccess, error) {
		return c.GuestAccess{PlayerID: c.PlayerID(remote), Token: remote}, ctx.Err()
	})
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			addr := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1500 + i}
			var req fasthttp.Request
			req.Header.SetMethod("POST")
			req.SetBodyString(`{"query":"query Life { guestTokenLifetimeSeconds } mutation Issue { result:issueGuestToken { playerId token } }","operationName":"Issue"}`)
			var ctx fasthttp.RequestCtx
			ctx.Init(&req, addr, nil)
			handler(&ctx)
			var result struct {
				Data struct{ Result c.GuestAccess }
			}
			if err := json.Unmarshal(ctx.Response.Body(), &result); err != nil || result.Data.Result.Token != addr.String() || string(result.Data.Result.PlayerID) != addr.String() {
				t.Errorf("remote %s got %s (%v)", addr, ctx.Response.Body(), err)
			}
			if string(ctx.Response.Header.Peek("Cache-Control")) != "no-store" || string(ctx.Response.Header.ContentType()) != "application/json" {
				t.Error("response headers", ctx.Response.Header.String())
			}
		})
	}
	wg.Wait()
}

func TestFastHandlerRejectsInvalidRequest(t *testing.T) {
	handler := GraphQL{}.FastHandler(time.Minute, nil)
	for _, body := range []string{"{", `{"query":"{ guestTokenLifetimeSeconds }","variables":[]}`, strings.Repeat(" ", maxBody) + `{"query":"{ guestTokenLifetimeSeconds }"}`} {
		var req fasthttp.Request
		req.Header.SetMethod("POST")
		req.SetBodyString(body)
		var ctx fasthttp.RequestCtx
		ctx.Init(&req, nil, nil)
		handler(&ctx)
		if ctx.Response.StatusCode() != 400 {
			t.Error(ctx.Response.StatusCode())
		}
	}
}

func TestGeneratedGuestSchema(t *testing.T) {
	handler := GraphQL{}.FastHandler(time.Minute, nil)
	var request fasthttp.Request
	request.Header.SetMethod("POST")
	request.SetBodyString(`{"query":"{__type(name:\"GuestAccess\"){fields{name type{kind ofType{name}}}}}"}`)
	var ctx fasthttp.RequestCtx
	ctx.Init(&request, nil, nil)
	handler(&ctx)
	var result struct {
		Data struct {
			Guest struct {
				Fields []struct {
					Name string
					Type struct {
						Kind   string
						OfType struct{ Name string }
					}
				}
			} `json:"__type"`
		}
	}
	if err := json.Unmarshal(ctx.Response.Body(), &result); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"playerId": "ID", "token": "String", "expiresAt": "String"}
	for _, field := range result.Data.Guest.Fields {
		if field.Type.Kind != "NON_NULL" || field.Type.OfType.Name != want[field.Name] {
			t.Fatal(string(ctx.Response.Body()))
		}
		delete(want, field.Name)
	}
	if len(want) != 0 {
		t.Fatal("missing fields", want, string(ctx.Response.Body()))
	}
}
