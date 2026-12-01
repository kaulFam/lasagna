package machine

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/vaibhavkaul/lasagna/internal/api"
	"golang.org/x/sys/unix"
)

func readOS(st *api.MachineStats) {
	st.Load1, st.Load5 = parseLoad(output("sysctl", "-n", "vm.loadavg"))
	if total, err := unix.SysctlUint64("hw.memsize"); err == nil {
		st.MemTotal = total
		if avail := parseVMStat(output("vm_stat")); avail > 0 && avail < total {
			st.MemUsed = total - avail
		}
	}
	switch strings.TrimSpace(output("sysctl", "-n", "kern.memorystatus_vm_pressure_level")) {
	case "1":
		st.MemPressure = "normal"
	case "2":
		st.MemPressure = "warn"
	case "4":
		st.MemPressure = "critical"
	}
	st.Battery = parseBattery(output("pmset", "-g", "batt"))
}

// parseLoad reads `sysctl -n vm.loadavg`: "{ 2.43 3.13 3.61 }".
func parseLoad(out string) (float64, float64) {
	f := strings.Fields(strings.Trim(strings.TrimSpace(out), "{}"))
	if len(f) < 2 {
		return 0, 0
	}
	a, _ := strconv.ParseFloat(f[0], 64)
	b, _ := strconv.ParseFloat(f[1], 64)
	return a, b
}

var (
	pageSize  = regexp.MustCompile(`page size of (\d+) bytes`)
	pageCount = regexp.MustCompile(`^Pages (free|inactive|speculative|purgeable):\s+(\d+)\.`)
)

// parseVMStat reads vm_stat and returns the memory that is free or can be
// taken back at once: free, inactive and speculative pages.
func parseVMStat(out string) uint64 {
	m := pageSize.FindStringSubmatch(out)
	if m == nil {
		return 0
	}
	size, _ := strconv.ParseUint(m[1], 10, 64)
	var pages uint64
	for _, line := range strings.Split(out, "\n") {
		if c := pageCount.FindStringSubmatch(line); c != nil && c[1] != "purgeable" {
			n, _ := strconv.ParseUint(c[2], 10, 64)
			pages += n
		}
	}
	return pages * size
}

var battPercent = regexp.MustCompile(`(\d+)%`)

// parseBattery reads `pmset -g batt`; nil when there is no battery.
func parseBattery(out string) *api.Battery {
	if !strings.Contains(out, "InternalBattery") {
		return nil
	}
	m := battPercent.FindStringSubmatch(out)
	if m == nil {
		return nil
	}
	p, _ := strconv.Atoi(m[1])
	return &api.Battery{OnBattery: strings.Contains(out, "'Battery Power'"), Percent: p}
}
