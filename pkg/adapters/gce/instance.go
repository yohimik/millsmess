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

// A canceled VM may keep its private address and finish booting while
// Compute deletes it. Neither Engine nor Inspector may use it for a session.
func (i Instance) CheckRunning(ctx context.Context) error {
	size, err := i.TargetSize(ctx)
	if err != nil {
		return err
	}
	if size != 1 {
		return fmt.Errorf("engine group target is %d", size)
	}
	return nil
}

// TargetSize reports the desired size. During deletion, callers must wait
// before retiring the parent or reusing this node's private address.
func (i Instance) TargetSize(ctx context.Context) (int, error) {
	var group struct {
		TargetSize     int
		CurrentActions struct{ Creating, Deleting, None int }
	}
	if err := i.request(ctx, http.MethodGet, "", &group); err != nil {
		return 0, err
	}
	a := group.CurrentActions
	if a.Deleting != 0 || (group.TargetSize == 0 && (a.Creating != 0 || a.None != 0)) {
		return 0, fmt.Errorf("previous engine is still being removed")
	}
	return group.TargetSize, nil
}

// Use an absolute target so concurrent requests can only ask for one VM.
func (i Instance) resize(ctx context.Context, size int) (bool, error) {
	current, err := i.TargetSize(ctx)
	if err != nil {
		return false, err
	}
	if current == size {
		return false, nil
	}
	err = i.request(ctx, http.MethodPost, fmt.Sprintf("/resize?size=%d", size), nil)
	return err == nil, err
}
