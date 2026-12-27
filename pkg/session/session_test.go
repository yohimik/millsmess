package session

import "testing"

func TestSimulationEncoding(t *testing.T) {
	p := Profile{GameID: "test", GameBuild: "v1", SchemaHash: "00112233445566778899aabbccddeeff", MaxPlayers: 2, TickRate: 60}
	if p.Encoding() != "binary" || p.Validate() != nil {
		t.Fatal("missing binary default")
	}
	for _, encoding := range []string{"binary", "json"} {
		p.SimulationEncoding = encoding
		if p.Encoding() != encoding || p.Validate() != nil {
			t.Fatal(encoding)
		}
	}
	p.SimulationEncoding = "other"
	if p.Validate() == nil {
		t.Fatal("accepted unknown encoding")
	}
}
