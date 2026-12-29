package server

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"strings"

	"github.com/valyala/fasthttp"
	"github.com/valyala/fasthttp/fasthttpadaptor"
)

// A native fasthttp hijack hands off the buffered reader as well as the socket.
// The generic HTTP adapter hijacks the raw socket, losing read-ahead, and its
// context only closes on server shutdown. Take over long-lived requests here.
func (s *Server) fastHandler() fasthttp.RequestHandler {
	return fasthttpadaptor.NewFastHTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fast := r.Context().Value(fasthttpadaptor.RequestCtxKey).(*fasthttp.RequestCtx)
		upgrade := r.Method == http.MethodGet && fast.Request.Header.ConnectionUpgrade() &&
			strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
		if !upgrade {
			match, _ := s.mux.Handler(r)
			if _, stream := match.(streamRoute); !stream {
				s.ServeHTTP(w, r)
				return
			}
		}
		// Request strings were copied by the adapter. Detach the body and context
		// before returning the pooled RequestCtx to fasthttp.
		req := r.WithContext(s.Context)
		req.Body = io.NopCloser(bytes.NewReader(bytes.Clone(fast.PostBody())))
		fast.HijackSetNoResponse(true)
		fast.Hijack(func(conn net.Conn) {
			defer conn.Close()
			defer func() {
				if failure := recover(); failure != nil && failure != http.ErrAbortHandler {
					log.Printf("stream handler panic (%T)", failure)
				}
			}()
			ctx, cancel := context.WithCancel(req.Context())
			defer cancel()
			stop := context.AfterFunc(ctx, func() { conn.Close() })
			defer stop()
			if !upgrade {
				// This stream owns the connection. No later requests can be pipelined.
				go func() {
					var b [1]byte
					conn.Read(b[:])
					cancel()
				}()
			}
			writer := &streamWriter{conn: conn, header: make(http.Header)}
			s.ServeHTTP(writer, req.WithContext(ctx))
			writer.WriteHeader(http.StatusOK)
		})
	}))
}

// Streams are connection-delimited. WebSocket handlers take ownership before
// any HTTP status or body is written.
type streamWriter struct {
	conn   net.Conn
	header http.Header
	sent   bool
	err    error
}

func (w *streamWriter) Header() http.Header { return w.header }
func (w *streamWriter) WriteHeader(status int) {
	if w.sent {
		return
	}
	w.sent = true
	var h fasthttp.ResponseHeader
	h.SetStatusCode(status)
	for k, values := range w.header {
		for _, v := range values {
			h.Add(k, v)
		}
	}
	h.SetConnectionClose()
	_, w.err = h.WriteTo(w.conn)
}
func (w *streamWriter) Flush() { _ = w.FlushError() }
func (w *streamWriter) FlushError() error {
	w.WriteHeader(http.StatusOK)
	return w.err
}
func (w *streamWriter) Write(p []byte) (int, error) {
	if err := w.FlushError(); err != nil {
		return 0, err
	}
	return w.conn.Write(p)
}
func (w *streamWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if w.sent {
		return nil, nil, http.ErrHijacked
	}
	w.sent = true
	return w.conn, bufio.NewReadWriter(bufio.NewReader(w.conn), bufio.NewWriter(w.conn)), nil
}
