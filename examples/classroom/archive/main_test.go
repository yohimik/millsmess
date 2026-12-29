package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"io"
	"os"
	"testing"

	"github.com/yohimik/millsmess/pkg/adapters/objectstore"
)

func TestArchive(t *testing.T) {
	root := t.TempDir()
	path := root + "/key"
	args := []string{path, root, "/track"}
	var out bytes.Buffer
	fail := func(a []string) {
		if run(a, &out, io.Discard) == 0 || out.Len() != 0 {
			t.Fatal(a)
		}
	}
	if err := os.WriteFile(root+"/track", []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	fail(nil)
	fail(args)
	write := func(b []byte) {
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(nil)
	fail(args)
	save := func(der []byte) { write(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})) }
	save([]byte("wrong"))
	fail(args)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(other)
	save(der)
	fail(args)
	priv, _ := rsa.GenerateKey(rand.Reader, 2048)
	der, _ = x509.MarshalPKCS8PrivateKey(priv)
	save(der)
	fail(args)
	fail([]string{path, "", "/a"})
	fail([]string{path, root, "../key"})
	fail([]string{path, root, "/key"})
	fail([]string{path, root, "/dir"})
	if err := os.Mkdir(root+"/dir", 0700); err != nil {
		t.Fatal(err)
	}
	fail([]string{path, root, "/dir"})
	e, _ := objectstore.NewEnvelope(&priv.PublicKey)
	if err := os.WriteFile(root+"/track", e.Seal("/track", []byte("verified")), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	fail([]string{"kms:us", root, "/track"})
	if err := os.WriteFile(root+"/gcloud", []byte("#!/bin/sh\nprintf bad"), 0700); err != nil {
		t.Fatal(err)
	}
	fail([]string{"kms:eu", root, "/track"})
	if run(args, &out, io.Discard) != 0 || out.String() != "verified" {
		t.Fatal(out.String())
	}
}
