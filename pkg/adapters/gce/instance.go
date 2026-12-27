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

// Resize to an absolute size. Concurrent Inspectors, retries and lost responses
// can never increment the number of desired instances beyond one.
func (i Instance) SetRunning(ctx context.Context, want bool) error {
	var group struct{ TargetSize int }
	if err := i.request(ctx, "GET", "", &group); err != nil {
		return err
	}
	size := 0
	if want {
		size = 1
	}
	if group.TargetSize == size {
		return nil
	}
	return i.request(ctx, "POST", fmt.Sprintf("/resize?size=%d", size), nil)
}
