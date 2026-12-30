package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The GCS console flattens path separators to underscores. Classroom uses
// generated IDs without underscores. The original path authenticates the file.
func downloadKey(name string) (string, string, error) {
	match := regexp.MustCompile(`^(0[01][A-Z2-7]{8})_([A-Z2-7]+)_([A-Z2-7]+)_([A-Z2-7]+-[0-9]+)(?: \([0-9]+\))?\.mp4$`).FindStringSubmatch(filepath.Base(name))
	if match == nil {
		return "", "", errors.New("expected the original Classroom download name ROOM_SESSION_USER_PLAYER-START.mp4")
	}
	source := "kms:us"
	if strings.HasPrefix(match[1], "01") {
		source = "kms:eu"
	}
	return source, "/" + strings.Join(match[1:], "/") + ".mp4", nil
}

func exportDownload(args []string, out io.Writer, open func(string, string, []byte) ([]byte, error)) error {
	if len(args) < 1 || len(args) > 2 {
		return errors.New("usage: archive --export DOWNLOAD.mp4 [OUTPUT.mp4]")
	}
	source, key, err := downloadKey(args[0])
	if err != nil {
		return err
	}
	f, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer f.Close()
	encrypted, err := io.ReadAll(io.LimitReader(f, 65<<20))
	if err != nil {
		return err
	}
	data, err := open(source, key, encrypted)
	if err != nil {
		return fmt.Errorf("cannot authenticate recording, keep the original download name: %w", err)
	}
	dest := strings.TrimSuffix(args[0], ".mp4") + ".playable.mp4"
	if len(args) == 2 {
		dest = args[1]
	}
	// Never overwrite an existing file, including the original ciphertext.
	file, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		_ = os.Remove(dest)
		return err
	}
	fmt.Fprintln(out, dest)
	return nil
}
