// Package machine reads how much a machine has and uses, and estimates how
// many more agents it has room for.
package machine

import "fmt"

const (
	gb = 1 << 30
	// DefaultAgentMem is what one agent is assumed to use when none runs to
	// measure: a Claude Code session with its tools.
	DefaultAgentMem = 1536 << 20
	// MinDisk is the free disk below which no more agents fit: worktrees
	// and builds need room.
	MinDisk = 5 * gb
	// agentCPU is the share of a core one more agent is given when the
	// machine is busy.
	agentCPU = 0.5
	// cpuHeadroom is how much of the machine's cores agents may load.
	cpuHeadroom = 0.9
	// lowRoom is the room at or under which the reason is said.
	lowRoom = 2
)

// RoomInput is what the estimate is made from.
type RoomInput struct {
	Cores    int
	Load1    float64
	MemTotal uint64
	MemUsed  uint64
	DiskFree uint64
	// Agents running now and their total memory, to measure an agent by.
	// An agent counts as at least 512 MB: its tools and builds use more
	// than the claude process itself.
	Agents   int
	AgentMem uint64
}

// Room estimates how many more agents a machine has room for, and what
// limits it when the answer is low:
//
//   - memory: the free memory over one agent's memory, measured as the
//     running agents' average, else DefaultAgentMem;
//   - CPU: the cores not yet loaded (up to 90% of them) over half a core
//     per agent;
//   - disk: none at all under MinDisk free.
//
// The smallest of the three is the answer.
func Room(in RoomInput) (int, string) {
	if in.DiskFree < MinDisk {
		return 0, fmt.Sprintf("disk %s free", size(in.DiskFree))
	}
	per := uint64(DefaultAgentMem)
	if in.Agents > 0 && in.AgentMem > 0 {
		per = in.AgentMem / uint64(in.Agents)
		if per < 512<<20 {
			per = 512 << 20
		}
	}
	free := uint64(0)
	if in.MemTotal > in.MemUsed {
		free = in.MemTotal - in.MemUsed
	}
	mem := int(free / per)
	cpu := mem
	if in.Cores > 0 {
		spare := cpuHeadroom*float64(in.Cores) - in.Load1
		cpu = 0
		if spare > 0 {
			cpu = int(spare / agentCPU)
		}
	}
	room, reason := mem, ""
	if in.MemTotal > 0 {
		reason = fmt.Sprintf("memory %d%% used", int(100*float64(in.MemUsed)/float64(in.MemTotal)+0.5))
	}
	if cpu < mem {
		room = cpu
		reason = fmt.Sprintf("load %.1f per core", in.Load1/float64(in.Cores))
	}
	if room > lowRoom {
		reason = ""
	}
	return room, reason
}

// size says a number of bytes as GB, or MB under a gigabyte.
func size(b uint64) string {
	if b >= gb {
		return fmt.Sprintf("%.0f GB", float64(b)/gb)
	}
	return fmt.Sprintf("%d MB", b>>20)
}
