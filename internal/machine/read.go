package machine

import (
	"bufio"
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"golang.org/x/sys/unix"
)

// Read gathers this machine's stats. home is the folder whose volume's
// free disk counts. A reading that fails is left at zero; Read never
// takes much longer than cmdTimeout.
func Read(home string) api.MachineStats {
	st := api.MachineStats{OS: runtime.GOOS + "/" + runtime.GOARCH, Cores: runtime.NumCPU()}
	readOS(&st)
	var fs unix.Statfs_t
	if err := unix.Statfs(home, &fs); err == nil {
		st.DiskFree = uint64(fs.Bavail) * uint64(fs.Bsize)
		st.DiskTotal = uint64(fs.Blocks) * uint64(fs.Bsize)
	}
	st.Agents, st.AgentMem = agents()
	return st
}

// WithRoom fills in the room estimate from the rest of the stats.
func WithRoom(st api.MachineStats) api.MachineStats {
	st.Room, st.RoomReason = Room(RoomInput{Cores: st.Cores, Load1: st.Load1, MemTotal: st.MemTotal,
		MemUsed: st.MemUsed, DiskFree: st.DiskFree, Agents: st.Agents, AgentMem: st.AgentMem})
	return st
}

const cmdTimeout = 2 * time.Second

// output runs a command with a timeout and returns what it printed.
func output(name string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), cmdTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

// agents counts the claude processes and adds up their memory.
func agents() (int, uint64) {
	return parsePS(output("ps", "-axo", "rss=,comm="))
}

// parsePS reads `ps -axo rss=,comm=`: resident memory in KB, then the
// command. Only processes named claude count.
func parsePS(out string) (int, uint64) {
	n, mem := 0, uint64(0)
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 2 {
			continue
		}
		if filepath.Base(strings.Join(f[1:], " ")) != "claude" {
			continue
		}
		kb, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			continue
		}
		n++
		mem += kb << 10
	}
	return n, mem
}
