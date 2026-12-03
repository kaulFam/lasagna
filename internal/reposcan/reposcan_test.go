package reposcan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// repo writes a made-up repo's files into a temp folder named name.
func repo(t *testing.T, root, name string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	for f, body := range files {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func needs(r api.ScanResult) string {
	var out []string
	for _, n := range r.Needs {
		s := n.Kind + ":" + n.Name
		if n.Version != "" {
			s += "@" + n.Version
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestScan(t *testing.T) {
	root := t.TempDir()
	web := repo(t, root, "web", map[string]string{
		"package.json":   `{"engines": {"node": ">=22.4.0"}, "packageManager": "pnpm@9.12.0+sha512.abc"}`,
		"pnpm-lock.yaml": "",
		"compose.yaml":   "services:\n  db:\n    image: postgres:16.4-alpine\n  cache:\n    image: \"redis:7\"\n",
	})
	api_ := repo(t, root, "api", map[string]string{
		"build.gradle.kts":                         "kotlin {\n  jvmToolchain(25)\n}\n",
		"gradle/wrapper/gradle-wrapper.properties": "distributionUrl=https\\://services.gradle.org/distributions/gradle-9.1.0-bin.zip\n",
		".tool-versions":                           "nodejs 20.11.1 # pinned\n",
	})
	tools := repo(t, root, "tools", map[string]string{
		"go.mod":             "module example.com/tools\n\ngo 1.26.3\n",
		"mise.toml":          "[tools]\npython = \"3.13\"\n",
		"pyproject.toml":     "[project]\nrequires-python = \">=3.11\"\n",
		"docker-compose.yml": "services:\n  db:\n    image: library/mysql:8.4\n",
	})
	plainMaven := repo(t, root, "billing-service", map[string]string{
		"pom.xml": "<project><properties><maven.compiler.release>17</maven.compiler.release></properties></project>",
	})
	// Testcontainers in a module's build file, and a Dockerfile, need Docker.
	containers := repo(t, root, "ledger", map[string]string{
		"settings.gradle.kts":         "include(\"core\")\n",
		"core/build.gradle.kts":       "dependencies {\n  testImplementation(\"org.testcontainers:postgresql\")\n}\n",
		"Dockerfile":                  "FROM scratch\n",
		"node_modules/x/package.json": "{}",
	})
	bare := repo(t, root, "docs", map[string]string{"README.md": "hi"})

	for _, c := range []struct {
		name  string
		repos []string
		want  string
		vcpu  int
	}{
		{"node with services", []string{web}, "tool:node@22 tool:pnpm@9.12.0 service:postgres@16 service:redis@7 docker:docker", 4},
		{"gradle, pinned node wins", []string{api_, web}, "tool:node@20.11.1 tool:java@25 tool:gradle@9.1.0 tool:pnpm@9.12.0 service:postgres@16 service:redis@7 docker:docker", 8},
		{"go, python, mysql", []string{tools}, "tool:python@3.13 tool:go@1.26.3 service:mysql@8 docker:docker", 4},
		{"testcontainers in a module", []string{containers}, "tool:java@21 tool:gradle docker:docker", 8},
		{"maven", []string{plainMaven}, "tool:java@17 tool:maven", 8},
		{"nothing to install", []string{bare}, "", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := Scan(c.repos)
			if got := needs(r); got != c.want {
				t.Errorf("needs = %q\nwant    %q", got, c.want)
			}
			if r.VCPU != c.vcpu || r.Why == "" {
				t.Errorf("size = %d vCPU (%q), want %d", r.VCPU, r.Why, c.vcpu)
			}
		})
	}
	// Where each came from is kept, per repo.
	r := Scan([]string{api_, web})
	if from := r.Needs[0].From; len(from) != 2 || from[0] != "api/.tool-versions" || from[1] != "web/package.json" {
		t.Errorf("node from %v", from)
	}
}

func TestDefaultJDK(t *testing.T) {
	dir := repo(t, t.TempDir(), "api", map[string]string{"build.gradle": "plugins { id 'java' }\n"})
	if got := needs(Scan([]string{dir})); got != "tool:java@"+DefaultJDK+" tool:gradle" {
		t.Errorf("needs = %q", got)
	}
}

// A Gradle repo whose daemons ask for more heap than the usual large box
// gets enough memory for both, with room to spare.
func TestGradleHeapSizesMemory(t *testing.T) {
	dir := repo(t, t.TempDir(), "ledger", map[string]string{
		"build.gradle.kts":  `plugins { kotlin("jvm") version "2.0.0" }`,
		"gradle.properties": "# made-up sample\norg.gradle.jvmargs=-Xmx6g -Dfile.encoding=UTF-8 \\\n  -XX:MaxMetaspaceSize=1g\nkotlin.daemon.jvmargs=-Xmx12g\n",
	})
	r := Scan([]string{dir})
	if r.MemoryGiB != 32 || !strings.Contains(r.Why, "18 GiB") {
		t.Fatalf("6g + 12g: %d GiB (%s)", r.MemoryGiB, r.Why)
	}
	// Kotlin with no daemon args of its own runs with Gradle's.
	if h := GradleHeapGiB("org.gradle.jvmargs=-Xmx4096m\n", true); h != 8 {
		t.Fatalf("inherited heap %v", h)
	}
	if MemoryFor(2) != 8 || MemoryFor(0) != 0 {
		t.Fatalf("small heaps: %d %d", MemoryFor(2), MemoryFor(0))
	}
}
