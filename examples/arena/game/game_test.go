package game

import (
	"encoding/json"
	"os/exec"
	"testing"
)

// Compare the shipped artifact with the server at every tick, including
// out-of-bounds inputs, pickups and deterministic star placement.
func TestReplay(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node is needed for Wasm replay")
	}
	out, err := exec.Command("node", "replay.ts").CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	var frames [][5]int
	if err := json.Unmarshal(out, &frames); err != nil || len(frames) != 600 {
		t.Fatal(err)
	}
	x, y := 360, 200
	for i, frame := range frames {
		x, y = Step(x, y, i*47%1200-100, i*79%680-50)
		s := Star(i)
		want := [5]int{x, y, int(s[0]), int(s[1]), 0}
		if Hit(x, y, want[2], want[3]) {
			want[4] = 1
		}
		if frame != want {
			t.Fatalf("tick %d: wasm %v, native %v", i, frame, want)
		}
	}
}
