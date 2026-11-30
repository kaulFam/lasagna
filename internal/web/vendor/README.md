# Vendored front-end libraries

Bundled into the web UI by `go run ./cmd/webbuild`. They're checked in so
building needs no package manager and no network.

| File | Package | Source |
| --- | --- | --- |
| preact.module.js | preact 10.24.3 | https://cdn.jsdelivr.net/npm/preact@10.24.3/dist/preact.module.js |
| hooks.module.js | preact/hooks 10.24.3 | https://cdn.jsdelivr.net/npm/preact@10.24.3/hooks/dist/hooks.module.js |
| xterm.js | @xterm/xterm 5.5.0 | https://cdn.jsdelivr.net/npm/@xterm/xterm@5.5.0/lib/xterm.js |
| xterm.css | @xterm/xterm 5.5.0 | https://cdn.jsdelivr.net/npm/@xterm/xterm@5.5.0/css/xterm.css |

SHA-256:

```
9ba8bb591b0c9a72132ff65a76e69c5a4e49cf71721b47b659f3243658bde05b  preact.module.js
896fc8e546b96c3fca29743b493293820ad4e76396fd36ff05f18a52eaf303e1  hooks.module.js
1f991ac3b4b283ebf96e60ae23a00a52765dd3a2e46fa6fdda9f1aab032f7495  xterm.js
ba8e6985669488981ccf40c0cefe3aba80722cb6c92de7ad628b0bd717faf2b6  xterm.css
```

To upgrade one, download the new version from the same place, update this
table, and rebuild.
