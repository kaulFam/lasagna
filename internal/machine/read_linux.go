package machine

import (
	"os"
	"strconv"
	"strings"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

func readOS(st *api.MachineStats) {
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		f := strings.Fields(string(b))
		if len(f) >= 2 {
			st.Load1, _ = strconv.ParseFloat(f[0], 64)
			st.Load5, _ = strconv.ParseFloat(f[1], 64)
		}
	}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		total, avail := parseMeminfo(string(b))
		st.MemTotal = total
		if avail < total {
			st.MemUsed = total - avail
		}
	}
	st.Battery = readBattery()
}

// parseMeminfo reads /proc/meminfo's MemTotal and MemAvailable, in bytes.
func parseMeminfo(s string) (total, avail uint64) {
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		kb, err := strconv.ParseUint(f[1], 10, 64)
		if err != nil {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			total = kb << 10
		case "MemAvailable:":
			avail = kb << 10
		}
	}
	return total, avail
}

func readBattery() *api.Battery {
	for _, dir := range []string{"/sys/class/power_supply/BAT0", "/sys/class/power_supply/BAT1"} {
		cap, err := os.ReadFile(dir + "/capacity")
		if err != nil {
			continue
		}
		p, _ := strconv.Atoi(strings.TrimSpace(string(cap)))
		status, _ := os.ReadFile(dir + "/status")
		return &api.Battery{OnBattery: strings.TrimSpace(string(status)) == "Discharging", Percent: p}
	}
	return nil
}
