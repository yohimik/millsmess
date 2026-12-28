package engine

import (
	"context"
	"testing"
)

type fakeInbox struct{}

func (fakeInbox) Consume(ctx context.Context, handle func(context.Context, []byte) error) error {
	return handle(ctx, []byte("malformed"))
}

func TestMalformedDeliveryIsFinal(t *testing.T) {
	s, err := NewDefault(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.HardStop()
	if err = s.ConsumeInbox(t.Context(), fakeInbox{}); err != nil {
		t.Fatal(err)
	}
}
