// Package gce controls the power state of a regional singleton Engine group.
package gce

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"golang.org/x/oauth2/google"
)

type Instance struct {
	URL    string
	Client *http.Client
}

func New(ctx context.Context, project, zone, name string) (Instance, error) {
	c, err := google.DefaultClient(ctx, "https://www.googleapis.com/auth/cloud-platform")
	return Instance{URL: fmt.Sprintf("https://compute.googleapis.com/compute/v1/projects/%s/zones/%s/instanceGroupManagers/%s", project, zone, name), Client: c}, err
}

func (i Instance) request(ctx context.Context, method, path string, reply any) error {
	req, err := http.NewRequestWithContext(ctx, method, i.URL+path, nil)
	if err != nil {
		return err
	}
	res, err := i.Client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("compute %s: %s", path, res.Status)
	}
	if reply == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(reply)
}

// StartIfStopped reports whether this request initiated a cold start. A
// readiness timeout on an existing Engine must never confer cancellation rights.
func (i Instance) StartIfStopped(ctx context.Context) (bool, error) {
	return i.resize(ctx, 1)
}

// CancelStart supersedes an accepted wake even if GET still shows size zero.
func (i Instance) CancelStart(ctx context.Context) error {
	return i.request(ctx, http.MethodPost, "/resize?size=0", nil)
}

func (i Instance) SetRunning(ctx context.Context, want bool) error {
	size := 0
	if want {
		size = 1
	}
	_, err := i.resize(ctx, size)
	return err
}

// Use an absolute target so concurrent requests can only ask for one VM.
func (i Instance) resize(ctx context.Context, size int) (bool, error) {
	var group struct{ TargetSize int }
	if err := i.request(ctx, http.MethodGet, "", &group); err != nil {
		return false, err
	}
	if group.TargetSize == size {
		return false, nil
	}
	err := i.request(ctx, http.MethodPost, fmt.Sprintf("/resize?size=%d", size), nil)
	return err == nil, err
}
