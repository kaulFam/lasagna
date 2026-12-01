package machine

import "testing"

func TestParsePS(t *testing.T) {
	out := " 26176 /Users/me/.local/bin/claude\n 132384 claude\n  9000 /usr/bin/node\n  512 /opt/claude-helper\n"
	n, mem := parsePS(out)
	if n != 2 || mem != (26176+132384)<<10 {
		t.Fatalf("got %d %d", n, mem)
	}
}
