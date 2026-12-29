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

func TestOpenPlayerLimit(t *testing.T) {
	p := Profile{GameID: "open", GameBuild: "v1", SchemaHash: "00112233445566778899aabbccddeeff", TickRate: 30}
	if p.Validate() != nil || !p.AllowsLimit(0) || !p.AllowsLimit(1200) || p.AllowsLimit(-1) || p.AllowsLimit(1<<32) {
		t.Fatal("open admission")
	}
	p.MaxPlayers = 500
	if p.Validate() != nil || p.AllowsLimit(0) || !p.AllowsLimit(499) || p.AllowsLimit(501) {
		t.Fatal("bounded admission")
	}
	p.MaxPlayers = -1
	if p.Validate() == nil {
		t.Fatal("negative capacity")
	}
}
