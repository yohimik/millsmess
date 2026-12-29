// Command archive verifies and decrypts one operator-owned classroom object.
// Run it offline with a downloaded object or on a trusted reader host.
package main

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"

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
	if len(args) != 3 {
		return errors.New("usage: archive PRIVATE.pem ROOT /object/key")
	}
	b, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return errors.New("expected PEM private key")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	priv, ok := key.(*rsa.PrivateKey)
	if !ok {
		return errors.New("expected PKCS#8 RSA key")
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
	data, err := objectstore.Open(priv, args[2], encrypted)
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	return err
}
