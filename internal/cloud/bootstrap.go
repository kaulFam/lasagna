package cloud

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// ReadyMarker is the file the first-boot install leaves when it finishes.
const ReadyMarker = "$HOME/.lasagna-ready"

// miseTools maps a scanned tool to its mise name.
var miseTools = map[string]string{
	"node": "node", "pnpm": "pnpm", "yarn": "yarn", "java": "java", "gradle": "gradle",
	"maven": "maven", "go": "go", "python": "python", "ruby": "ruby",
}

// aptServices maps a scanned service to its Debian packages and the service
// to start.
var aptServices = map[string]struct{ packages, service string }{
	"postgres": {"postgresql postgresql-contrib", "postgresql"},
	"redis":    {"redis-server", "redis-server"},
	"mysql":    {"default-mysql-server", "mariadb"},
}

// safe is what a tool name or version may hold before it goes into a shell
// command: the scan reads them from repo files.
var safe = regexp.MustCompile(`^[A-Za-z0-9._+-]{1,64}$`)

// Bootstrap is the first-boot install for a stock Linux image: base
// packages through apt, mise and the tools at the versions asked for, and
// the services, started. No repos are cloned and no secrets are written:
// the repos arrive by sync later. It's idempotent, and ends by leaving
// ReadyMarker.
func Bootstrap(needs []api.Need) string {
	var b strings.Builder
	b.WriteString(`set -eu
export DEBIAN_FRONTEND=noninteractive
if [ "$(id -u)" = 0 ]; then SUDO=""; else SUDO="sudo -n"; fi
echo "==> base packages"
$SUDO apt-get update -qq
$SUDO apt-get install -y -qq curl ca-certificates git build-essential unzip xz-utils >/dev/null
echo "==> mise"
if ! command -v mise >/dev/null 2>&1 && [ ! -x "$HOME/.local/bin/mise" ]; then
  curl -fsSL https://mise.run | sh
fi
export PATH="$HOME/.local/bin:$HOME/.local/share/mise/shims:$PATH"
grep -q 'mise activate' "$HOME/.bashrc" 2>/dev/null || echo 'eval "$($HOME/.local/bin/mise activate bash)"' >> "$HOME/.bashrc"
grep -q 'mise/shims' "$HOME/.profile" 2>/dev/null || echo 'export PATH="$HOME/.local/bin:$HOME/.local/share/mise/shims:$PATH"' >> "$HOME/.profile"
`)
	var tools, skipped []string
	var pkgs, services []string
	for _, n := range needs {
		switch n.Kind {
		case "tool":
			name, ok := miseTools[n.Name]
			version := n.Version
			if version == "" {
				version = "latest"
			}
			if !ok || !safe.MatchString(version) {
				skipped = append(skipped, n.Name)
				continue
			}
			tools = append(tools, name+"@"+version)
		case "service":
			svc, ok := aptServices[n.Name]
			if !ok {
				skipped = append(skipped, n.Name)
				continue
			}
			pkgs = append(pkgs, svc.packages)
			services = append(services, svc.service)
		}
	}
	if len(tools) > 0 {
		fmt.Fprintf(&b, "echo \"==> tools: %s\"\nmise use -g --yes %s\n", strings.Join(tools, " "), strings.Join(tools, " "))
	}
	if len(pkgs) > 0 {
		fmt.Fprintf(&b, "echo \"==> services: %s\"\n$SUDO apt-get install -y -qq %s >/dev/null\n", strings.Join(services, " "), strings.Join(pkgs, " "))
		for _, s := range services {
			fmt.Fprintf(&b, "$SUDO service %s start || echo \"could not start %s\"\n", s, s)
		}
	}
	if len(skipped) > 0 {
		fmt.Fprintf(&b, "echo \"skipped (not installed automatically): %s\"\n", strings.Join(skipped, " "))
	}
	b.WriteString("touch " + ReadyMarker + "\necho \"==> ready\"\n")
	return b.String()
}
