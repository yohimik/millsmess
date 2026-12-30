package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportDownload(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "01ABCDEFGH_SESSION_USER_PLAYER-123 (1).mp4")
	if src, key, err := downloadKey("00ABCDEFGH_SESSION_USER_PLAYER-123.mp4"); err != nil || src != "kms:us" || key != "/00ABCDEFGH/SESSION/USER/PLAYER-123.mp4" {
		t.Fatal(src, key, err)
	}
	for _, args := range [][]string{{"--export"}, {"--export", "renamed.mp4"}, {"--export", name}, {"--export", name, name, name}} {
		if run(args, io.Discard, io.Discard) != 1 {
			t.Fatal(args)
		}
	}
	if err := os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
	if run([]string{"--export", name}, io.Discard, io.Discard) != 1 {
		t.Fatal("directory")
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("archive"), 0600); err != nil {
		t.Fatal(err)
	}
	dest := strings.TrimSuffix(name, ".mp4") + ".playable.mp4"
	if run([]string{"--export", name}, io.Discard, io.Discard) != 1 {
		t.Fatal("accepted invalid envelope")
	}
	if _, err := os.Stat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created file on authentication error")
	}
	open := func(source, key string, b []byte) ([]byte, error) {
		if source != "kms:eu" || key != "/01ABCDEFGH/SESSION/USER/PLAYER-123.mp4" || string(b) != "archive" {
			t.Fatal(source, key)
		}
		return []byte("media"), nil
	}
	var out bytes.Buffer
	if err := exportDownload([]string{name}, &out, open); err != nil || out.String() != dest+"\n" {
		t.Fatal(out.String(), err)
	}
	if b, err := os.ReadFile(dest); err != nil || string(b) != "media" {
		t.Fatal(err)
	}
	if info, err := os.Stat(dest); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("unprotected output")
	}
	for _, existing := range []string{name, dest} {
		if err := exportDownload([]string{name, existing}, io.Discard, open); !errors.Is(err, os.ErrExist) {
			t.Fatal("overwrote file", existing, err)
		}
	}
	if err := exportDownload([]string{name, filepath.Join(dir, "lesson.mp4")}, io.Discard, open); err != nil {
		t.Fatal(err)
	}
}
