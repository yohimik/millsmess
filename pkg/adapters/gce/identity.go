package gce

import (
	"context"
	"net/http"
	"strings"

	"google.golang.org/api/idtoken"
)

// ServiceClient authenticates private calls with the Cloud Run workload identity.
func ServiceClient(ctx context.Context, audience string) (*http.Client, error) {
	return idtoken.NewClient(ctx, audience)
}

// RequireServiceAccount protects private handlers on a public Cloud Run origin.
func RequireServiceAccount(audience, email string) func(http.Handler) http.Handler {
	return requireAccount(audience, email, idtoken.Validate)
}

func requireAccount(audience, email string, validate func(context.Context, string, string) (*idtoken.Payload, error)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if ok && token != "" && audience != "" && email != "" {
				payload, err := validate(r.Context(), token, audience)
				if err == nil && (payload.Issuer == "https://accounts.google.com" || payload.Issuer == "accounts.google.com") && payload.Claims["email"] == email && payload.Claims["email_verified"] == true {
					next.ServeHTTP(w, r)
					return
				}
			}
			http.Error(w, "forbidden", http.StatusForbidden)
		})
	}
}
