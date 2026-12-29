package objectstore

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

// Envelope wraps one random recording key for the private archive reader.
// Every object authenticates its logical path and receives a fresh nonce.
type Envelope struct {
	wrapped []byte
	aead    cipher.AEAD
}

func NewEnvelope(pub *rsa.PublicKey) (Envelope, error) {
	var key [32]byte
	rand.Read(key[:])
	wrap, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, key[:], nil)
	if err != nil {
		return Envelope{}, err
	}
	block, _ := aes.NewCipher(key[:])
	aead, _ := cipher.NewGCMWithRandomNonce(block)
	return Envelope{wrap, aead}, nil
}

func (e Envelope) Seal(path string, data []byte) []byte {
	b := binary.BigEndian.AppendUint16([]byte("MME1"), uint16(len(e.wrapped)))
	b = append(b, e.wrapped...)
	return e.aead.Seal(b, nil, data, []byte(path))
}

// Open verifies an archived object offline. Never install priv on Engine.
func Open(priv *rsa.PrivateKey, path string, b []byte) ([]byte, error) {
	return OpenWith(path, b, func(wrapped []byte) ([]byte, error) {
		if len(wrapped) != priv.Size() {
			return nil, errors.New("invalid wrapped key length")
		}
		return rsa.DecryptOAEP(sha256.New(), rand.Reader, priv, wrapped, nil)
	})
}

// OpenWith authenticates the object locally. Only the wrapped key goes to
// the RSA-OAEP SHA-256 decryptor, which can use a non-exportable KMS key.
func OpenWith(path string, b []byte, unwrap func([]byte) ([]byte, error)) ([]byte, error) {
	if len(b) < 6 || string(b[:4]) != "MME1" {
		return nil, errors.New("invalid recording envelope")
	}
	size := int(binary.BigEndian.Uint16(b[4:]))
	if size < 256 || len(b) < 6+size+28 {
		return nil, errors.New("invalid recording envelope")
	}
	key, err := unwrap(b[6 : 6+size])
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("invalid recording key length")
	}
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCMWithRandomNonce(block)
	return aead.Open(nil, nil, b[6+size:], []byte(path))
}
