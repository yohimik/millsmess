package notary

import (
	"context"
	"encoding/json"
	"net/http"

	c "github.com/yohimik/millsmess/pkg/contracts"
	"github.com/yohimik/millsmess/pkg/ports"
)

type bindingKey struct{}

func (a *Authority) Delete(ctx context.Context, b ports.Binding, m *c.DeleteAccount) error {
	return a.service.DeleteAccount.Publish(context.WithValue(ctx, bindingKey{}, b), m)
}
func (a *Authority) DeleteAccount(ctx context.Context, m *c.DeleteAccount) error {
	b, ok := ctx.Value(bindingKey{}).(ports.Binding)
	if !ok || m.Type != c.MessageTypeDeleteAccount || m.Version != c.ProtocolVersion || m.Data.IdempotencyKey == "" {
		return denied
	}
	return a.connections.forget(b)
}
func (a *Authority) account(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Binding ports.Binding
		Request c.DeleteAccount
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || a.Delete(r.Context(), body.Binding, &body.Request) != nil {
		http.Error(w, "denied", 403)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
