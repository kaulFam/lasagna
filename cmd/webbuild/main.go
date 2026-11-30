// Command webbuild bundles the web UI's TypeScript and CSS into
// internal/web/dist, which the daemon serves from its binary. Run it from
// the repository root after changing internal/web/src:
//
//	go run ./cmd/webbuild
//
// The bundle is checked in, so a plain `go build` needs nothing else. CI
// runs this and fails when the checked-in bundle is out of date.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/evanw/esbuild/pkg/api"
)

func main() {
	root, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	web := filepath.Join(root, "internal", "web")
	if _, err := os.Stat(filepath.Join(web, "src", "main.tsx")); err != nil {
		fail(fmt.Errorf("run from the repository root: %w", err))
	}
	// Start from an empty dist so nothing stale is embedded.
	if err := os.RemoveAll(filepath.Join(web, "dist")); err != nil {
		fail(err)
	}
	vendor := func(name string) string { return "./internal/web/vendor/" + name }
	result := api.Build(api.BuildOptions{
		AbsWorkingDir:     root,
		EntryPoints:       []string{"internal/web/src/main.tsx", "internal/web/src/app.css"},
		Outdir:            "internal/web/dist",
		Bundle:            true,
		Write:             true,
		Format:            api.FormatIIFE,
		Target:            api.ES2020,
		MinifyWhitespace:  true,
		MinifySyntax:      true,
		MinifyIdentifiers: true,
		JSXFactory:        "h",
		JSXFragment:       "Fragment",
		LegalComments:     api.LegalCommentsEndOfFile,
		Alias: map[string]string{
			"preact":       vendor("preact.module.js"),
			"preact/hooks": vendor("hooks.module.js"),
			"@xterm/xterm": vendor("xterm.js"),
		},
		Loader:   map[string]api.Loader{".css": api.LoaderCSS},
		LogLevel: api.LogLevelWarning,
	})
	if len(result.Errors) > 0 {
		os.Exit(1)
	}
	index, err := os.ReadFile(filepath.Join(web, "src", "index.html"))
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(web, "dist", "index.html"), index, 0o644); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "webbuild:", err)
	os.Exit(1)
}
