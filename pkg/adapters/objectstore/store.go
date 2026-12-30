// Package objectstore provides create-only recording storage. Keys are relative
// to a private bucket or directory, even when written with a leading slash.
package objectstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"

	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	"google.golang.org/api/storage/v1"
)

type Store interface {
	Put(context.Context, string, []byte) error
	Get(context.Context, string) (io.ReadCloser, error)
	Delete(context.Context, string) error
	Close() error
}

func Valid(key string) bool {
	name := strings.TrimPrefix(key, "/")
	return len(name) <= 1024 && name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\\x00\r\n")
}

type filesystem struct{ root *os.Root }

func Filesystem(dir string) (Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &filesystem{root}, nil
}

func (s *filesystem) Close() error { return s.root.Close() }
func (s *filesystem) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if !Valid(key) {
		return nil, fs.ErrInvalid
	}
	return s.root.Open(strings.TrimPrefix(key, "/"))
}
func (s *filesystem) Delete(ctx context.Context, key string) error {
	if !Valid(key) {
		return fs.ErrInvalid
	}
	err := s.root.Remove(strings.TrimPrefix(key, "/"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Link a complete file into place atomically. An upload retry cannot replace
// another writer's data or expose an incomplete part.
func (s *filesystem) Put(ctx context.Context, key string, data []byte) error {
	if !Valid(key) {
		return fs.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	name := strings.TrimPrefix(key, "/")
	if err := s.root.MkdirAll(path.Dir(name), 0700); err != nil {
		return err
	}
	tmp := ".upload-" + rand.Text()
	f, err := s.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer s.root.Remove(tmp)
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	err = s.root.Link(tmp, name)
	if errors.Is(err, fs.ErrExist) {
		return compare(ctx, s, key, data)
	}
	return err
}

func compare(ctx context.Context, s Store, key string, data []byte) error {
	r, err := s.Get(ctx, key)
	if err != nil {
		return err
	}
	defer r.Close()
	existing, err := io.ReadAll(io.LimitReader(r, int64(len(data))+1))
	if err == nil && !bytes.Equal(existing, data) {
		return fs.ErrExist
	}
	return err
}

type cloud struct {
	bucket  string
	objects *storage.ObjectsService
}

// GoogleCloud uses Application Default Credentials unless options override them.
func GoogleCloud(ctx context.Context, bucket string, opts ...option.ClientOption) (Store, error) {
	if bucket == "" || strings.ContainsAny(bucket, "/ :") {
		return nil, fs.ErrInvalid
	}
	svc, err := storage.NewService(ctx, opts...)
	if err != nil {
		return nil, err
	}
	return &cloud{bucket, svc.Objects}, nil
}
func (s *cloud) Close() error { return nil }
func status(err error, code int) bool {
	var api *googleapi.Error
	return errors.As(err, &api) && api.Code == code
}

// Encrypted objects retain their original extension. Advertise a playable
// type only for actual MP4 or JSON output, never for an MME1 envelope.
func contentType(key string, data []byte) string {
	switch {
	case strings.HasSuffix(key, ".mp4") && len(data) >= 8 && string(data[4:8]) == "ftyp":
		return "video/mp4"
	case strings.HasSuffix(key, ".json") && bytes.HasPrefix(data, []byte("{")):
		return "application/json"
	default:
		return "application/octet-stream"
	}
}
func (s *cloud) Put(ctx context.Context, key string, data []byte) error {
	if !Valid(key) {
		return fs.ErrInvalid
	}
	_, err := s.objects.Insert(s.bucket, &storage.Object{Name: strings.TrimPrefix(key, "/")}).
		IfGenerationMatch(0).Media(bytes.NewReader(data), googleapi.ContentType(contentType(key, data)), googleapi.ChunkSize(0)).Context(ctx).Do()
	if status(err, http.StatusPreconditionFailed) {
		return compare(ctx, s, key, data)
	}
	return err
}
func (s *cloud) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	if !Valid(key) {
		return nil, fs.ErrInvalid
	}
	resp, err := s.objects.Get(s.bucket, strings.TrimPrefix(key, "/")).Context(ctx).Download()
	if status(err, http.StatusNotFound) {
		return nil, fs.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}
func (s *cloud) Delete(ctx context.Context, key string) error {
	if !Valid(key) {
		return fs.ErrInvalid
	}
	err := s.objects.Delete(s.bucket, strings.TrimPrefix(key, "/")).Context(ctx).Do()
	if status(err, http.StatusNotFound) {
		return nil
	}
	return err
}
