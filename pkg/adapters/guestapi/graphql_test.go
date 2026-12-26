package guestapi

import (
	"testing"

	"github.com/graphql-go/graphql"
)

func TestInvalidSchemaFailsDuringSetup(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("schema without Query accepted")
		}
	}()
	mustSchema(graphql.SchemaConfig{})
}
