// Package placement sends private Socket requests to Inspector.
package placement

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
)

type HTTP struct {
	Endpoint string
	Client   *http.Client
}

func (a HTTP) Call(ctx context.Context, connection string, message []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.Endpoint, bytes.NewReader(message))
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Mme-Connection", connection)
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("placement request failed")
	}
	return io.ReadAll(http.MaxBytesReader(nil, resp.Body, 65536))
}
