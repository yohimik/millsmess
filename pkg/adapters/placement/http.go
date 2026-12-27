// Package placement sends private Socket requests to Inspector.
package placement

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

type HTTP struct {
	Endpoint string
	Client   *http.Client
}

// Watch keeps one private response open. EOF (including loss of the authority)
// revokes the connection. Only the initial response has a short timeout.
func (a HTTP) Watch(ctx context.Context, request []byte) (<-chan []byte, error) {
	live, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(live, http.MethodPost, a.Endpoint, bytes.NewReader(request))
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	timeout := time.AfterFunc(5*time.Second, cancel)
	resp, err := a.Client.Do(req)
	timeout.Stop()
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/x-ndjson" {
		resp.Body.Close()
		cancel()
		return nil, errors.New("connection admission refused")
	}
	events := make(chan []byte, 1)
	go func() {
		defer cancel()
		defer resp.Body.Close()
		defer close(events)
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			if len(scanner.Bytes()) != 0 {
				select {
				case events <- bytes.Clone(scanner.Bytes()):
				case <-live.Done():
					return
				}
			}
		}
	}()
	return events, nil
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
