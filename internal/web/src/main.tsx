// The Lasagna web UI: the rail, a work's agent terminal and its work pane,
// served by the daemon. Bundled by cmd/webbuild into internal/web/dist.
import { h, render, Fragment } from 'preact';
import { useState, useEffect, useRef, useMemo, useCallback } from 'preact/hooks';
import { Terminal } from '@xterm/xterm';

type Work = any;

// ---- small helpers -------------------------------------------------------

const ls = {
  get(k: string) { try { return localStorage.getItem('lasagna.' + k) || ''; } catch { return ''; } },
  set(k: string, v: string) { try { localStorage.setItem('lasagna.' + k, v); } catch { /* private mode */ } },
};

let onSignedOut = () => {};

class HttpError extends Error {
  status: number; json: any;
  constructor(status: number, msg: string, json?: any) { super(msg); this.status = status; this.json = json; }
}

async function api(path: string, opts: { method?: string; body?: any; raw?: Blob } = {}): Promise<any> {
  const init: RequestInit = { method: opts.method || 'GET', credentials: 'same-origin', headers: {} };
  if (opts.raw !== undefined) init.body = opts.raw;
  else if (opts.body !== undefined) {
    (init.headers as any)['Content-Type'] = 'application/json';
    init.body = JSON.stringify(opts.body);
  }
  const r = await fetch(path, init);
  if (r.status === 401) { onSignedOut(); throw new HttpError(401, 'signed out'); }
  const text = await r.text();
  let json: any;
  try { json = text ? JSON.parse(text) : null; } catch { json = undefined; }
  if (!r.ok) throw new HttpError(r.status, (text || r.statusText).trim(), json);
  return json === undefined ? text : json;
}

const enc = encodeURIComponent;
const wsURL = (path: string) => (location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + path;
const isPhone = () => window.matchMedia('(max-width: 699px)').matches;

function allPRs(w: Work): any[] {
  const out: any[] = [];
  for (const r of w.repos || []) for (const p of r.prs || []) out.push({ ...p, repo: p.repo || r.name });
  for (const p of w.linked_prs || []) out.push(p);
  return out;
}

function readyToComplete(w: Work) {
  const prs = allPRs(w);
  return prs.length > 0 && prs.every((p) => p.state === 'MERGED' || p.state === 'CLOSED');
}

function needsYou(w: Work) {
  return w.status === 'needs_input' || (w.approvals || []).length > 0;
}

// label and tone mirror the TUI rail's Label.
function label(w: Work): string {
  if (w.offline) return '○ offline';
  if (w.status !== 'needs_input' && readyToComplete(w)) return '✓ ready to complete';
  switch (w.status) {
    case 'working': return '✻ working';
    case 'needs_input': return w.status_detail ? '? ' + w.status_detail : '? needs you';
    case 'idle': return '● done';
    case 'starting': return '… starting';
    case 'ended': return '✕ ended';
    case 'queued': return '▷ queued';
    case 'completed': return '✓ completed';
  }
  return '· running';
}

function tone(w: Work): string {
  if (w.offline) return 'ended';
  if (w.status !== 'needs_input' && readyToComplete(w)) return 'done';
  switch (w.status) {
    case 'working': case 'starting': return 'working';
    case 'needs_input': return 'needs';
    case 'idle': return 'done';
    case 'ended': case 'queued': case 'completed': return 'ended';
  }
  return 'working';
}

const when = (unix: number) => (unix ? new Date(unix * 1000).toLocaleString() : '');

// ---- toast ---------------------------------------------------------------

let showToast = (_m: string, _err?: boolean) => {};

function Toast() {
  const [t, setT] = useState<{ m: string; err?: boolean } | null>(null);
  useEffect(() => {
    let timer: any;
    showToast = (m, err) => { setT({ m, err }); clearTimeout(timer); timer = setTimeout(() => setT(null), 4000); };
  }, []);
  return t ? <div class={'toast' + (t.err ? ' err' : '')} role="status">{t.m}</div> : null;
}

const fail = (e: any) => { if (!(e instanceof HttpError && e.status === 401)) showToast(e.message || String(e), true); };

// ---- sign in -------------------------------------------------------------

function Login({ onDone }: { onDone: () => void }) {
  const [token, setToken] = useState('');
  const [err, setErr] = useState(({
    expired: 'That sign-in link was used or has expired. Run `lasagna web` for the current link, or paste the token.',
    bad: "That link's token isn't this daemon's. Run `lasagna web` (or press w on the rail) for the current link.",
  } as Record<string, string>)[new URLSearchParams(location.search).get('login') || ''] || '');
  const submit = async (e: Event) => {
    e.preventDefault();
    const r = await fetch('/session', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ token: token.trim() }) });
    if (r.ok) { history.replaceState(null, '', '/'); onDone(); } else setErr('That token is not right.');
  };
  return (
    <div class="login">
      <form onSubmit={submit}>
        <h1 style="margin:0">Lasagna</h1>
        <p class="muted" style="margin:0">Open the link from <code>lasagna web</code> (or <b>w</b> on the rail), or paste the token from <code>~/.lasagna/token</code>.</p>
        <label for="token" class="sr">Token</label>
        <input id="token" type="password" autocomplete="current-password" placeholder="Token" value={token} onInput={(e: any) => setToken(e.target.value)} autoFocus />
        {err && <div class="s-needs" role="alert">{err}</div>}
        <button class="primary" type="submit" disabled={!token.trim()}>Sign in</button>
      </form>
    </div>
  );
}

// ---- live works ----------------------------------------------------------

function useWorks(enabled: boolean) {
  const [works, setWorks] = useState<Work[]>([]);
  const [live, setLive] = useState(false);
  useEffect(() => {
    if (!enabled) return;
    let ws: WebSocket | null = null; let stop = false; let delay = 500; let timer: any;
    const connect = () => {
      ws = new WebSocket(wsURL('/events'));
      ws.onopen = () => { setLive(true); delay = 500; };
      ws.onmessage = (m) => {
        const ev = JSON.parse(m.data);
        setWorks((cur) => {
          switch (ev.type) {
            case 'snapshot': return ev.works || [];
            case 'created': case 'updated': {
              const i = cur.findIndex((w) => w.id === ev.work.id);
              if (i < 0) return [...cur, ev.work];
              const next = cur.slice(); next[i] = ev.work; return next;
            }
            case 'removed': return cur.filter((w) => w.id !== ev.id);
            case 'status': return cur.map((w) => (w.id === ev.id ? { ...w, status: ev.status, status_detail: ev.detail } : w));
          }
          return cur;
        });
      };
      ws.onclose = () => {
        setLive(false);
        if (stop) return;
        // A failed upgrade looks like a close; check the session is still good.
        api('/web/me').catch(() => {});
        timer = setTimeout(connect, delay);
        delay = Math.min(delay * 2, 10000);
      };
    };
    connect();
    return () => { stop = true; clearTimeout(timer); ws?.close(); };
  }, [enabled]);
  return { works, live };
}

// ---- the rail --------------------------------------------------------------

function Card({ w, sel, onPick }: { w: Work; sel: boolean; onPick: () => void }) {
  const t = tone(w);
  const prs = allPRs(w);
  return (
    <button class={`card b-${t}` + (sel ? ' sel' : '')} onClick={onPick} aria-current={sel ? 'true' : undefined}>
      <div class="t">{w.summary || w.id}</div>
      <div class="meta">
        <span class={'s-' + t}>{label(w)}</span>
        {(w.tickets || []).map((k: any) => <span class="muted" key={k.key}>{k.key}</span>)}
        {prs.length > 0 && <span class="muted">{prs.length} PR{prs.length > 1 ? 's' : ''}</span>}
        {w.node && <span class="node">⇢ {w.node}</span>}
      </div>
    </button>
  );
}

function Rail({ works, sel, live, onPick, onNew, onHistory, onLogout }: any) {
  return (
    <nav class="rail" aria-label="Works">
      <div class="rail-head">
        <span class={'conn' + (live ? ' on' : '')} title={live ? 'live' : 'reconnecting'} />
        <h1>Lasagna</h1>
        <button class="primary" onClick={onNew}>+ New</button>
      </div>
      <div class="cards">
        {works.length === 0 && <p class="muted" style="padding:8px">No works yet.</p>}
        {works.map((w: Work) => <Card key={w.id} w={w} sel={w.id === sel} onPick={() => onPick(w.id)} />)}
      </div>
      <div class="rail-foot">
        <button class="ghost" onClick={onHistory}>History</button>
        <span class="grow" />
        <button class="ghost" onClick={onLogout}>Sign out</button>
      </div>
    </nav>
  );
}

// ---- the agent terminal -------------------------------------------------

const CHAR_W = 0.602, LINE_H = 1.2, FIT_FONT = 13;

function AgentTerm({ w, onResume, onMenu }: { w: Work; onResume: () => void; onMenu: () => void }) {
  const box = useRef<HTMLDivElement>(null);
  const [state, setState] = useState<'connecting' | 'live' | 'gone'>('connecting');
  // Fitting is on by default on a phone, where the pane's own width can't be read.
  const [fit, setFit] = useState(ls.get('fit') ? ls.get('fit') === '1' : isPhone());
  const ws = useRef<WebSocket | null>(null);
  const term = useRef<any>(null);
  const size = useRef({ cols: 0, rows: 0 });
  const hasAgent = !['queued', 'ended', 'completed'].includes(w.status);

  const sendFit = useCallback(() => {
    const el = box.current; const s = ws.current;
    if (!el || !s || s.readyState !== 1) return;
    if (!fit) { s.send(JSON.stringify({ t: 'unfit' })); return; }
    const cols = Math.floor((el.clientWidth - 8) / (FIT_FONT * CHAR_W));
    const rows = Math.floor((el.clientHeight - 8) / (FIT_FONT * LINE_H));
    s.send(JSON.stringify({ t: 'fit', cols, rows }));
  }, [fit]);

  // Scale the font so the pane's columns and rows fill the box.
  const scale = () => {
    const el = box.current; const t = term.current;
    if (!el || !t || !size.current.cols) return;
    const fs = Math.max(6, Math.min(15, Math.floor(Math.min(
      (el.clientWidth - 8) / (size.current.cols * CHAR_W),
      (el.clientHeight - 8) / (size.current.rows * LINE_H)) * 10) / 10));
    if (t.options.fontSize !== fs) t.options.fontSize = fs;
  };

  useEffect(() => {
    if (!hasAgent || !box.current) return;
    const t = new Terminal({
      fontSize: FIT_FONT, fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace', scrollback: 0,
      theme: { background: '#0b0c10' }, cursorBlink: false, allowTransparency: false,
    });
    term.current = t;
    t.open(box.current);
    t.onData((d: string) => ws.current?.readyState === 1 && ws.current.send(JSON.stringify({ t: 'input', data: d })));
    let stop = false; let timer: any; let tries = 0;
    const connect = () => {
      setState('connecting');
      const s = new WebSocket(wsURL('/works/' + enc(w.id) + '/screen'));
      ws.current = s;
      s.onopen = () => { setState('live'); tries = 0; sendFit(); };
      s.onmessage = (m) => {
        const f = JSON.parse(m.data);
        if (f.cols !== size.current.cols || f.rows !== size.current.rows) {
          size.current = { cols: f.cols, rows: f.rows };
          t.resize(f.cols, f.rows);
          scale();
        }
        let out = '\x1b[?25l';
        (f.lines || []).forEach((l: string, i: number) => { out += `\x1b[${i + 1};1H\x1b[0m\x1b[2K` + l; });
        out += `\x1b[0m\x1b[${f.cy + 1};${f.cx + 1}H\x1b[?25h`;
        t.write(out);
      };
      s.onclose = () => {
        if (stop) return;
        setState('gone');
        if (tries++ < 20) timer = setTimeout(connect, Math.min(1000 * tries, 5000));
      };
    };
    connect();
    const ro = new ResizeObserver(() => { scale(); sendFit(); });
    ro.observe(box.current);
    return () => { stop = true; clearTimeout(timer); ro.disconnect(); ws.current?.close(); ws.current = null; t.dispose(); term.current = null; size.current = { cols: 0, rows: 0 }; };
  }, [w.id, hasAgent]);

  useEffect(() => { sendFit(); }, [fit]);

  return (
    <Fragment>
      <div class="term-head">
        <button class="ghost menu" onClick={onMenu} aria-label="Show works">☰</button>
        <span class={'dot s-' + tone(w)} aria-hidden="true" />
        <span class="title grow">{w.summary || w.id}</span>
        {hasAgent && (
          <button class="ghost small" aria-pressed={fit} onClick={() => { ls.set('fit', fit ? '0' : '1'); setFit(!fit); }}
            title="Resize the agent's window to this screen while it is open here">{fit ? 'Fitted' : 'Fit'}</button>
        )}
      </div>
      <div class="term-wrap">
        {hasAgent ? <div ref={box} style="position:absolute;inset:0;overflow:auto" aria-label="Agent terminal" /> : null}
        {(!hasAgent || state === 'gone') && (
          <div class="term-empty">
            {w.status === 'queued' && <Fragment><p>Queued. Its agent starts when you start it.</p><button class="primary" onClick={() => api('/works/' + enc(w.id) + '/start', { method: 'POST' }).catch(fail)}>Start</button></Fragment>}
            {w.status === 'ended' && <Fragment><p>The agent has ended.</p><button class="primary" onClick={onResume}>Resume</button></Fragment>}
            {w.status === 'completed' && <p>Completed {when(w.completed)}.</p>}
            {hasAgent && state === 'gone' && <p>The agent's terminal isn't reachable right now. Retrying…</p>}
          </div>
        )}
      </div>
    </Fragment>
  );
}

const QUICK: [string, string][] = [['Esc', 'Escape'], ['Ctrl-C', 'C-c'], ['↑', 'Up'], ['↓', 'Down'], ['Tab', 'Tab'], ['Enter', 'Enter'], ['1', '1'], ['2', '2'], ['3', '3'], ['y', 'y'], ['n', 'n']];

function InputBar({ w }: { w: Work }) {
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const send = async () => {
    if (!text.trim()) return;
    setBusy(true);
    try { await api('/works/' + enc(w.id) + '/send', { method: 'POST', body: { text, enter: true } }); setText(''); } catch (e) { fail(e); }
    setBusy(false);
  };
  const key = (k: string) => api('/works/' + enc(w.id) + '/keys', { method: 'POST', body: { keys: [k] } }).catch(fail);
  return (
    <div class="inputbar">
      <div class="row" style="flex-wrap:nowrap;align-items:flex-end">
        <label for="say" class="sr">Message to the agent</label>
        <textarea id="say" class="grow" rows={1} placeholder="Message the agent" value={text}
          onInput={(e: any) => { setText(e.target.value); e.target.style.height = 'auto'; e.target.style.height = e.target.scrollHeight + 'px'; }}
          onKeyDown={(e: any) => { if (e.key === 'Enter' && !e.shiftKey && !isPhone()) { e.preventDefault(); send(); } }} />
        <button class="primary" onClick={send} disabled={busy || !text.trim()}>Send</button>
      </div>
      <div class="keys" role="toolbar" aria-label="Keys">
        {QUICK.map(([l, k]) => <button key={k} onClick={() => key(k)} aria-label={'Send ' + l}>{l}</button>)}
      </div>
    </div>
  );
}

// ---- the work pane -------------------------------------------------------

function PRLine({ p }: { p: any }) {
  const st = p.state === 'MERGED' ? ['s-merged', '✓ merged'] : p.state === 'CLOSED' ? ['s-ended', '✓ closed'] : p.draft ? ['muted', 'draft'] : ['s-working', 'open'];
  return (
    <li class="pr">
      <span class={'state ' + st[0]}>{st[1]}</span>
      <a href={p.url} target="_blank" rel="noopener">#{p.number} {p.title}</a>
      {p.state === 'OPEN' && p.ci && <span class={'small ' + (p.ci === 'passing' ? 's-done' : p.ci === 'failing' ? 's-needs' : 'muted')}>CI {p.ci}</span>}
      {p.state === 'OPEN' && p.review && <span class="small muted">{p.review.toLowerCase().replace(/_/g, ' ')}</span>}
    </li>
  );
}

function Section({ title, children, show = true }: any) {
  if (!show) return null;
  return <section><h3>{title}</h3>{children}</section>;
}

function WorkPane({ w, works, onPick, onResume, onDialog }: any) {
  const [editing, setEditing] = useState(false);
  const [summary, setSummary] = useState(w.summary);
  useEffect(() => { setEditing(false); setSummary(w.summary); }, [w.id, w.summary]);
  const id = enc(w.id);
  // Another machine's work, while that machine is offline, is only shown
  // here, as it last said.
  const ro = !!w.offline;
  const done = w.status === 'completed' || ro;
  const save = async () => {
    try { await api('/works/' + id, { method: 'PATCH', body: { summary } }); setEditing(false); } catch (e) { fail(e); }
  };
  const decide = (aid: string, approve: boolean) => api('/approvals/' + enc(aid), { method: 'POST', body: { approve } }).catch(fail);
  const complete = async () => {
    try { await api('/works/' + id + '/complete', { method: 'POST', body: {} }); showToast('Completed'); } catch (e: any) {
      if (e.status === 409 && e.json?.unsaved) onDialog({ kind: 'unsaved', w, unsaved: e.json.unsaved });
      else fail(e);
    }
  };
  const prsByRepo = useMemo(() => {
    const m = new Map<string, any[]>();
    for (const p of allPRs(w)) { const k = p.repo || 'other'; m.set(k, [...(m.get(k) || []), p]); }
    return [...m.entries()];
  }, [w]);
  const parent = w.parent_id ? works.find((x: Work) => x.id === w.parent_id) : null;
  const children = works.filter((x: Work) => x.parent_id === w.id);

  return (
    <aside class="pane" aria-label="Work details">
      {editing ? (
        <div class="row">
          <label for="sum" class="sr">Summary</label>
          <input id="sum" class="grow" value={summary} onInput={(e: any) => setSummary(e.target.value)} onKeyDown={(e: any) => e.key === 'Enter' && save()} autoFocus />
          <button class="primary" onClick={save}>Save</button>
          <button class="ghost" onClick={() => setEditing(false)}>Cancel</button>
        </div>
      ) : (
        <div class="row" style="flex-wrap:nowrap;align-items:flex-start">
          <h2 class="grow">{w.summary || w.id}</h2>
          {!done && <button class="ghost small" onClick={() => setEditing(true)} aria-label="Edit summary">Edit</button>}
        </div>
      )}
      <div class={'s-' + tone(w)}>{label(w)}</div>
      {w.node && <div class="muted small">On {w.node}{ro ? ' · offline, as it last said' : ''}</div>}
      {w.error && <div class="s-needs small">{w.error}</div>}

      {(w.approvals || []).length > 0 && (
        <section><h3 class="s-needs">Needs your OK</h3>
          {w.approvals.map((a: any) => (
            <div class="approval" key={a.id}>
              <div>{a.summary}</div>
              {a.detail && <pre>{a.detail}</pre>}
              {ro ? <div class="muted small">Answer it once {w.node} is back.</div>
                : <div class="row"><button class="primary" onClick={() => decide(a.id, true)}>Approve</button><button class="danger" onClick={() => decide(a.id, false)}>Decline</button></div>}
            </div>
          ))}
        </section>
      )}

      {!ro && <div class="actions">
        {w.status === 'queued' && <button class="primary" onClick={() => api('/works/' + id + '/start', { method: 'POST' }).catch(fail)}>Start</button>}
        {w.status === 'ended' && <button class="primary" onClick={onResume}>Resume</button>}
        {!done && <button onClick={() => onDialog({ kind: 'link', w })}>Add link</button>}
        {!done && <button onClick={complete}>Complete</button>}
      </div>}

      <Section title="Tickets" show={(w.tickets || []).length > 0}>
        <ul>{w.tickets?.map((t: any) => (
          <li key={t.key}><a href={t.url} target="_blank" rel="noopener">{t.key}</a> {t.title} {t.status && <span class="muted small">· {t.status}</span>}</li>
        ))}</ul>
      </Section>
      <Section title="Repos" show={(w.repos || []).length > 0}>
        <ul>{w.repos?.map((r: any) => <li key={r.name}>{r.name} <span class="muted small">{r.branch}</span></li>)}</ul>
      </Section>
      <Section title="PRs" show={prsByRepo.length > 0}>
        {prsByRepo.map(([repo, prs]) => (
          <div key={repo} style="margin-bottom:6px"><div class="muted small">{repo}</div><ul>{prs.map((p) => <PRLine key={p.url} p={p} />)}</ul></div>
        ))}
      </Section>
      <Section title="Docs" show={(w.links || []).length > 0}>
        <ul>{w.links?.map((l: any) => (
          <li key={l.n} class="row" style="flex-wrap:nowrap">
            <a class="grow" href={l.url} target="_blank" rel="noopener">{l.title || l.url}</a>
            <span class="muted small">{l.kind}</span>
            {!done && <button class="ghost small" aria-label={'Remove ' + (l.title || l.url)} onClick={() => api('/works/' + id + '/links/' + l.n, { method: 'DELETE' }).catch(fail)}>×</button>}
          </li>
        ))}</ul>
      </Section>
      <Section title="Attachments" show={!ro && (w.attachments || []).length > 0}>
        <div class="thumbs">{w.attachments?.map((a: any) => (
          <a key={a.n} href={'/works/' + id + '/attachments/' + a.n} target="_blank" rel="noopener" title={a.name}>
            <img src={'/works/' + id + '/attachments/' + a.n} alt={a.name} loading="lazy" />
          </a>
        ))}</div>
      </Section>
      <Section title="Related" show={!!parent || children.length > 0 || !!w.parent_id}>
        <ul>
          {w.parent_id && <li>From: {parent ? <a href="#" onClick={(e: any) => { e.preventDefault(); onPick(parent.id); }}>{parent.summary}</a> : <span class="muted">{w.parent_id}</span>}</li>}
          {children.map((c: Work) => <li key={c.id}>Led to: <a href="#" onClick={(e: any) => { e.preventDefault(); onPick(c.id); }}>{c.summary}</a></li>)}
        </ul>
      </Section>
      <p class="muted small" style="margin-top:18px">Started {when(w.created)}{w.completed ? ' · completed ' + when(w.completed) : ''}</p>
    </aside>
  );
}

// ---- dialogs -------------------------------------------------------------

function Dialog({ title, onClose, children }: any) {
  useEffect(() => {
    const k = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
    window.addEventListener('keydown', k);
    return () => window.removeEventListener('keydown', k);
  }, []);
  return (
    <div class="backdrop" onClick={(e: any) => e.target === e.currentTarget && onClose()}>
      <div class="dialog" role="dialog" aria-modal="true" aria-label={title}><h2>{title}</h2>{children}</div>
    </div>
  );
}

function NewWork({ onClose, onMade }: any) {
  const [summary, setSummary] = useState('');
  const [space, setSpace] = useState(ls.get('space'));
  const [files, setFiles] = useState<File[]>([]);
  const [over, setOver] = useState(false);
  const [busy, setBusy] = useState(false);
  // Which machine runs it: this one, or one joined to it.
  const [nodes, setNodes] = useState<any[]>([]);
  const [node, setNode] = useState('');
  useEffect(() => { api('/nodes').then((n: any) => setNodes(n || [])).catch(() => {}); }, []);
  const add = (list: FileList | File[] | null) => {
    const imgs = [...(list || [])].filter((f) => f.type.startsWith('image/'));
    if (imgs.length) setFiles((cur) => [...cur, ...imgs]);
  };
  const urls = useMemo(() => files.map((f) => URL.createObjectURL(f)), [files]);
  useEffect(() => () => urls.forEach((u) => URL.revokeObjectURL(u)), [urls]);
  const make = async (e: Event) => {
    e.preventDefault();
    if (!summary.trim()) return;
    setBusy(true);
    try {
      ls.set('space', space.trim());
      // Made held so the images are there before the agent starts.
      const w = await api('/works', { method: 'POST', body: { summary: summary.trim(), jira_space: space.trim() || undefined, hold: true, node: node || undefined } });
      for (const [i, f] of files.entries()) {
        const name = f.name && f.name !== 'image.png' ? f.name : `pasted-${i + 1}.${(f.type.split('/')[1] || 'png')}`;
        await api('/works/' + enc(w.id) + '/attachments?name=' + enc(name), { method: 'POST', raw: f });
      }
      await api('/works/' + enc(w.id) + '/start', { method: 'POST' });
      onMade(w.id);
    } catch (err) { fail(err); setBusy(false); }
  };
  return (
    <Dialog title="New work" onClose={onClose}>
      <form onSubmit={make} onPaste={(e: any) => add(e.clipboardData?.files)} style="display:flex;flex-direction:column;gap:10px">
        <label for="nw-sum">What should it do?</label>
        <textarea id="nw-sum" rows={4} value={summary} onInput={(e: any) => setSummary(e.target.value)} autoFocus
          onKeyDown={(e: any) => { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) make(e); }} />
        <label for="nw-space">Jira space <span class="muted small">(optional)</span></label>
        <input id="nw-space" value={space} onInput={(e: any) => setSpace(e.target.value.toUpperCase())} placeholder="e.g. B2B" autocapitalize="characters" />
        {nodes.length > 0 && <Fragment>
          <label for="nw-node">Run on</label>
          <select id="nw-node" value={node} onChange={(e: any) => setNode(e.target.value)}>
            <option value="">This machine</option>
            {nodes.map((n: any) => <option key={n.id} value={n.name} disabled={!n.connected}>{n.name}{n.connected ? '' : ' (offline)'}</option>)}
          </select>
        </Fragment>}
        <div class={'drop' + (over ? ' over' : '')}
          onDragOver={(e: any) => { e.preventDefault(); setOver(true); }} onDragLeave={() => setOver(false)}
          onDrop={(e: any) => { e.preventDefault(); setOver(false); add(e.dataTransfer?.files); }}>
          Paste or drop images here, or <label style="color:var(--needs);cursor:pointer;text-decoration:underline">pick files<input type="file" accept="image/*" multiple class="sr" onChange={(e: any) => { add(e.target.files); e.target.value = ''; }} /></label>
        </div>
        {files.length > 0 && (
          <div class="thumbs">{files.map((f, i) => (
            <div key={i} style="position:relative">
              <img src={urls[i]} alt={f.name} />
              <button type="button" class="ghost small" style="position:absolute;top:-6px;right:-6px;min-height:24px;padding:0 6px;background:var(--card-hi)" aria-label={'Remove ' + f.name}
                onClick={() => setFiles(files.filter((_, j) => j !== i))}>×</button>
            </div>
          ))}</div>
        )}
        <div class="row" style="justify-content:flex-end">
          <button type="button" class="ghost" onClick={onClose}>Cancel</button>
          <button class="primary" type="submit" disabled={busy || !summary.trim()}>{busy ? 'Starting…' : 'Start work'}</button>
        </div>
      </form>
    </Dialog>
  );
}

function AddLink({ w, onClose }: any) {
  const [url, setUrl] = useState('');
  const [title, setTitle] = useState('');
  const save = async (e: Event) => {
    e.preventDefault();
    try { await api('/works/' + enc(w.id) + '/links', { method: 'POST', body: { url: url.trim(), title: title.trim() || undefined } }); onClose(); } catch (err) { fail(err); }
  };
  return (
    <Dialog title="Add link" onClose={onClose}>
      <form onSubmit={save} style="display:flex;flex-direction:column;gap:10px">
        <label for="l-url">URL</label>
        <input id="l-url" type="url" value={url} onInput={(e: any) => setUrl(e.target.value)} autoFocus required />
        <label for="l-title">Title <span class="muted small">(optional)</span></label>
        <input id="l-title" value={title} onInput={(e: any) => setTitle(e.target.value)} />
        <div class="row" style="justify-content:flex-end">
          <button type="button" class="ghost" onClick={onClose}>Cancel</button>
          <button class="primary" type="submit" disabled={!url.trim()}>Add</button>
        </div>
      </form>
    </Dialog>
  );
}

function Unsaved({ w, unsaved, onClose }: any) {
  const [sure, setSure] = useState(false);
  const discard = async () => {
    try { await api('/works/' + enc(w.id) + '/complete', { method: 'POST', body: { discard: true } }); showToast('Completed'); onClose(); } catch (e) { fail(e); }
  };
  return (
    <Dialog title="Unsaved work" onClose={onClose}>
      <p style="margin:0">Completing removes the worktrees, and these hold work that isn't saved anywhere:</p>
      <ul>{unsaved.map((u: any, i: number) => <li key={i}><b>{u.repo}</b> <span class="muted">{u.branch}</span>: {u.reason}</li>)}</ul>
      <div class="row" style="justify-content:flex-end">
        <button class="ghost" onClick={onClose}>Keep it</button>
        {sure ? <button class="danger" onClick={discard}>Yes, throw it away</button> : <button class="danger" onClick={() => setSure(true)}>Discard and complete</button>}
      </div>
    </Dialog>
  );
}

// ---- history -------------------------------------------------------------

function History({ onPick, sel }: any) {
  const [list, setList] = useState<Work[] | null>(null);
  useEffect(() => { api('/works?status=completed').then(setList).catch(fail); }, []);
  return (
    <div class="history" style="overflow-y:auto;flex:1">
      {!list && <p class="muted">Loading…</p>}
      {list && list.length === 0 && <p class="muted">Nothing completed yet.</p>}
      <ul style="list-style:none;margin:0;padding:0">{list?.map((w) => (
        <li key={w.id}>
          <button class={'card b-ended' + (sel === w.id ? ' sel' : '')} onClick={() => onPick(w)}>
            <div class="t">{w.summary}</div>
            <div class="meta muted"><span>{when(w.completed)}</span>{(w.tickets || []).map((t: any) => <span key={t.key}>{t.key}</span>)}<span>{allPRs(w).length} PRs</span></div>
          </button>
        </li>
      ))}</ul>
    </div>
  );
}

// ---- the app ---------------------------------------------------------------

function useViewport(setKb: (b: boolean) => void) {
  useEffect(() => {
    const vv = window.visualViewport;
    if (!vv) return;
    const on = () => {
      document.documentElement.style.setProperty('--vvh', vv.height + 'px');
      setKb(window.innerHeight - vv.height > 120);
      window.scrollTo(0, 0);
    };
    vv.addEventListener('resize', on); vv.addEventListener('scroll', on); on();
    return () => { vv.removeEventListener('resize', on); vv.removeEventListener('scroll', on); };
  }, []);
}

function App() {
  const [authed, setAuthed] = useState<boolean | null>(null);
  useEffect(() => {
    onSignedOut = () => setAuthed(false);
    api('/web/me').then(() => setAuthed(true)).catch(() => setAuthed(false));
  }, []);
  if (authed === null) return null;
  if (!authed) return <Login onDone={() => setAuthed(true)} />;
  return <Main onLogout={async () => { await fetch('/logout', { method: 'POST', credentials: 'same-origin' }); setAuthed(false); }} />;
}

function Main({ onLogout }: { onLogout: () => void }) {
  const { works, live } = useWorks(true);
  const [sel, setSel] = useState(new URLSearchParams(location.hash.slice(1)).get('w') || '');
  const [old, setOld] = useState<Work | null>(null); // a completed work picked from history
  const [view, setView] = useState<'work' | 'history'>('work');
  // A link to a work (#w=...) opens on its agent.
  const [tab, setTab] = useState<'works' | 'agent' | 'details'>(sel ? 'agent' : 'works');
  const [drawer, setDrawer] = useState(false);
  const [dialog, setDialog] = useState<any>(null);
  const [kb, setKb] = useState(false);
  useViewport(setKb);


  useEffect(() => { history.replaceState(null, '', sel ? '#w=' + enc(sel) : location.pathname); }, [sel]);
  useEffect(() => {
    const on = () => { const id = new URLSearchParams(location.hash.slice(1)).get('w'); if (id) pick(id); };
    window.addEventListener('hashchange', on);
    return () => window.removeEventListener('hashchange', on);
  }, []);
  useEffect(() => { if (!sel && works.length && !isPhone()) setSel(works[0].id); }, [works.length]);

  const w = view === 'history' ? old : works.find((x) => x.id === sel) || null;
  const needs = works.filter(needsYou).length;
  useEffect(() => { document.title = needs ? `(${needs}) Lasagna` : 'Lasagna'; }, [needs]);

  const pick = (id: string) => { setView('work'); setOld(null); setSel(id); setDrawer(false); if (isPhone()) setTab('agent'); };
  const resume = () => w && api('/works/' + enc(w.id) + '/resume', { method: 'POST' }).catch(fail);

  return (
    <div class={`app t-${tab}` + (drawer ? ' drawer' : '') + (kb ? ' kb' : '')}>
      <Rail works={works} sel={view === 'work' ? sel : ''} live={live} onPick={pick}
        onNew={() => setDialog({ kind: 'new' })} onHistory={() => { setView('history'); setDrawer(false); setTab('agent'); }} onLogout={onLogout} />
      {drawer && <div class="backdrop" style="z-index:9;background:rgba(0,0,0,.3)" onClick={() => setDrawer(false)} />}
      <main class="center">
        {view === 'history' ? (
          <Fragment>
            <div class="term-head">
              <button class="ghost menu" onClick={() => setDrawer(true)} aria-label="Show works">☰</button>
              <span class="title grow">History</span>
              <button class="ghost" onClick={() => { setView('work'); setOld(null); }}>Back</button>
            </div>
            <History sel={old?.id} onPick={(x: Work) => { setOld(x); if (isPhone()) setTab('details'); }} />
          </Fragment>
        ) : w && w.offline ? (
          <Fragment>
            <div class="term-head">
              <button class="ghost menu" onClick={() => setDrawer(true)} aria-label="Show works">☰</button>
              <span class="title grow">{w.summary || w.id}</span>
            </div>
            <div style="position:relative;flex:1"><div class="term-empty"><p>{w.node} is offline: its terminal comes back when it reconnects.</p></div></div>
          </Fragment>
        ) : w ? (
          <Fragment>
            <AgentTerm key={w.id} w={w} onMenu={() => setDrawer(true)} onResume={resume} />
            {!['queued', 'ended', 'completed'].includes(w.status) && <InputBar w={w} />}
          </Fragment>
        ) : (
          <div class="term-empty">
            <button class="ghost menu" onClick={() => setDrawer(true)}>☰ Works</button>
            <p>Pick a work, or start a new one.</p>
            <button class="primary" onClick={() => setDialog({ kind: 'new' })}>+ New work</button>
          </div>
        )}
      </main>
      {w ? <WorkPane w={w} works={works} onPick={pick} onResume={resume} onDialog={setDialog} />
        : <aside class="pane"><p class="muted">No work picked.</p></aside>}
      <nav class="tabs" role="tablist" aria-label="Views">
        <button role="tab" aria-selected={tab === 'works'} onClick={() => setTab('works')}>Works{needs > 0 && <span class="badge" aria-label={needs + ' need you'}>{needs}</span>}</button>
        <button role="tab" aria-selected={tab === 'agent'} onClick={() => setTab('agent')}>Agent</button>
        <button role="tab" aria-selected={tab === 'details'} onClick={() => setTab('details')}>Details</button>
      </nav>
      {dialog?.kind === 'new' && <NewWork onClose={() => setDialog(null)} onMade={(id: string) => { setDialog(null); pick(id); }} />}
      {dialog?.kind === 'link' && <AddLink w={dialog.w} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'unsaved' && <Unsaved w={dialog.w} unsaved={dialog.unsaved} onClose={() => setDialog(null)} />}
      <Toast />
    </div>
  );
}

render(<App />, document.getElementById('app')!);
