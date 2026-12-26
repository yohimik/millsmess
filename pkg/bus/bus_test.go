package bus_test

import (
	"errors"
	"testing"

	"github.com/staringfun/millsmess/pkg/bus"
)

func TestInvalidDecode(t *testing.T) {
	if bus.Decoded(errors.New("decode"), nil) != bus.ErrPayload {
		t.Fatal("decode error")
	}
}
