// Package gce controls the power state of a single pre-provisioned Engine.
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
	return Instance{URL: fmt.Sprintf("https://compute.googleapis.com/compute/v1/projects/%s/zones/%s/instances/%s", project, zone, name), Client: c}, err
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

// SetRunning is idempotent while a previous operation is still in progress.
func (i Instance) SetRunning(ctx context.Context, want bool) error {
	var vm struct{ Status string }
	if err := i.request(ctx, "GET", "", &vm); err != nil {
		return err
	}
	if want && vm.Status == "TERMINATED" {
		return i.request(ctx, "POST", "/start", nil)
	}
	if !want && vm.Status == "RUNNING" {
		return i.request(ctx, "POST", "/stop", nil)
	}
	return nil
}
