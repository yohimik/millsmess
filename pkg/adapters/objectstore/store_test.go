package objectstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"io"
	"io/fs"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"google.golang.org/api/option"
)

// Exercise the real JSON API client, including conditional multipart creates.
func testCloud(t *testing.T) Store {
	var mu sync.Mutex
	var data []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case "POST":
			if r.URL.Query().Get("ifGenerationMatch") != "0" {
				t.Error("missing create precondition")
			}
			if data != nil {
				w.WriteHeader(412)
				return
			}
			_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			m := multipart.NewReader(r.Body, params["boundary"])
			meta, _ := m.NextPart()
			b, _ := io.ReadAll(meta)
			if !bytes.Contains(b, []byte(`"name":"r/session/a"`)) {
				t.Errorf("bad key %s", b)
			}
			part, _ := m.NextPart()
			data, _ = io.ReadAll(part)
			io.WriteString(w, "{}")
		case "GET":
			if data == nil {
				w.WriteHeader(404)
				return
			}
			w.Write(data)
		case "DELETE":
			if data == nil {
				w.WriteHeader(404)
				return
			}
			data = nil
			w.WriteHeader(204)
		}
	}))
	t.Cleanup(srv.Close)
	store, err := GoogleCloud(t.Context(), "bucket", option.WithEndpoint(srv.URL+"/"), option.WithoutAuthentication())
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestStores(t *testing.T) {
	local, err := Filesystem(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]Store{"fs": local, "cloud": testCloud(t)} {
		t.Run(name, func(t *testing.T) {
			defer s.Close()
			ctx := t.Context()
			key := "/r/session/a"
			for _, bad := range []string{"", "//r", "/r/../a", "/a\\b", "./a"} {
				if s.Put(ctx, bad, nil) == nil || s.Delete(ctx, bad) == nil {
					t.Fatal(bad)
				}
				if _, err := s.Get(ctx, bad); err == nil {
					t.Fatal(bad)
				}
			}
			if compare(ctx, s, key, nil) == nil {
				t.Fatal("missing")
			}
			b := []byte("private")
			for range 2 {
				if err := s.Put(ctx, key, b); err != nil {
					t.Fatal(err)
				}
			}
			if !errors.Is(s.Put(ctx, key, []byte("changed")), fs.ErrExist) {
				t.Fatal("overwritten")
			}
			if compare(ctx, s, key, b) != nil {
				t.Fatal("corrupt")
			}
			for range 2 {
				if err := s.Delete(ctx, key); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(ctx)
			cancel()
			if s.Put(ctx, key, nil) == nil {
				t.Fatal("cancelled")
			}
			if _, err := s.Get(ctx, key); err == nil {
				t.Fatal("cancelled read")
			}
		})
	}
	if _, err := Filesystem(""); err == nil {
		t.Fatal("no root")
	}
	if _, err := GoogleCloud(t.Context(), "gs://bad"); err == nil {
		t.Fatal("bad bucket")
	}
	if _, err := GoogleCloud(t.Context(), "bucket", option.WithCredentialsFile(t.TempDir()+"/absent")); err == nil {
		t.Fatal("credentials")
	}
	dir := t.TempDir()
	if err := os.Symlink(t.TempDir(), dir+"/escape"); err != nil {
		t.Fatal(err)
	}
	s, _ := Filesystem(dir)
	defer s.Close()
	if s.Put(t.Context(), "escape/dir/a", nil) == nil {
		t.Fatal("escaped")
	}
}

func TestEnvelope(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	e, err := NewEnvelope(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("message")
	b := e.Seal("/a", data)
	got, err := Open(key, "/a", b)
	if err != nil || !bytes.Equal(got, data) || bytes.Equal(b, e.Seal("/a", data)) {
		t.Fatal(err)
	}
	if _, err := Open(key, "/b", b); err == nil {
		t.Fatal("relocation")
	}
	if _, err := OpenWith("/a", b, func([]byte) ([]byte, error) { return []byte("bad"), nil }); err == nil {
		t.Fatal("wrong key size")
	}
	b[7] ^= 1
	for _, bad := range [][]byte{nil, b[:6], b} {
		if _, err := Open(key, "/a", bad); err == nil {
			t.Fatal("tamper")
		}
	}
}

func TestClosedAndInvalidKeys(t *testing.T) {
	s, err := Filesystem(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s.Put(t.Context(), "a", []byte("x")) == nil {
		t.Fatal("closed")
	}
	if _, err := NewEnvelope(&rsa.PublicKey{}); err == nil {
		t.Fatal("invalid key")
	}
}

func TestRecordingContentType(t *testing.T) {
	for _, sample := range []struct{ key, data, want string }{
		{"direct.mp4", "\x00\x00\x00\x18ftypiso5", "video/mp4"},
		{"history.json", "{}", "application/json"},
		{"sealed.mp4", "MME1\x01\x80wrapped", "application/octet-stream"},
		{"history.json", "MME1wrapped", "application/octet-stream"},
		{"short.mp4", "ftyp", "application/octet-stream"},
	} {
		if got := contentType(sample.key, []byte(sample.data)); got != sample.want {
			t.Errorf("%s: %s", sample.key, got)
		}
	}
}
