package machine

import "testing"

func TestRoom(t *testing.T) {
	for _, tc := range []struct {
		name   string
		in     RoomInput
		room   int
		reason string
	}{
		{"idle 16 GB laptop, no agents yet: memory decides at 1.5 GB each",
			RoomInput{Cores: 10, Load1: 1, MemTotal: 16 * gb, MemUsed: 6 * gb, DiskFree: 200 * gb}, 6, ""},
		{"agents measured at 1 GB each",
			RoomInput{Cores: 10, Load1: 1, MemTotal: 16 * gb, MemUsed: 6 * gb, DiskFree: 200 * gb, Agents: 2, AgentMem: 2 * gb}, 10, ""},
		{"busy CPU limits it",
			RoomInput{Cores: 4, Load1: 2.8, MemTotal: 64 * gb, MemUsed: 8 * gb, DiskFree: 200 * gb}, 1, "load 0.7 per core"},
		{"no free memory",
			RoomInput{Cores: 12, Load1: 2, MemTotal: 16 * gb, MemUsed: 15 * gb, DiskFree: 200 * gb}, 0, "memory 94% used"},
		{"full disk stops everything",
			RoomInput{Cores: 12, Load1: 0, MemTotal: 64 * gb, MemUsed: 4 * gb, DiskFree: 4 * gb}, 0, "disk 4 GB free"},
		{"overloaded CPU",
			RoomInput{Cores: 8, Load1: 16, MemTotal: 64 * gb, MemUsed: 4 * gb, DiskFree: 200 * gb}, 0, "load 2.0 per core"},
	} {
		room, reason := Room(tc.in)
		if room != tc.room || reason != tc.reason {
			t.Errorf("%s: got %d %q, want %d %q", tc.name, room, reason, tc.room, tc.reason)
		}
	}
}
