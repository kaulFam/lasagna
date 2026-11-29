package daemon

import (
	"html/template"
	"net/http"
)

// The view page is a bare xterm.js terminal attached to one space's stream.
// It proves a remote UI can show a space; it is not the UI.
var viewPage = template.Must(template.New("view").Parse(`<!doctype html>
<html>
<head>
<meta charset="utf-8">
<title>lasagna · {{.Name}}</title>
<link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/@xterm/xterm@5.5.0/css/xterm.css">
<script src="https://cdn.jsdelivr.net/npm/@xterm/xterm@5.5.0/lib/xterm.js"></script>
<script src="https://cdn.jsdelivr.net/npm/@xterm/addon-fit@0.10.0/lib/addon-fit.js"></script>
<style>html,body{margin:0;height:100%;background:#15191e}#t{height:100%}</style>
</head>
<body>
<div id="t"></div>
<script>
const term = new Terminal({fontSize: 13, cursorBlink: true});
const fit = new FitAddon.FitAddon();
term.loadAddon(fit);
term.open(document.getElementById('t'));
fit.fit();
const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
const ws = new WebSocket(proto + '//' + location.host + '/spaces/{{.Name}}/attach?token=' + encodeURIComponent({{.Token}}));
ws.binaryType = 'arraybuffer';
const resize = () => ws.readyState === 1 && ws.send(JSON.stringify({type: 'resize', cols: term.cols, rows: term.rows}));
ws.onopen = () => { resize(); term.focus(); };
ws.onmessage = e => term.write(new Uint8Array(e.data));
ws.onclose = () => term.write('\r\n[stream closed]\r\n');
const enc = new TextEncoder();
term.onData(d => ws.readyState === 1 && ws.send(enc.encode(d)));
window.addEventListener('resize', () => { fit.fit(); resize(); });
</script>
</body>
</html>
`))

func (s *Server) viewHandler(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !validName.MatchString(name) {
		http.Error(w, "invalid space name", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = viewPage.Execute(w, map[string]string{"Name": name, "Token": s.Token})
}
