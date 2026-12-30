// Command archive verifies and decrypts one operator-owned classroom object.
// Run it offline with a downloaded object or on a trusted reader host.
package main

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/yohimik/millsmess/pkg/adapters/objectstore"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, diagnostics io.Writer) int {
	if err := read(args, out); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}

func read(args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "--export" {
		return exportDownload(args[1:], out, decrypt)
	}
	if len(args) != 3 {
		return errors.New("usage: archive --export DOWNLOAD.mp4 [OUTPUT.mp4] or archive PRIVATE.pem|kms:us|kms:eu ROOT /object/key")
	}
	root, err := os.OpenRoot(args[1])
	if err != nil {
		return err
	}
	defer root.Close()
	if !objectstore.Valid(args[2]) || args[2][0] != '/' {
		return errors.New("expected absolute recording key")
	}
	f, err := root.Open(args[2][1:])
	if err != nil {
		return err
	}
	defer f.Close()
	encrypted, err := io.ReadAll(io.LimitReader(f, 65<<20))
	if err != nil {
		return err
	}
	data, err := decrypt(args[0], args[2], encrypted)
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	return err
}

func decrypt(source, path string, encrypted []byte) ([]byte, error) {
	if location := map[string]string{"kms:us": "us-central1", "kms:eu": "europe-west1"}[source]; location != "" {
		return objectstore.OpenWith(path, encrypted, func(wrapped []byte) ([]byte, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "gcloud", "kms", "asymmetric-decrypt", "--project=millsmess", "--location="+location, "--keyring=classroom-recordings", "--key=archive", "--version=1", "--ciphertext-file=-", "--plaintext-file=-")
			cmd.Stdin = bytes.NewReader(wrapped)
			key, err := cmd.Output()
			if err != nil {
				return nil, errors.New("KMS unwrap failed, check gcloud access and recording region")
			}
			return key, nil
		})
	}
	b, err := os.ReadFile(source)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, errors.New("expected PEM private key")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	priv, ok := key.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("expected PKCS#8 RSA key")
	}
	return objectstore.Open(priv, path, encrypted)
}
