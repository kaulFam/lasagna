// Package reposcan reads what a set of repos needs to build and test: the
// language tools and their versions, and the services their compose files
// run. A new cloud machine installs these at first boot, and the scan also
// suggests how big the machine should be.
package reposcan

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/vaibhavkaul/lasagna/internal/api"
)

// Suggested sizes: Gradle or Maven builds want more cores and memory than
// Node or Go ones.
var (
	Large  = api.ScanResult{VCPU: 8, MemoryGiB: 16}
	Medium = api.ScanResult{VCPU: 4, MemoryGiB: 8}
	Small  = api.ScanResult{VCPU: 2, MemoryGiB: 4}
)

// DefaultJDK is the Java version a Gradle or Maven repo gets when it pins
// none.
const DefaultJDK = "21"

// Scan reads each repo (a path to its folder) and merges what they need.
// Unreadable files are skipped; a scan never fails.
func Scan(repos []string) api.ScanResult {
	s := scanner{byKey: map[string]*api.Need{}}
	for _, dir := range repos {
		s.repo(dir)
	}
	return s.result()
}

type scanner struct {
	byKey  map[string]*api.Need
	order  []string
	jvm    bool
	nodeJS bool
	// heapGiB is the most JVM heap one repo's build asks for: the Gradle
	// daemon's and the Kotlin daemon's -Xmx together.
	heapGiB float64
}

func (s *scanner) add(kind, name, version, from string) {
	key := kind + "/" + name
	n := s.byKey[key]
	if n == nil {
		n = &api.Need{Kind: kind, Name: name}
		s.byKey[key] = n
		s.order = append(s.order, key)
	}
	// The first pinned version wins; .tool-versions and mise are read first.
	if n.Version == "" && version != "" {
		n.Version = version
	}
	for _, f := range n.From {
		if f == from {
			return
		}
	}
	n.From = append(n.From, from)
}

func (s *scanner) repo(dir string) {
	name := filepath.Base(dir)
	rel := func(f string) string { return name + "/" + f }
	read := func(f string) (string, bool) {
		b, err := os.ReadFile(filepath.Join(dir, f))
		return string(b), err == nil
	}
	exists := func(f string) bool {
		_, err := os.Stat(filepath.Join(dir, f))
		return err == nil
	}

	// Pinned versions first, so they win over guesses.
	if text, ok := read(".tool-versions"); ok {
		for _, line := range lines(text) {
			f := strings.Fields(line)
			if len(f) >= 2 {
				s.tool(toolName(f[0]), f[1], rel(".tool-versions"))
			}
		}
	}
	for _, f := range []string{"mise.toml", ".mise.toml"} {
		if text, ok := read(f); ok {
			for tool, v := range miseTools(text) {
				s.tool(toolName(tool), v, rel(f))
			}
		}
	}
	if text, ok := read(".nvmrc"); ok {
		s.tool("node", strings.TrimPrefix(strings.TrimSpace(text), "v"), rel(".nvmrc"))
	}
	if text, ok := read(".python-version"); ok {
		s.tool("python", strings.TrimSpace(firstLine(text)), rel(".python-version"))
	}
	if text, ok := read(".ruby-version"); ok {
		s.tool("ruby", strings.TrimPrefix(strings.TrimSpace(text), "ruby-"), rel(".ruby-version"))
	}

	if text, ok := read("package.json"); ok {
		var pkg struct {
			Engines        map[string]string `json:"engines"`
			PackageManager string            `json:"packageManager"`
		}
		_ = json.Unmarshal([]byte(text), &pkg)
		s.tool("node", nodeVersion(pkg.Engines["node"]), rel("package.json"))
		if pm, v, ok := strings.Cut(pkg.PackageManager, "@"); ok && pm != "npm" {
			s.tool(pm, strings.SplitN(v, "+", 2)[0], rel("package.json"))
		} else if pkg.PackageManager != "" && !ok && pkg.PackageManager != "npm" {
			s.tool(pkg.PackageManager, "", rel("package.json"))
		}
		switch {
		case exists("pnpm-lock.yaml"):
			s.tool("pnpm", "", rel("pnpm-lock.yaml"))
		case exists("yarn.lock"):
			s.tool("yarn", "", rel("yarn.lock"))
		}
	}

	kotlin := false
	for _, f := range []string{"build.gradle.kts", "build.gradle", "settings.gradle.kts", "settings.gradle"} {
		if text, ok := read(f); ok {
			s.jvm = true
			s.tool("java", javaToolchain(text), rel(f))
			s.tool("gradle", "", rel(f))
			kotlin = strings.Contains(text, "kotlin")
			break
		}
	}
	if text, ok := read("gradle.properties"); ok {
		if h := GradleHeapGiB(text, kotlin); h > s.heapGiB {
			s.heapGiB = h
		}
	}
	if text, ok := read("gradle/wrapper/gradle-wrapper.properties"); ok {
		s.jvm = true
		s.tool("gradle", gradleWrapper(text), rel("gradle/wrapper/gradle-wrapper.properties"))
	}
	if text, ok := read("pom.xml"); ok {
		s.jvm = true
		s.tool("java", mavenJava(text), rel("pom.xml"))
		s.tool("maven", "", rel("pom.xml"))
	}
	if text, ok := read("go.mod"); ok {
		s.tool("go", goVersion(text), rel("go.mod"))
	}
	if text, ok := read("pyproject.toml"); ok {
		s.tool("python", pyRequires(text), rel("pyproject.toml"))
	}
	if exists("Gemfile") {
		s.tool("ruby", "", rel("Gemfile"))
	}

	for _, f := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
		if text, ok := read(f); ok {
			for _, svc := range composeServices(text) {
				s.add("service", svc.name, svc.version, rel(f))
			}
			s.add("docker", "docker", "", rel(f))
		}
	}
	if exists("Dockerfile") {
		s.add("docker", "docker", "", rel("Dockerfile"))
	}
	if f := testcontainers(dir); f != "" {
		s.add("docker", "docker", "", rel(f))
	}
}

// buildFiles are the files that name a repo's test dependencies.
var buildFiles = map[string]bool{
	"build.gradle": true, "build.gradle.kts": true, "libs.versions.toml": true,
	"pom.xml": true, "package.json": true,
}

// skipDirs are never looked in for build files.
var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "build": true, "target": true, ".gradle": true, "dist": true,
}

// testcontainers returns the first build file (relative to dir) within
// three levels that uses Testcontainers, whose tests need Docker; "" if
// none.
func testcontainers(dir string) string {
	found := ""
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		if d.IsDir() {
			if path != dir && (skipDirs[d.Name()] || strings.Count(rel, string(filepath.Separator)) >= 3) {
				return filepath.SkipDir
			}
			return nil
		}
		if !buildFiles[d.Name()] {
			return nil
		}
		b, err := os.ReadFile(path)
		if err == nil && strings.Contains(strings.ToLower(string(b)), "testcontainers") {
			found = filepath.ToSlash(rel)
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// tool records a tool, noting JVM and Node repos for the size guess.
func (s *scanner) tool(name, version, from string) {
	if name == "" {
		return
	}
	if name == "node" {
		s.nodeJS = true
	}
	s.add("tool", name, version, from)
}

func (s *scanner) result() api.ScanResult {
	needs := []api.Need{}
	for _, k := range s.order {
		n := *s.byKey[k]
		if n.Kind == "tool" && n.Name == "java" && n.Version == "" {
			n.Version = DefaultJDK
		}
		needs = append(needs, n)
	}
	// Tools first, then services, each in the order found.
	sort.SliceStable(needs, func(i, j int) bool { return needs[i].Kind == "tool" && needs[j].Kind != "tool" })
	services := 0
	for _, n := range needs {
		if n.Kind == "service" {
			services++
		}
	}
	var r api.ScanResult
	switch {
	case s.jvm:
		r, r.Why = Large, "Gradle or Maven builds want more cores and memory"
	case services > 0 || len(needs) > 3:
		r, r.Why = Medium, "several tools and services"
	default:
		r, r.Why = Small, "light builds"
	}
	if mem := MemoryFor(s.heapGiB); mem > r.MemoryGiB {
		r.MemoryGiB = mem
		r.Why = fmt.Sprintf("its gradle.properties gives the Gradle and Kotlin daemons %s GiB of heap, plus room for the rest of the build", trimFloat(s.heapGiB))
	}
	r.Needs = needs
	return r
}

// Memory sizes a suggestion rounds up to.
var memorySizes = []int{4, 8, 16, 32, 64, 128, 256}

// MemoryFor is the memory a box needs for builds whose JVM daemons take
// heapGiB together: the heap, plus a quarter again (at least 4 GiB) for
// the JVMs' own overhead, the OS and the rest of the build, rounded up to
// the next usual size. 0 for no heap.
func MemoryFor(heapGiB float64) int {
	if heapGiB <= 0 {
		return 0
	}
	room := heapGiB / 4
	if room < 4 {
		room = 4
	}
	need := heapGiB + room
	for _, m := range memorySizes {
		if float64(m) >= need {
			return m
		}
	}
	return int(math.Ceil(need))
}

// GradleHeapGiB reads the heap gradle.properties gives the Gradle daemon
// (org.gradle.jvmargs) and the Kotlin daemon (kotlin.daemon.jvmargs), in
// GiB, added up. A Kotlin build that sets no Kotlin daemon args runs its
// daemon with Gradle's, so that heap counts twice.
func GradleHeapGiB(props string, kotlin bool) float64 {
	vals := properties(props)
	gradle := xmxGiB(vals["org.gradle.jvmargs"])
	kd, set := vals["kotlin.daemon.jvmargs"]
	switch {
	case set:
		return gradle + xmxGiB(kd)
	case kotlin:
		return gradle * 2
	}
	return gradle
}

// properties reads a Java properties file's key=value (or key: value)
// lines, joining lines that end in a backslash.
func properties(text string) map[string]string {
	out := map[string]string{}
	var cur string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if cur == "" && (line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!")) {
			continue
		}
		if strings.HasSuffix(line, "\\") {
			cur += strings.TrimSuffix(line, "\\") + " "
			continue
		}
		cur += line
		if i := strings.IndexAny(cur, "=:"); i > 0 {
			out[strings.TrimSpace(cur[:i])] = strings.TrimSpace(cur[i+1:])
		}
		cur = ""
	}
	return out
}

var xmxRe = regexp.MustCompile(`-Xmx(\d+)([kKmMgGtT]?)\b`)

// xmxGiB is the last -Xmx in a JVM's arguments, in GiB, or 0.
func xmxGiB(args string) float64 {
	all := xmxRe.FindAllStringSubmatch(args, -1)
	if len(all) == 0 {
		return 0
	}
	m := all[len(all)-1]
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0
	}
	switch strings.ToLower(m[2]) {
	case "t":
		return n * 1024
	case "g":
		return n
	case "m":
		return n / 1024
	case "k":
		return n / 1024 / 1024
	}
	return n / 1024 / 1024 / 1024 // bytes
}

func trimFloat(f float64) string {
	return strconv.FormatFloat(math.Round(f*10)/10, 'f', -1, 64)
}

// toolName maps asdf/mise plugin names to the names used here.
func toolName(n string) string {
	switch n {
	case "nodejs":
		return "node"
	case "golang":
		return "go"
	case "java", "openjdk", "temurin", "corretto":
		return "java"
	}
	return n
}

var semverish = regexp.MustCompile(`\d+(\.\d+){0,2}`)

// nodeVersion turns an engines range (">=20", "^22.4.0", "20.x") into a
// version to install: its first number, as mise reads "22" as the latest 22.
func nodeVersion(rng string) string {
	m := semverish.FindString(rng)
	if m == "" {
		return ""
	}
	return strings.SplitN(m, ".", 2)[0]
}

var (
	toolchainRe  = regexp.MustCompile(`languageVersion(?:\.set)?\s*[(=]\s*JavaLanguageVersion\.of\(\s*(\d+)\s*\)`)
	jvmTarget    = regexp.MustCompile(`jvmToolchain\(\s*(\d+)\s*\)`)
	sourceCompat = regexp.MustCompile(`sourceCompatibility\s*=\s*(?:JavaVersion\.VERSION_)?['"]?(\d+)`)
)

// javaToolchain is the Java version a Gradle build asks for, or "".
func javaToolchain(text string) string {
	for _, re := range []*regexp.Regexp{toolchainRe, jvmTarget, sourceCompat} {
		if m := re.FindStringSubmatch(text); m != nil {
			return m[1]
		}
	}
	return ""
}

var wrapperRe = regexp.MustCompile(`gradle-(\d+(?:\.\d+)*)-(?:bin|all)\.zip`)

func gradleWrapper(text string) string {
	if m := wrapperRe.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

var mavenJavaRe = regexp.MustCompile(`<(?:maven\.compiler\.release|maven\.compiler\.source|java\.version)>\s*(?:1\.)?(\d+)`)

func mavenJava(text string) string {
	if m := mavenJavaRe.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

var goRe = regexp.MustCompile(`(?m)^go\s+(\d+(?:\.\d+)*)`)

func goVersion(text string) string {
	if m := goRe.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

var pyRe = regexp.MustCompile(`requires-python\s*=\s*["'][^0-9]*(\d+\.\d+)`)

func pyRequires(text string) string {
	if m := pyRe.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

// miseTools reads the [tools] table of a mise.toml: name = "version" or
// name = ["version", ...].
func miseTools(text string) map[string]string {
	out := map[string]string{}
	in := false
	for _, line := range lines(text) {
		if strings.HasPrefix(line, "[") {
			in = strings.TrimSpace(line) == "[tools]"
			continue
		}
		if !in {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), "[]")
		v = strings.Trim(strings.TrimSpace(strings.SplitN(v, ",", 2)[0]), `"'`)
		k = strings.Trim(strings.TrimSpace(k), `"'`)
		if k != "" && v != "" {
			out[k] = v
		}
	}
	return out
}

type service struct{ name, version string }

var imageRe = regexp.MustCompile(`^\s*image:\s*["']?([^\s"']+)`)

// composeServices finds the postgres, redis and mysql images a compose
// file runs, with their tags. It reads image lines only; a full YAML parse
// isn't needed for that.
func composeServices(text string) []service {
	var out []service
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		m := imageRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		image, tag, _ := strings.Cut(m[1], ":")
		base := image[strings.LastIndex(image, "/")+1:]
		var name string
		switch {
		case strings.HasPrefix(base, "postgres"), strings.HasPrefix(base, "postgis"):
			name = "postgres"
		case strings.HasPrefix(base, "redis"):
			name = "redis"
		case strings.HasPrefix(base, "mysql"), strings.HasPrefix(base, "mariadb"):
			name = "mysql"
		default:
			continue
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		v := semverish.FindString(tag)
		if v != "" {
			v = strings.SplitN(v, ".", 2)[0]
		}
		out = append(out, service{name, v})
	}
	return out
}

// lines is a file's lines without comments or blanks.
func lines(text string) []string {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if i := strings.Index(l, "#"); i >= 0 {
			l = strings.TrimSpace(l[:i])
		}
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func firstLine(text string) string {
	if ls := lines(text); len(ls) > 0 {
		return ls[0]
	}
	return ""
}
