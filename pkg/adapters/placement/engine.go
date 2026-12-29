package placement

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	c "github.com/yohimik/millsmess/pkg/contracts"
)

// Engine queries the private control routes of exactly one regional Engine.
type Engine struct {
	base   string
	client *http.Client
}

func NewEngine(endpoint, region string, client *http.Client) (*Engine, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return nil, errors.New("invalid Engine HTTP endpoint for " + region)
	}
	return &Engine{base: strings.TrimRight(endpoint, "/") + "/" + region, client: client}, nil
}

func (e *Engine) Limit(ctx context.Context) (int, error) {
	limit, _, err := e.Capacity(ctx)
	return limit, err
}

// Capacity returns the hard room limit and recent CPU or RAM pressure.
func (e *Engine) Capacity(ctx context.Context) (int, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.base+"/capacity", nil)
	if err != nil {
		return 0, 0, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(http.MaxBytesReader(nil, resp.Body, 20))
	n, parseErr := strconv.Atoi(string(raw))
	if resp.StatusCode != http.StatusOK || err != nil || parseErr != nil || n < 1 {
		return 0, 0, errors.New("regional capacity unavailable")
	}
	pressure, _ := strconv.Atoi(resp.Header.Get("X-Mme-Pressure"))
	return n, pressure, nil
}

func (e *Engine) WaitPlaced(ctx context.Context, message c.MessageID) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.base+"/placements/"+url.PathEscape(string(message)), nil)
	if err != nil {
		return err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return errors.New("placement unconfirmed")
	}
	return nil
}
