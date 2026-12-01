// The Lasagna web UI, laid out like the Mac app: works on the left, the
// agent as a chat in the middle (or its terminal), the work's details on the
// right; on a phone, a works list and then a work's chat. Served by the
// daemon, bundled by cmd/webbuild into internal/web/dist.
import { h, render, Fragment } from 'preact';
import { useState, useEffect, useRef, useMemo, useCallback } from 'preact/hooks';
import { Terminal } from '@xterm/xterm';

type Work = any;
type Item = any;
type Call = any;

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
const wpath = (id: string) => '/works/' + enc(id);
const wsURL = (path: string) => (location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + path;
const isPhone = () => window.matchMedia('(max-width: 699px)').matches;
const isWide = () => window.matchMedia('(min-width: 1100px)').matches;
const when = (unix: number) => (unix ? new Date(unix * 1000).toLocaleString() : '');

function allPRs(w: Work): any[] {
  const out: any[] = [];
  for (const r of w.repos || []) for (const p of r.prs || []) out.push({ ...p, repo: p.repo || r.name });
  for (const p of w.linked_prs || []) if (!out.some((x) => x.url === p.url)) out.push(p);
  return out;
}

const waits = (w: Work) => w.status === 'needs_input' || (w.approvals || []).length > 0;
const working = (w: Work) => w.status === 'working' || w.status === 'starting';
const hasAgent = (w: Work) => !['queued', 'ended', 'completed'].includes(w.status);

// The order the sidebar shows works in: pinned first, then those waiting on
// you, then those working, then the rest, each as the daemon listed them.
function order(works: Work[]): Work[] {
  const g = (w: Work) => (w.offline ? 3 : waits(w) ? 0 : working(w) ? 1 : 2);
  return works.map((w, i) => ({ w, i })).sort((a, b) => {
    const pa = a.w.pinned ? 0 : 1, pb = b.w.pinned ? 0 : 1;
    if (pa !== pb) return pa - pb;
    return g(a.w) - g(b.w) || a.i - b.i;
  }).map((x) => x.w);
}

// A repo's two-letter mark, in a colour of its own.
function initials(name: string) {
  const words = name.split(/[-_. ]/).filter(Boolean);
  return (words.length >= 2 ? words[0][0] + words[1][0] : name.slice(0, 2)).toUpperCase();
}
const HUES = ['#2dd4bf', '#818cf8', '#f472b6', '#fbbf24', '#60a5fa', '#a3e635', '#fb923c'];
function hue(name: string) { let s = 0; for (const c of name) s += c.codePointAt(0) || 0; return HUES[s % HUES.length]; }
function Badge({ name }: { name: string }) {
  const c = hue(name);
  return <span class="badge" style={`color:${c};background:${c}29`}>{initials(name)}</span>;
}
function repoLine(w: Work) {
  const r = w.repos || [];
  return r.length ? r[0].name + (r.length > 1 ? ` +${r.length - 1}` : '') : '';
}
function secondLine(w: Work) {
  if (w.node) return 'on ' + w.node;
  const t = (w.tickets || [])[0];
  if (t) return t.key + (t.title ? ' · ' + t.title : '');
  const b = (w.repos || [])[0]?.branch;
  return b || w.status_detail || '';
}

function ago(unix: number, now = Date.now()) {
  if (!unix) return '';
  const s = Math.floor(now / 1000 - unix);
  if (s < 60) return 'now';
  if (s < 3600) return Math.floor(s / 60) + 'm';
  if (s < 86400) return Math.floor(s / 3600) + 'h';
  return Math.floor(s / 86400) + 'd';
}

function took(ms: number) {
  const s = Math.max(0, Math.floor((ms || 0) / 1000));
  if (s < 60) return s + 's';
  if (s < 3600) return `${Math.floor(s / 60)}m ${s % 60}s`;
  return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
}
const since = (iso?: string, now = Date.now()) => (iso ? now - Date.parse(iso) : 0);

// Ticks once a second while on, so timers move.
function useNow(on: boolean) {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    if (!on) return;
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [on]);
  return now;
}

// Claude's model id as a name: "claude-opus-5-5" is "Opus 5.5".
function modelName(m?: string) {
  if (!m) return 'Model';
  let parts = m.replace(/\[.*$/, '').split('-');
  if (parts[0] === 'claude') parts = parts.slice(1);
  if (/^\d{8}$/.test(parts[parts.length - 1] || '')) parts.pop();
  const fam = parts[0] || m;
  const ver = parts.slice(1).filter((p) => /^\d+$/.test(p)).join('.');
  return fam[0].toUpperCase() + fam.slice(1) + (ver ? ' ' + ver : '');
}
const MODELS: [string, string][] = [['opus', 'Opus'], ['sonnet', 'Sonnet'], ['haiku', 'Haiku'], ['default', 'Default']];
const MODES: [string, string][] = [['default', 'Default'], ['accept-edits', 'Accept edits'], ['plan', 'Plan'], ['auto', 'Auto']];
const modeLabel = (m?: string) => (MODES.find(([k]) => k === m)?.[1] || (m === 'bypass' ? 'Bypass' : 'Mode'));

// ---- markdown ------------------------------------------------------------

// A small markdown renderer for the agent's replies: everything is escaped,
// and only these tags are made: headings, paragraphs, lists, quotes, code,
// tables, bold, italic, inline code and http(s) links.
const esc = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

function inline(src: string): string {
  const codes: string[] = [];
  let s = src.replace(/`([^`]+)`/g, (_m, c) => { codes.push(c); return `\u0000${codes.length - 1}\u0000`; });
  s = esc(s);
  s = s.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, (_m, t, u) => `<a href="${u}" target="_blank" rel="noopener">${t}</a>`);
  s = s.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
  s = s.replace(/(^|[\s(])\*([^*\s][^*]*)\*/g, '$1<em>$2</em>');
  s = s.replace(/(^|[\s(])_([^_\s][^_]*)_(?=[\s.,;:)!?]|$)/g, '$1<em>$2</em>');
  return s.replace(/\u0000(\d+)\u0000/g, (_m, i) => `<code>${esc(codes[+i])}</code>`);
}

function markdown(src: string): string {
  const lines = (src || '').replace(/\r/g, '').split('\n');
  const out: string[] = [];
  let i = 0;
  const cells = (l: string) => l.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((c) => c.trim());
  while (i < lines.length) {
    const l = lines[i];
    if (/^\s*```/.test(l)) {
      const body: string[] = [];
      i++;
      while (i < lines.length && !/^\s*```/.test(lines[i])) body.push(lines[i++]);
      i++;
      out.push(`<pre><code>${esc(body.join('\n'))}</code></pre>`);
      continue;
    }
    if (/^\s*$/.test(l)) { i++; continue; }
    const hm = /^(#{1,6})\s+(.*)$/.exec(l);
    if (hm) { const n = Math.min(3, hm[1].length); out.push(`<h${n}>${inline(hm[2])}</h${n}>`); i++; continue; }
    if (l.includes('|') && i + 1 < lines.length && /^\s*\|?\s*:?-{2,}/.test(lines[i + 1])) {
      const head = cells(l);
      i += 2;
      const rows: string[][] = [];
      while (i < lines.length && lines[i].includes('|') && lines[i].trim()) rows.push(cells(lines[i++]));
      out.push('<div class="tbl"><table><thead><tr>' + head.map((c) => `<th>${inline(c)}</th>`).join('') + '</tr></thead><tbody>' +
        rows.map((r) => '<tr>' + r.map((c) => `<td>${inline(c)}</td>`).join('') + '</tr>').join('') + '</tbody></table></div>');
      continue;
    }
    if (/^\s*>/.test(l)) {
      const q: string[] = [];
      while (i < lines.length && /^\s*>/.test(lines[i])) q.push(lines[i++].replace(/^\s*>\s?/, ''));
      out.push(`<blockquote>${inline(q.join(' '))}</blockquote>`);
      continue;
    }
    if (/^\s*([-*+]|\d+[.)])\s+/.test(l)) {
      const ordered = /^\s*\d/.test(l);
      const items: string[] = [];
      while (i < lines.length && /^\s*([-*+]|\d+[.)])\s+/.test(lines[i])) {
        let it = lines[i++].replace(/^\s*([-*+]|\d+[.)])\s+/, '');
        while (i < lines.length && /^\s{2,}\S/.test(lines[i]) && !/^\s*([-*+]|\d+[.)])\s+/.test(lines[i])) it += ' ' + lines[i++].trim();
        items.push(`<li>${inline(it)}</li>`);
      }
      out.push(ordered ? `<ol>${items.join('')}</ol>` : `<ul>${items.join('')}</ul>`);
      continue;
    }
    const p: string[] = [];
    while (i < lines.length && lines[i].trim() && !/^\s*(```|#{1,6}\s|>|[-*+]\s|\d+[.)]\s)/.test(lines[i])) {
      if (lines[i].includes('|') && i + 1 < lines.length && /^\s*\|?\s*:?-{2,}/.test(lines[i + 1])) break;
      p.push(lines[i++]);
    }
    if (p.length) out.push(`<p>${inline(p.join(' '))}</p>`);
    else i++;
  }
  return out.join('');
}

// ---- toast ---------------------------------------------------------------

let showToast = (_m: string, _err?: boolean) => {};

function Toast() {
  const [t, setT] = useState<{ m: string; err?: boolean } | null>(null);
  useEffect(() => {
    let timer: any;
    showToast = (m, err) => { setT({ m, err }); clearTimeout(timer); timer = setTimeout(() => setT(null), 4500); };
  }, []);
  return t ? <div class={'toast' + (t.err ? ' err' : '')} role="status">{t.m}</div> : null;
}

const fail = (e: any) => { if (!(e instanceof HttpError && e.status === 401)) showToast(e.message || String(e), true); };

function Mark() { return <span class="mark" aria-hidden="true"><i /><i /><i /></span>; }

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
      <form onSubmit={submit} class="surface" style="padding:24px">
        <h1 style="margin:0;font-size:20px;display:flex;align-items:center;gap:8px"><Mark /> Lasagna</h1>
        <p class="muted" style="margin:0">Open the link from <code>lasagna web</code> (or <b>w</b> on the rail), or paste the token from <code>~/.lasagna/token</code>.</p>
        <label for="token" class="sr">Token</label>
        <input id="token" class="field" type="password" autocomplete="current-password" placeholder="Token" value={token} onInput={(e: any) => setToken(e.target.value)} autoFocus />
        {err && <div class="c-danger small" role="alert">{err}</div>}
        <button class="btn primary" type="submit" disabled={!token.trim()}>Sign in</button>
      </form>
    </div>
  );
}

// ---- live state ----------------------------------------------------------

type Thread = { items: Item[]; cursor: string; loaded: boolean; error?: string };

// The works, each work's chat and dialog, kept live from /events?chat=1.
function useLive(enabled: boolean) {
  const [works, setWorks] = useState<Work[]>([]);
  const [live, setLive] = useState(false);
  const [chats, setChats] = useState<Record<string, Thread>>({});
  const [prompts, setPrompts] = useState<Record<string, any>>({});
  const [activity, setActivity] = useState<Record<string, number>>({});
  useEffect(() => {
    if (!enabled) return;
    let ws: WebSocket | null = null; let stop = false; let delay = 500; let timer: any;
    const touch = (id: string) => setActivity((a) => ({ ...a, [id]: Date.now() / 1000 }));
    const connect = () => {
      ws = new WebSocket(wsURL('/events?chat=1'));
      ws.onopen = () => { setLive(true); delay = 500; };
      ws.onmessage = (m) => {
        const ev = JSON.parse(m.data);
        if (ev.type === 'chat') {
          touch(ev.id);
          setChats((c) => {
            const t = c[ev.id];
            if (!t) return c;
            const items = t.items.slice();
            for (const it of ev.items || []) {
              const i = items.findIndex((x) => x.id === it.id);
              if (i >= 0) items[i] = it; else items.push(it);
            }
            return { ...c, [ev.id]: { ...t, items } };
          });
          return;
        }
        if (ev.type === 'prompt') {
          setPrompts((p) => ({ ...p, [ev.id]: ev.prompt && ev.prompt.kind ? ev.prompt : null }));
          return;
        }
        if (ev.type === 'status') touch(ev.id);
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
        api('/web/me').catch(() => {});
        timer = setTimeout(connect, delay);
        delay = Math.min(delay * 2, 10000);
      };
    };
    connect();
    return () => { stop = true; clearTimeout(timer); ws?.close(); };
  }, [enabled]);

  const loadChat = useCallback(async (id: string) => {
    try {
      const page = await api(wpath(id) + '/chat?limit=200');
      setChats((c) => ({ ...c, [id]: { items: page.items || [], cursor: page.cursor || '', loaded: true } }));
    } catch (e: any) {
      setChats((c) => ({ ...c, [id]: { items: [], cursor: '', loaded: true, error: e.message } }));
    }
  }, []);
  const loadOlder = useCallback(async (id: string, cursor: string) => {
    try {
      const page = await api(wpath(id) + '/chat?limit=200&after=' + enc(cursor));
      setChats((c) => {
        const t = c[id]; if (!t) return c;
        const known = new Set(t.items.map((x) => x.id));
        return { ...c, [id]: { ...t, items: [...(page.items || []).filter((x: Item) => !known.has(x.id)), ...t.items], cursor: page.cursor || '' } };
      });
    } catch (e) { fail(e); }
  }, []);
  const loadPrompt = useCallback(async (id: string) => {
    try { const p = await api(wpath(id) + '/prompt'); setPrompts((x) => ({ ...x, [id]: p && p.kind ? p : null })); } catch { /* an older daemon */ }
  }, []);
  return { works, live, chats, prompts, activity, loadChat, loadOlder, loadPrompt };
}

// ---- the sidebar ---------------------------------------------------------

function Status({ w, age }: { w: Work; age: string }) {
  if (w.offline) return <span class="st c-faint">○ Offline</span>;
  if (waits(w)) {
    const perm = (w.approvals || []).length > 0 || (w.status_detail || '').startsWith('asks permission');
    return <span class="st c-warning">{perm ? '⛉ Approval' : '? Asked'}</span>;
  }
  if (working(w)) return <span class="st"><span class="spin" aria-label="working" /> <span class="faint">{age}</span></span>;
  if (w.status === 'ended' || w.error) return <span class="st c-danger" title={w.error || 'The agent ended'}>! {w.status === 'ended' ? 'Ended' : 'Error'}</span>;
  if (w.status === 'queued') return <span class="st faint">▷ Queued</span>;
  if (w.status === 'idle') return <span class="st"><span class="faint">{age}</span> <span class="dot" aria-label="done" /></span>;
  return <span class="st faint">{w.status}</span>;
}

function WorkRow({ w, sel, age, onPick, onMenu }: any) {
  const first = (w.repos || [])[0];
  return (
    <button class={'row-w' + (sel ? ' sel' : '') + (w.offline ? ' off' : '')} onClick={onPick} aria-current={sel ? 'true' : undefined}
      onContextMenu={(e: any) => { e.preventDefault(); onMenu(e.clientX, e.clientY); }}>
      <div class="l1">
        {first ? <Fragment><Badge name={first.name} /><span class="repo">{repoLine(w)}</span></Fragment>
          : <span class="faint">{w.node || 'No repo yet'}</span>}
        <span class="grow" />
        {w.pinned && <span class="pin" title="Pinned">⚑</span>}
        <Status w={w} age={age} />
      </div>
      <div class="l2">{w.summary || w.id}</div>
      <div class={'l3' + (w.node ? ' node' : '')}><span>{w.node ? '▣ ' : ''}{secondLine(w)}</span></div>
    </button>
  );
}

function Sidebar({ works, sel, live, activity, nodes, onPick, onMenu, onNew, onHistory, onLogout }: any) {
  const [q, setQ] = useState('');
  const now = useNow(true);
  const shown = useMemo(() => {
    const s = q.trim().toLowerCase();
    const all = order(works);
    if (!s) return all;
    return all.filter((w: Work) => [w.summary, ...(w.tickets || []).map((t: any) => t.key), ...allPRs(w).map((p) => '#' + p.number)]
      .some((x) => (x || '').toLowerCase().includes(s)));
  }, [works, q]);
  const on = nodes.filter((n: any) => n.connected).length;
  return (
    <nav class="side" aria-label="Works">
      <div class="brand"><Mark /> Lasagna <span class={'conn' + (live ? ' on' : '')} title={live ? 'live' : 'reconnecting'} /></div>
      <div class="search">
        <label><span aria-hidden="true">⌕</span><span class="sr">Search</span>
          <input value={q} placeholder="Search" onInput={(e: any) => setQ(e.target.value)} /></label>
        <button class="icon" onClick={onNew} title="New work" aria-label="New work">✎</button>
      </div>
      <div class="rows">
        {works.length === 0 && <div class="empty"><b>No works yet</b>Start one with the ✎ button.</div>}
        {works.length > 0 && shown.length === 0 && <div class="empty"><b>No matches</b>Nothing matches “{q}”.</div>}
        {shown.map((w: Work) => (
          <WorkRow key={w.id} w={w} sel={w.id === sel} age={ago(activity[w.id] || w.created, now)}
            onPick={() => onPick(w.id)} onMenu={(x: number, y: number) => onMenu(w, x, y)} />
        ))}
      </div>
      <div class="side-foot">
        <button class="btn quiet" onClick={onHistory}>Completed ›</button>
        <span class="grow" />
        {nodes.length > 0 && <span class="small muted" title={nodes.map((n: any) => `${n.name}: ${n.connected ? 'connected' : 'offline'}`).join('\n')}>
          <span class="dot" style={on === nodes.length ? '' : 'background:var(--faint)'} /> {nodes.length === 1 ? nodes[0].name : `${on}/${nodes.length} machines`}</span>}
        <button class="btn quiet" onClick={onLogout}>Sign out</button>
      </div>
    </nav>
  );
}

function Menu({ x, y, items, onClose }: { x: number; y: number; items: any[]; onClose: () => void }) {
  useEffect(() => {
    const off = () => onClose();
    const k = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
    setTimeout(() => window.addEventListener('click', off), 0);
    window.addEventListener('keydown', k);
    return () => { window.removeEventListener('click', off); window.removeEventListener('keydown', k); };
  }, []);
  const left = Math.min(x, window.innerWidth - 210), top = Math.min(y, window.innerHeight - items.length * 34 - 20);
  return (
    <div class="menu" style={`left:${left}px;top:${top}px`} role="menu">
      {items.map((it, i) => it === '-' ? <hr key={i} /> : (
        <button key={i} role="menuitem" class={it.danger ? 'danger' : ''} disabled={it.disabled} onClick={() => { onClose(); it.run(); }}>{it.label}</button>
      ))}
    </div>
  );
}

// ---- the chat ------------------------------------------------------------

// The files each turn edited, by the id of the turn's last item: where its
// changes card goes. A turn runs from one thing the user said to the next.
function turnChanges(items: Item[]): Record<string, { path: string; added: number; removed: number }[]> {
  const out: Record<string, any[]> = {};
  let files: any[] = []; let last = '';
  const close = () => { if (last && files.length) out[last] = files; files = []; };
  const add = (c: Call) => {
    if (c.path && c.ok) {
      const f = files.find((x) => x.path === c.path);
      if (f) { f.added += c.added || 0; f.removed += c.removed || 0; } else files.push({ path: c.path, added: c.added || 0, removed: c.removed || 0 });
    }
    for (const s of c.agent?.calls || []) add(s);
  };
  for (const it of items) {
    if (it.kind === 'user') close();
    for (const c of it.calls || []) add(c);
    last = it.id;
  }
  close();
  return out;
}

function CallLine({ c, now }: { c: Call; now: number }) {
  const mk = c.running ? '◌' : c.ok ? '✓' : '✕';
  return (
    <div class="call">
      <span class={'mk ' + (c.running ? 'faint' : c.ok ? 'c-success' : 'c-danger')}>{mk}</span>
      <span class="tool">{c.tool}</span>
      <span class="sum">{c.summary}</span>
      {c.running && c.at && <span class="faint">{took(since(c.at, now))}</span>}
    </div>
  );
}

function AgentGroup({ a, now }: { a: any; now: number }) {
  const [open, setOpen] = useState(!!a.running);
  return (
    <div class="agent">
      <button class="ah" style="border:0;background:none;padding:0;cursor:pointer;color:inherit;width:100%;text-align:left" onClick={() => setOpen(!open)}>
        {a.running ? <span class="spin" /> : <span class="c-success">✓</span>}
        <b>{a.type || 'agent'}</b><span class="muted grow" style="white-space:nowrap;overflow:hidden;text-overflow:ellipsis">{a.description}</span>
        <span class="faint">{a.took_ms ? took(a.took_ms) : ''} · {(a.calls || []).length + (a.more || 0)} calls</span>
        <span class={'chev' + (open || a.running ? ' open' : '')}>›</span>
      </button>
      {(open || a.running) && <div class="calls">
        {a.more > 0 && <div class="faint small">{a.more} earlier calls</div>}
        {(a.calls || []).map((c: Call, i: number) => <CallLine key={i} c={c} now={now} />)}
      </div>}
    </div>
  );
}

function ToolGroup({ it, now }: { it: Item; now: number }) {
  const [open, setOpen] = useState(false);
  const calls: Call[] = it.calls || [];
  const runningCall = calls.find((c) => c.running);
  return (
    <div class="tools">
      {runningCall ? (
        <div class="running">
          <span class="spin" /> <span>Running {runningCall.tool}:</span>
          <span class="sum grow">{runningCall.summary}</span>
          {runningCall.at && <span class="faint">{took(since(runningCall.at, now))}</span>}
          <button class="icon" style="width:22px;height:22px" onClick={() => setOpen(!open)} aria-label="Show steps"><span class={'chev' + (open ? ' open' : '')}>›</span></button>
        </div>
      ) : (
        <button onClick={() => setOpen(!open)}>Worked for {took(it.took_ms)} <span class={'chev' + (open ? ' open' : '')}>›</span></button>
      )}
      {calls.filter((c) => c.agent).map((c, i) => (open || c.running) && <AgentGroup key={'a' + i} a={{ ...c.agent, running: c.agent.running || c.running }} now={now} />)}
      {open && <div class="calls">{calls.filter((c) => !c.agent).map((c, i) => <CallLine key={i} c={c} now={now} />)}
        {it.truncated && <div class="faint small">Cut short here; the terminal has the rest.</div>}</div>}
    </div>
  );
}

function ChangesCard({ files, onDiff }: { files: any[]; onDiff: () => void }) {
  const [open, setOpen] = useState(false);
  const a = files.reduce((s, f) => s + f.added, 0), r = files.reduce((s, f) => s + f.removed, 0);
  return (
    <div class="surface">
      <div class="changes">
        <span aria-hidden="true">▤</span>
        <b>{files.length} changed file{files.length === 1 ? '' : 's'}</b>
        <span class="plus">+{a}</span><span class="minus">−{r}</span>
        <button class="icon" style="width:22px;height:22px" onClick={() => setOpen(!open)} aria-label="Show files"><span class={'chev' + (open ? ' open' : '')}>›</span></button>
        <span class="grow" />
        <button class="btn quiet" onClick={onDiff}>Open diff</button>
      </div>
      {open && <div class="files">{files.map((f) => <div key={f.path}><span class="mono grow">{f.path}</span><span class="plus">+{f.added}</span><span class="minus">−{f.removed}</span></div>)}</div>}
    </div>
  );
}

function ChatItem({ it, now }: { it: Item; now: number }) {
  switch (it.kind) {
    case 'user':
      return (
        <div class="bubble-row"><div>
          {it.images > 0 && <div class="imgs">{Array.from({ length: it.images }).map((_, i) => <span key={i}>▧</span>)}</div>}
          {it.text && <div class="bubble">{it.text}</div>}
        </div></div>
      );
    case 'assistant':
      return <div class="md" dangerouslySetInnerHTML={{ __html: markdown(it.markdown || '') + (it.truncated ? '<p class="faint small">Cut short here; the terminal has the rest.</p>' : '') }} />;
    case 'tools': return <ToolGroup it={it} now={now} />;
    case 'question':
      return (
        <div class="surface question-i">
          <div style="font-weight:500">? {it.prompt}</div>
          <div class="small muted" style="margin:4px 0">{(it.options || []).join('  ·  ')}</div>
          <div class={'small ' + (it.answered ? 'faint' : 'c-warning')}>{it.answered ? 'Answered' : 'Waiting for your answer'}</div>
        </div>
      );
    case 'approval':
      return <div class={'small ' + (it.pending ? 'c-warning' : 'muted')}>⛉ {it.tool} <span class="mono">{it.input}</span></div>;
    case 'note': return <div class="note">✱ {it.text}</div>;
  }
  return null;
}

function ChatView({ w, thread, onOlder, onDiff, onTerminal }: any) {
  const box = useRef<HTMLDivElement>(null);
  const bottom = useRef(true);
  const [unseen, setUnseen] = useState(false);
  const isWorking = working(w);
  const runningCall = (thread?.items || []).some((it: Item) => (it.calls || []).some((c: Call) => c.running || c.agent?.running));
  const now = useNow(isWorking || runningCall);
  const changes = useMemo(() => turnChanges(thread?.items || []), [thread?.items]);
  const items: Item[] = thread?.items || [];
  const lastUser = [...items].reverse().find((x) => x.kind === 'user');
  const lastId = items.length ? items[items.length - 1].id : '';

  useEffect(() => {
    const el = box.current; if (!el) return;
    if (bottom.current) el.scrollTop = el.scrollHeight; else setUnseen(true);
  }, [lastId, items.length, thread?.loaded]);
  useEffect(() => { bottom.current = true; setUnseen(false); const el = box.current; if (el) el.scrollTop = el.scrollHeight; }, [w.id]);

  const onScroll = () => {
    const el = box.current; if (!el) return;
    bottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 60;
    if (bottom.current) setUnseen(false);
    if (el.scrollTop < 40 && thread?.cursor) onOlder(thread.cursor);
  };

  return (
    <div class="chat" ref={box} onScroll={onScroll} style="position:relative">
      <div class="col">
        {thread?.cursor && <button class="btn quiet" style="align-self:center" onClick={() => onOlder(thread.cursor)}>Load earlier</button>}
        {thread?.error ? (
          <div class="empty"><b>Can't read this chat</b>{thread.error}<button class="btn" onClick={onTerminal}>Show the terminal</button></div>
        ) : !thread?.loaded ? (
          <div class="empty" style="padding-top:80px"><span class="spin" />Loading the conversation…</div>
        ) : items.length === 0 ? (
          <div class="empty" style="padding-top:120px"><b>Nothing said yet</b>The agent's conversation shows here as it goes.</div>
        ) : items.map((it) => (
          <Fragment key={it.id}>
            <ChatItem it={it} now={now} />
            {changes[it.id] && <ChangesCard files={changes[it.id]} onDiff={onDiff} />}
          </Fragment>
        ))}
        {isWorking && thread?.loaded && <div class="working"><span class="spin" /> Working{lastUser?.at ? ' · ' + took(since(lastUser.at, now)) : ''}</div>}
      </div>
      {unseen && <button class="btn" style="position:sticky;bottom:10px;left:50%;transform:translateX(-50%);box-shadow:var(--shadow)"
        onClick={() => { const el = box.current; if (el) el.scrollTop = el.scrollHeight; setUnseen(false); }}>↓ New messages</button>}
    </div>
  );
}

// ---- cards over the composer ---------------------------------------------

function PromptCard({ w, p, onTerminal, onReload }: any) {
  const [reply, setReply] = useState('');
  const [ticked, setTicked] = useState<string[]>([]);
  useEffect(() => { setTicked((p.options || []).filter((o: any) => o.checked).map((o: any) => o.key)); }, [p.seen]);
  const answer = async (body: any) => {
    try { await api(wpath(w.id) + '/prompt', { method: 'POST', body: { seen: p.seen, ...body } }); onReload(); }
    catch (e: any) { if (e.status === 409) { showToast('The dialog changed; showing it again.'); onReload(); } else fail(e); }
  };
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement;
      if (t && (t.tagName === 'TEXTAREA' || t.tagName === 'INPUT')) return;
      if ((p.kind === 'permission' || !p.multi) && (p.options || []).some((o: any) => o.key === e.key)) { e.preventDefault(); answer({ choose: e.key }); }
    };
    window.addEventListener('keydown', k);
    return () => window.removeEventListener('keydown', k);
  }, [p.seen]);
  const short = (l: string) => {
    const lo = l.toLowerCase();
    if (lo.startsWith('no,') || lo.startsWith('no ')) return 'Decline';
    if (l === 'Yes') return 'Allow once';
    if (lo.startsWith("yes, and don't ask again")) return 'Always allow' + l.slice("Yes, and don't ask again".length);
    return l;
  };
  const opts = p.options || [];
  return (
    <div class="surface pcard" role="group" aria-label="Claude is asking">
      <div class="row" style="flex-wrap:nowrap">
        <span class="lab">{p.kind === 'permission' ? 'APPROVAL NEEDED' : 'QUESTION'}</span>
        {p.subagent && <span class="small muted">from the {p.subagent} agent</span>}
        <span class="grow" />
        <button class="btn quiet" style="height:24px;padding:0 6px;font-weight:400;font-size:12px" onClick={onTerminal}>Answer in terminal</button>
      </div>
      {p.kind === 'permission' ? (
        <Fragment>
          <div class="ttl">{p.tool || 'Permission'}</div>
          {p.input && <div class="cmd">{p.input}</div>}
          {p.prompt && <div class="small muted">{p.prompt}</div>}
          <div class="row">
            {opts.map((o: any, i: number) => (
              <button key={o.key} title={o.label + ' (press ' + o.key + ')'}
                class={'btn ' + (i === 0 ? 'primary' : o.label.toLowerCase().startsWith('no') ? 'danger' : '')}
                onClick={() => answer({ choose: o.key })}>{short(o.label)} <span class="k">{o.key}</span></button>
            ))}
          </div>
          <form class="row" style="flex-wrap:nowrap" onSubmit={(e: any) => { e.preventDefault(); if (reply.trim()) { answer({ text: reply.trim() }); setReply(''); } }}>
            <input class="field" style="height:32px;padding:0 10px;font-size:13px" placeholder="Or tell Claude what to do instead…" value={reply} onInput={(e: any) => setReply(e.target.value)} />
            <button class="btn" type="submit" disabled={!reply.trim()}>Send</button>
          </form>
        </Fragment>
      ) : (
        <Fragment>
          <div class="ttl">{p.prompt}</div>
          <div style="display:flex;flex-direction:column;gap:4px">
            {opts.map((o: any) => (
              <button key={o.key} class="opt" onClick={() => p.multi ? setTicked(ticked.includes(o.key) ? ticked.filter((k) => k !== o.key) : [...ticked, o.key]) : answer({ choose: o.key })}>
                <span class="key">{p.multi ? (ticked.includes(o.key) ? '✓' : '') : o.key}</span>
                <span><div style="font-weight:500;font-size:13px">{o.label}</div>{o.description && <div class="d">{o.description}</div>}</span>
              </button>
            ))}
          </div>
          {p.multi && <button class="btn primary" style="align-self:flex-start" disabled={!ticked.length} onClick={() => answer({ choose: opts.map((o: any) => o.key).filter((k: string) => ticked.includes(k)).join(',') })}>Submit</button>}
          {p.other && <form class="row" style="flex-wrap:nowrap" onSubmit={(e: any) => { e.preventDefault(); if (reply.trim()) { answer({ text: reply.replace(/\n/g, ' ').trim() }); setReply(''); } }}>
            <input class="field" style="height:32px;padding:0 10px;font-size:13px" placeholder="Something else…" value={reply} onInput={(e: any) => setReply(e.target.value)} />
            <button class="btn" type="submit" disabled={!reply.trim()}>Send</button>
          </form>}
        </Fragment>
      )}
    </div>
  );
}

function ApprovalCard({ a, ro }: { a: any; ro: boolean }) {
  const decide = (approve: boolean) => api('/approvals/' + enc(a.id), { method: 'POST', body: { approve } }).catch(fail);
  return (
    <div class="surface pcard">
      <span class="lab">APPROVAL NEEDED</span>
      <div class="ttl">{a.kind === 'pr_create' ? 'Open a pull request' : 'Create a ticket'}</div>
      <div style="font-size:13px;color:var(--text2)">{a.summary}</div>
      {a.detail && <div class="cmd">{a.detail}</div>}
      {ro ? <div class="small muted">Answer it once that machine is back.</div> : (
        <div class="row"><button class="btn primary" onClick={() => decide(true)}>Approve</button><button class="btn danger" onClick={() => decide(false)}>Decline</button></div>
      )}
    </div>
  );
}

// ---- the composer --------------------------------------------------------

const BUILTINS: any[] = ['clear', 'compact', 'cost', 'review', 'init', 'memory', 'model', 'mcp', 'permissions', 'resume', 'config', 'status', 'help', 'agents', 'hooks', 'login', 'doctor']
  .map((n) => ({ name: n, description: '', source: 'built-in', interactive: ['memory', 'model', 'mcp', 'permissions', 'resume', 'config', 'status', 'help', 'agents', 'hooks', 'login', 'doctor'].includes(n) }));

function slashMatches(q: string, cmds: any[]) {
  const s = q.toLowerCase();
  if (!s) return cmds.slice().sort((a, b) => a.name.localeCompare(b.name));
  const tier = (c: any) => {
    const n = c.name.toLowerCase();
    if (n.startsWith(s)) return 0;
    if (n.includes(':') && (n.split(':').pop() || '').startsWith(s)) return 1;
    if (n.includes(s)) return 2;
    if (s.length >= 3 && (c.description || '').toLowerCase().includes(s)) return 3;
    return -1;
  };
  return cmds.map((c) => [c, tier(c)] as [any, number]).filter(([, t]) => t >= 0)
    .sort((a, b) => a[1] - b[1] || a[0].name.length - b[0].name.length || a[0].name.localeCompare(b[0].name)).map(([c]) => c);
}

function Composer({ w, blocked, onTerminal }: any) {
  const [text, setText] = useState('');
  const [focus, setFocus] = useState(false);
  const [busy, setBusy] = useState(false);
  const [cmds, setCmds] = useState<any[]>(BUILTINS);
  const [pick, setPick] = useState(0);
  const [st, setSt] = useState<{ model?: string; mode?: string }>({});
  const [pop, setPop] = useState<'' | 'model' | 'mode'>('');
  const [switching, setSwitching] = useState(false);
  const ta = useRef<HTMLTextAreaElement>(null);
  const disabled = blocked || !!w.offline || w.status === 'ended' || w.status === 'queued';
  const placeholder = blocked ? 'Waiting for your answer above' : w.offline ? `${w.node} is offline`
    : w.status === 'ended' ? 'The agent ended. Resume it from the ⋯ menu.' : w.status === 'queued' ? 'Queued: start it first'
      : 'Ask anything. Paste or drop a screenshot to attach it.';

  const loadState = () => api(wpath(w.id) + '/mode').then((s: any) => setSt(s || {})).catch(() => {});
  useEffect(() => { api(wpath(w.id) + '/commands').then((c: any) => setCmds(Array.isArray(c) && c.length ? c : BUILTINS)).catch(() => setCmds(BUILTINS)); }, [w.id]);
  useEffect(() => { if (!w.offline) loadState(); }, [w.id, w.status]);

  const q = /^\/([^\s]*)$/.exec(text)?.[1];
  const matches = q !== undefined ? slashMatches(q, cmds).slice(0, 40) : [];
  useEffect(() => setPick(0), [q]);

  const grow = () => { const el = ta.current; if (el) { el.style.height = 'auto'; el.style.height = Math.min(180, el.scrollHeight) + 'px'; } };
  const send = async () => {
    const t = text.trim();
    if (!t || disabled) return;
    setBusy(true);
    try {
      await api(wpath(w.id) + '/send', { method: 'POST', body: { text: t, enter: true } });
      setText(''); setTimeout(grow);
      const name = /^\/([^\s]+)/.exec(t)?.[1];
      if (name && cmds.find((c) => c.name === name)?.interactive) onTerminal();
    } catch (e) { fail(e); }
    setBusy(false);
  };
  const upload = async (files: File[]) => {
    const imgs = files.filter((f) => f.type.startsWith('image/') || f.type === 'application/pdf');
    if (!imgs.length || disabled) return;
    setBusy(true);
    for (const [i, f] of imgs.entries()) {
      const name = f.name && f.name !== 'image.png' ? f.name : `pasted-${i + 1}.${f.type.split('/')[1] || 'png'}`;
      try {
        const a = await api(wpath(w.id) + '/attachments?name=' + enc(name), { method: 'POST', raw: f });
        const path = !w.node && w.folder ? w.folder.replace(/\/$/, '') + '/' + a.path : a.path;
        setText((t) => t + (t && !/\s$/.test(t) ? ' ' : '') + path + ' ');
      } catch (e) { fail(e); }
    }
    setBusy(false);
  };
  const setModel = async (alias: string) => {
    setPop('');
    try { await api(wpath(w.id) + '/send', { method: 'POST', body: { text: '/model ' + alias, enter: true } }); setTimeout(loadState, 1500); } catch (e) { fail(e); }
  };
  // Shift+Tab steps through Claude's modes: press once at a time and read
  // the screen after each press, until it shows the mode asked for.
  const setMode = async (target: string) => {
    setPop('');
    if (switching) return;
    setSwitching(true);
    try {
      const read = async () => ((await api(wpath(w.id) + '/mode')) || {}).mode || '';
      const start = await read();
      if (!start) throw new Error("Claude's mode can't be read while a dialog is up. Answer it first.");
      let now = start; let presses = 0;
      while (now !== target) {
        if (presses === 6 || (presses > 0 && now === start)) throw new Error(`Claude didn't offer ${modeLabel(target).toLowerCase()} mode.`);
        await api(wpath(w.id) + '/keys', { method: 'POST', body: { keys: ['BTab'] } });
        presses++;
        const from = now;
        for (let i = 0; i < 8; i++) { await new Promise((r) => setTimeout(r, 150)); now = await read(); if (now && now !== from) break; }
      }
    } catch (e) { fail(e); }
    setSwitching(false);
    loadState();
  };
  const choose = (c: any) => { setText('/' + c.name + ' '); setTimeout(() => ta.current?.focus()); };
  const statusLine = w.offline ? 'Offline' : working(w) ? 'Claude is working' : w.status === 'needs_input' ? 'Claude is waiting on you'
    : w.status === 'ended' ? 'Agent ended' : w.status === 'queued' ? 'Queued' : 'Claude is ready';
  const statusColor = w.offline || w.status === 'ended' ? 'var(--faint)' : working(w) ? 'var(--primary)' : w.status === 'needs_input' ? 'var(--warning)' : 'var(--success)';

  return (
    <div class={'surface composer' + (focus ? ' focus' : '')} style={disabled ? 'opacity:.7' : ''}
      onDragOver={(e: any) => e.preventDefault()} onDrop={(e: any) => { e.preventDefault(); upload([...(e.dataTransfer?.files || [])]); }}>
      {matches.length > 0 && (
        <div class="pop slash" role="listbox" aria-label="Commands">
          {matches.map((c, i) => (
            <button key={c.name} class={i === pick ? 'on' : ''} role="option" aria-selected={i === pick} onMouseDown={(e: any) => { e.preventDefault(); choose(c); }}>
              <span class="name">/{c.name}</span><span class="desc">{c.description}</span>
              {c.interactive && <span class="term">▣ terminal</span>}<span class="src">{c.source}</span>
            </button>
          ))}
        </div>
      )}
      <label for="composer" class="sr">Message to the agent</label>
      <textarea id="composer" ref={ta} rows={2} value={text} placeholder={placeholder} disabled={disabled}
        onFocus={() => setFocus(true)} onBlur={() => setFocus(false)}
        onInput={(e: any) => { setText(e.target.value); grow(); }}
        onPaste={(e: any) => { const f = [...(e.clipboardData?.files || [])]; if (f.length) { e.preventDefault(); upload(f as File[]); } }}
        onKeyDown={(e: any) => {
          if (matches.length) {
            if (e.key === 'ArrowDown') { e.preventDefault(); setPick((pick + 1) % matches.length); return; }
            if (e.key === 'ArrowUp') { e.preventDefault(); setPick((pick - 1 + matches.length) % matches.length); return; }
            if (e.key === 'Tab' || (e.key === 'Enter' && !e.shiftKey && text.trim() !== '/' + matches[pick].name)) { e.preventDefault(); choose(matches[pick]); return; }
            if (e.key === 'Escape') { e.preventDefault(); setText(text + ' '); return; }
          }
          if (e.key === 'Enter' && !e.shiftKey && !e.altKey && !isPhone()) { e.preventDefault(); send(); }
        }} />
      <div class="bar">
        <label class="icon" title="Attach an image (or paste or drop one)" style={disabled ? 'opacity:.5' : ''}>⌁
          <input type="file" accept="image/*,application/pdf" multiple class="sr" disabled={disabled} onChange={(e: any) => { upload([...e.target.files]); e.target.value = ''; }} /></label>
        <span style="position:relative">
          <button class="chip" disabled={!!w.offline} onClick={() => setPop(pop === 'model' ? '' : 'model')} aria-haspopup="menu">◇ {modelName(st.model)} ▾</button>
          {pop === 'model' && <div class="pop" style="bottom:calc(100% + 6px);left:0;min-width:160px">{MODELS.map(([a, l]) => <button key={a} onClick={() => setModel(a)}>{l}</button>)}</div>}
        </span>
        <span style="position:relative">
          <button class="chip" disabled={!!w.offline || switching} onClick={() => setPop(pop === 'mode' ? '' : 'mode')} aria-haspopup="menu">
            {switching ? <span class="spin" /> : '»'} {modeLabel(st.mode)} ▾</button>
          {pop === 'mode' && <div class="pop" style="bottom:calc(100% + 6px);left:0;min-width:170px">{MODES.map(([m, l]) => <button key={m} class={st.mode === m ? 'on' : ''} onClick={() => setMode(m)}>{l}</button>)}</div>}
        </span>
        {busy && <span class="spin" />}
        <span class="grow" />
        <span class="agent-st"><span class="dot" style={`background:${statusColor}`} />{statusLine}</span>
        <button class="send" onClick={send} disabled={disabled || busy || !text.trim()} aria-label="Send">↑</button>
      </div>
    </div>
  );
}

// ---- the terminal --------------------------------------------------------

const CHAR_W = 0.602, LINE_H = 1.2, FIT_FONT = 13;
const cssVar = (n: string) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();

function AgentTerm({ w, onResume }: { w: Work; onResume: () => void }) {
  const box = useRef<HTMLDivElement>(null);
  const [state, setState] = useState<'connecting' | 'live' | 'gone'>('connecting');
  // Fitting is on by default on a phone, where the pane's own width can't be read.
  const [fit, setFit] = useState(ls.get('fit') ? ls.get('fit') === '1' : isPhone());
  const ws = useRef<WebSocket | null>(null);
  const term = useRef<any>(null);
  const size = useRef({ cols: 0, rows: 0 });
  const live = hasAgent(w);

  const sendFit = useCallback(() => {
    const el = box.current; const s = ws.current;
    if (!el || !s || s.readyState !== 1) return;
    if (!fit) { s.send(JSON.stringify({ t: 'unfit' })); return; }
    const cols = Math.floor((el.clientWidth - 8) / (FIT_FONT * CHAR_W));
    const rows = Math.floor((el.clientHeight - 8) / (FIT_FONT * LINE_H));
    s.send(JSON.stringify({ t: 'fit', cols, rows }));
  }, [fit]);

  const scale = () => {
    const el = box.current; const t = term.current;
    if (!el || !t || !size.current.cols) return;
    const fs = Math.max(6, Math.min(15, Math.floor(Math.min(
      (el.clientWidth - 8) / (size.current.cols * CHAR_W),
      (el.clientHeight - 8) / (size.current.rows * LINE_H)) * 10) / 10));
    if (t.options.fontSize !== fs) t.options.fontSize = fs;
  };

  useEffect(() => {
    if (!live || !box.current) return;
    const t = new Terminal({
      fontSize: FIT_FONT, fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace', scrollback: 0,
      theme: { background: cssVar('--card') || '#111113', foreground: cssVar('--text') || '#f4f4f5', cursor: cssVar('--text') || '#f4f4f5' },
      cursorBlink: false, allowTransparency: false,
    });
    term.current = t;
    t.open(box.current);
    t.onData((d: string) => ws.current?.readyState === 1 && ws.current.send(JSON.stringify({ t: 'input', data: d })));
    let stop = false; let timer: any; let tries = 0;
    const connect = () => {
      setState('connecting');
      const s = new WebSocket(wsURL(wpath(w.id) + '/screen'));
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
  }, [w.id, live]);

  useEffect(() => { sendFit(); }, [fit]);

  return (
    <Fragment>
      {live && <div class="term-tools">
        <span class="small muted grow">The agent's own terminal. Type straight into it.</span>
        <button class="chip" aria-pressed={fit} onClick={() => { ls.set('fit', fit ? '0' : '1'); setFit(!fit); }}
          title="Resize the agent's window to this screen while it is open here">{fit ? 'Fitted' : 'Fit'}</button>
      </div>}
      <div class="surface term-card">
        {live ? <div ref={box} class="box" aria-label="Agent terminal" /> : null}
        {(!live || state === 'gone') && (
          <div class="term-empty">
            {w.status === 'queued' && <Fragment><p>Queued. Its agent starts when you start it.</p><button class="btn primary" onClick={() => api(wpath(w.id) + '/start', { method: 'POST' }).catch(fail)}>Start</button></Fragment>}
            {w.status === 'ended' && <Fragment><p>The agent has ended.</p><button class="btn primary" onClick={onResume}>Resume</button></Fragment>}
            {w.status === 'completed' && <p>Completed {when(w.completed)}.</p>}
            {live && state === 'gone' && <p>The agent's terminal isn't reachable right now. Retrying…</p>}
          </div>
        )}
      </div>
    </Fragment>
  );
}

const QUICK: [string, string][] = [['Esc', 'Escape'], ['Ctrl-C', 'C-c'], ['↑', 'Up'], ['↓', 'Down'], ['Tab', 'Tab'], ['⇧Tab', 'BTab'], ['Enter', 'Enter'], ['1', '1'], ['2', '2'], ['3', '3'], ['y', 'y'], ['n', 'n']];

function InputBar({ w }: { w: Work }) {
  const [text, setText] = useState('');
  const send = async () => {
    if (!text.trim()) return;
    try { await api(wpath(w.id) + '/send', { method: 'POST', body: { text, enter: true } }); setText(''); } catch (e) { fail(e); }
  };
  const key = (k: string) => api(wpath(w.id) + '/keys', { method: 'POST', body: { keys: [k] } }).catch(fail);
  return (
    <div class="inputbar">
      <div class="row" style="flex-wrap:nowrap;align-items:flex-end">
        <label for="say" class="sr">Message to the agent</label>
        <textarea id="say" class="field grow" rows={1} placeholder="Type into the terminal" value={text}
          onInput={(e: any) => { setText(e.target.value); e.target.style.height = 'auto'; e.target.style.height = e.target.scrollHeight + 'px'; }}
          onKeyDown={(e: any) => { if (e.key === 'Enter' && !e.shiftKey && !isPhone()) { e.preventDefault(); send(); } }} />
        <button class="btn primary" onClick={send} disabled={!text.trim()}>Send</button>
      </div>
      <div class="keys" role="toolbar" aria-label="Keys">
        {QUICK.map(([l, k]) => <button key={k} onClick={() => key(k)} aria-label={'Send ' + l}>{l}</button>)}
      </div>
    </div>
  );
}

// ---- the header ----------------------------------------------------------

function Header({ w, term, setTerm, details, setDetails, onBack, onMenu, onShip, onMore }: any) {
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(w.summary);
  useEffect(() => { setEditing(false); setDraft(w.summary); }, [w.id, w.summary]);
  const save = async () => {
    try { await api(wpath(w.id), { method: 'PATCH', body: { summary: draft.trim() } }); setEditing(false); } catch (e) { fail(e); }
  };
  const first = (w.repos || [])[0];
  const canEdit = !w.offline && w.status !== 'completed';
  return (
    <header class="head">
      <button class="icon back phone" onClick={onBack} aria-label="Back to works">‹</button>
      <button class="icon back menu-btn" onClick={onMenu} aria-label="Show works">☰</button>
      <div class="crumb">
        {first && <Fragment><Badge name={first.name} /><span class="repo">{repoLine(w)}</span><span class="faint slash-sep">/</span></Fragment>}
        {editing ? (
          <input value={draft} autoFocus onInput={(e: any) => setDraft(e.target.value)} onBlur={() => setEditing(false)}
            onKeyDown={(e: any) => { if (e.key === 'Enter') save(); if (e.key === 'Escape') setEditing(false); }} aria-label="Summary" />
        ) : (
          <span class="sum" title={canEdit ? 'Double-click to edit' : ''} onDblClick={() => canEdit && setEditing(true)}>{w.summary || w.id}</span>
        )}
        {w.node && <span class="pill-node">▣ {w.node}</span>}
      </div>
      {!w.node && (w.repos || []).length > 0 && w.status !== 'completed' && (
        <button class="btn quiet" onClick={onShip} title="Commit, push and open a PR, after your OK">⇡ <span class="ship-label">Commit &amp; PR</span></button>
      )}
      <span class="seg" role="group" aria-label="View">
        <button class={'icon' + (!term ? ' on' : '')} onClick={() => setTerm(false)} title="Chat" aria-pressed={!term}>◱</button>
        <button class={'icon' + (term ? ' on' : '')} onClick={() => setTerm(true)} title="Terminal" aria-pressed={term}>▣</button>
      </span>
      <button class={'icon' + (details ? ' on' : '')} onClick={() => setDetails(!details)} title="Details" aria-pressed={details}>◨</button>
      <button class="icon" onClick={(e: any) => { const r = e.currentTarget.getBoundingClientRect(); onMore(r.right - 200, r.bottom + 4); }} title="More" aria-label="More">⋯</button>
    </header>
  );
}

// ---- details -------------------------------------------------------------

function glyph(p: any): [string, string] {
  const s = (p.state || '').toUpperCase();
  if (s === 'MERGED') return ['◆', 'c-merged'];
  if (s === 'CLOSED') return ['✕', 'c-faint'];
  if (p.draft) return ['◌', 'c-faint'];
  switch (p.ci) {
    case 'passing': return ['✓', 'c-success'];
    case 'failing': return ['✕', 'c-danger'];
    case 'pending': return ['●', 'c-warning'];
  }
  return ['·', 'c-faint'];
}

function Group({ title, children }: any) {
  return <div class="group"><h4>{title}</h4><div class="surface">{children}</div></div>;
}

function Details({ w, works, diff, onPick, onLink, onDiff }: any) {
  const id = w.id;
  const ro = !!w.offline;
  const done = w.status === 'completed' || ro;
  const prsByRepo = useMemo(() => {
    const m = new Map<string, any[]>();
    for (const p of allPRs(w)) { const k = p.repo || 'linked'; m.set(k, [...(m.get(k) || []), p]); }
    return [...m.entries()];
  }, [w]);
  const parent = w.parent_id ? works.find((x: Work) => x.id === w.parent_id) : null;
  const children = works.filter((x: Work) => x.parent_id === w.id);
  const changed = (name: string) => diff?.repos?.find((r: any) => r.repo === name);
  return (
    <aside class="details" aria-label="Work details">
      {(w.tickets || []).length > 0 && <Group title="Tickets">
        {w.tickets.map((t: any) => (
          <div key={t.key}>
            <div class="line"><span class="faint">▭</span><a class="t" href={t.url} target="_blank" rel="noopener" style="font-weight:600;color:var(--text)">{t.key}</a>{t.status && <span class="tag">{t.status}</span>}</div>
            {t.title && <div class="small muted" style="padding-left:19px">{t.title}</div>}
          </div>
        ))}
      </Group>}
      <Group title="Repos">
        {(w.repos || []).length === 0 && <span class="faint">None yet</span>}
        {(w.repos || []).map((r: any) => {
          const d = changed(r.name);
          return (
            <div key={r.name}>
              <div class="line"><Badge name={r.name} /><span class="t" style="font-weight:500">{r.name}</span></div>
              {r.branch && <div class="line small muted" style="padding-left:23px"><span>⑂</span><span class="t mono">{r.branch}</span></div>}
              {d && (d.added || d.removed || d.uncommitted) ? (
                <button class="line small" style="padding-left:23px;border:0;background:none;cursor:pointer;color:inherit" onClick={onDiff}>
                  <span class="plus">+{d.added}</span><span class="minus">−{d.removed}</span>
                  {d.uncommitted > 0 && <span class="c-warning">{d.uncommitted} uncommitted</span>}
                  {d.unpushed > 0 && <span class="c-warning">{d.unpushed} unpushed</span>}
                </button>
              ) : null}
            </div>
          );
        })}
      </Group>
      {prsByRepo.length > 0 && <Group title="Pull requests">
        {prsByRepo.map(([repo, prs]) => (
          <div key={repo} style="display:flex;flex-direction:column;gap:7px">
            <div class="small faint">{repo}</div>
            {prs.map((p) => { const [g, c] = glyph(p); return (
              <div class="line" key={p.url}><span class={c} style="width:12px">{g}</span>
                <a href={p.url} target="_blank" rel="noopener" style="font-weight:500;color:var(--text)">#{p.number}</a>
                <span class="t" style="color:var(--text2)">{p.title}</span></div>
            ); })}
          </div>
        ))}
      </Group>}
      <Group title="Docs">
        {(w.links || []).length === 0 && (w.attachments || []).length === 0 && <span class="faint">None yet</span>}
        {(w.links || []).map((l: any) => (
          <div class="line" key={l.n}>
            <span class="faint" style="width:12px">↗</span>
            <a class="t grow" href={l.url} target="_blank" rel="noopener" style="color:var(--text)">{l.title || l.url}</a>
            {!done && <button class="icon" style="width:20px;height:20px" aria-label={'Remove ' + (l.title || l.url)} onClick={() => api(wpath(id) + '/links/' + l.n, { method: 'DELETE' }).catch(fail)}>×</button>}
          </div>
        ))}
        {!ro && (w.attachments || []).length > 0 && <div class="thumbs">{w.attachments.map((a: any) => (
          <a key={a.n} href={wpath(id) + '/attachments/' + a.n} target="_blank" rel="noopener" title={a.name}>
            <img src={wpath(id) + '/attachments/' + a.n} alt={a.name} loading="lazy" /></a>
        ))}</div>}
        {!done && <button class="line" style="border:0;background:none;cursor:pointer;color:var(--muted);padding:0" onClick={onLink}><span style="width:12px">+</span>Add link</button>}
      </Group>
      <Group title="Run on"><div class="line"><span class={w.node ? 'c-node' : 'faint'}>▣</span>{w.node || 'This machine'}{ro && <span class="tag">offline</span>}</div></Group>
      {(parent || children.length > 0 || w.parent_id) && <Group title="Related">
        {w.parent_id && <div class="line small">From: {parent ? <a href="#" onClick={(e: any) => { e.preventDefault(); onPick(parent.id); }}>{parent.summary}</a> : <span class="muted">{w.parent_id}</span>}</div>}
        {children.map((c: Work) => <div class="line small" key={c.id}>Led to: <a href="#" onClick={(e: any) => { e.preventDefault(); onPick(c.id); }}>{c.summary}</a></div>)}
      </Group>}
      {w.error && <div class="small c-danger">{w.error}</div>}
      <p class="small faint" style="margin:0 4px">Started {when(w.created)}{w.completed ? ' · completed ' + when(w.completed) : ''}</p>
    </aside>
  );
}

// ---- sheets --------------------------------------------------------------

function Sheet({ title, onClose, wide, children }: any) {
  useEffect(() => {
    const k = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
    window.addEventListener('keydown', k);
    return () => window.removeEventListener('keydown', k);
  }, []);
  return (
    <div class="backdrop" onClick={(e: any) => e.target === e.currentTarget && onClose()}>
      <div class={'sheet' + (wide ? ' wide' : '')} role="dialog" aria-modal="true" aria-label={title}>{children}</div>
    </div>
  );
}

function DiffSheet({ w, onClose }: any) {
  const [d, setD] = useState<any>(null);
  const [sel, setSel] = useState<[number, number]>([0, 0]);
  const load = () => api(wpath(w.id) + '/diff').then(setD).catch((e) => { fail(e); setD({ repos: [] }); });
  useEffect(() => { load(); }, [w.id]);
  const repos = d?.repos || [];
  const files = repos.reduce((n: number, r: any) => n + (r.files || []).length, 0);
  const add = repos.reduce((n: number, r: any) => n + (r.added || 0), 0), del = repos.reduce((n: number, r: any) => n + (r.removed || 0), 0);
  const f = repos[sel[0]]?.files?.[sel[1]];
  const stColor = (s: string) => (s === 'added' || s === 'A' || s === 'untracked' ? 'c-success' : s === 'deleted' || s === 'D' ? 'c-danger' : 'c-warning');
  const stLetter = (s: string) => (s ? s[0].toUpperCase() : 'M');
  return (
    <Sheet title="Changes" onClose={onClose} wide>
      <div class="diff-head">
        <h2>Changes</h2>
        {d && <span class="muted">{files} file{files === 1 ? '' : 's'}</span>}<span class="plus">+{add}</span><span class="minus">−{del}</span>
        <span class="grow" />
        <button class="icon" onClick={load} title="Reload">↻</button>
        <button class="btn" onClick={onClose}>Done</button>
      </div>
      {!d ? <div class="empty"><span class="spin" />Reading the changes…</div> : files === 0 ? (
        <div class="empty"><b>No changes</b>{repos.find((r: any) => r.error)?.error || 'This work hasn\'t changed any files yet.'}</div>
      ) : (
        <div class="diff-body">
          <div class="diff-files">
            {repos.map((r: any, ri: number) => (
              <div key={r.repo}>
                <div class="diff-repo">
                  <div class="line"><Badge name={r.repo} /><b>{r.repo}</b><span class="grow" /><span class="plus">+{r.added}</span><span class="minus">−{r.removed}</span></div>
                  <div class="small muted">{r.branch} → {r.base}</div>
                  {(r.uncommitted > 0 || r.unpushed > 0) && <div class="small c-warning">{[r.uncommitted ? r.uncommitted + ' uncommitted' : '', r.unpushed ? r.unpushed + ' unpushed' : ''].filter(Boolean).join(' · ')}</div>}
                </div>
                {(r.files || []).map((x: any, fi: number) => {
                  const parts = x.path.split('/');
                  return (
                    <button key={x.path} class={'diff-file' + (sel[0] === ri && sel[1] === fi ? ' on' : '')} onClick={() => setSel([ri, fi])}>
                      <span class={'st-l ' + stColor(x.status)}>{stLetter(x.status)}</span>
                      <span class="p"><div>{parts[parts.length - 1]}</div><div class="small muted">{parts.slice(0, -1).join('/')}</div></span>
                      <span class="small"><span class="plus">+{x.added}</span> <span class="minus">−{x.removed}</span></span>
                    </button>
                  );
                })}
              </div>
            ))}
          </div>
          <div class="diff-main">
            {f && <Fragment>
              <div class="diff-path"><span>{f.path}</span><span><span class="plus">+{f.added}</span> <span class="minus">−{f.removed}</span></span></div>
              {f.binary && <div class="empty">A binary file.</div>}
              {(f.hunks || []).map((hk: any, hi: number) => {
                let o = hk.old_start, n = hk.new_start;
                return (
                  <div key={hi}>
                    <div class="hunk-h">{hk.header}</div>
                    {(hk.lines || []).map((l: string, li: number) => {
                      const s = l[0]; const body = l.slice(1);
                      const cls = s === '+' ? 'add' : s === '-' ? 'del' : '';
                      const on = s === '+' ? '' : String(o++), nn = s === '-' ? '' : String(n++);
                      return <div key={li} class={'dl ' + cls}><span class="n">{on}</span><span class="n">{nn}</span><span class="s">{s === ' ' ? '' : s}</span><span>{body}</span></div>;
                    })}
                  </div>
                );
              })}
              {f.truncated && <div class="empty small">Cut short: the rest is in git.</div>}
            </Fragment>}
          </div>
        </div>
      )}
    </Sheet>
  );
}

function ShipSheet({ w, onClose }: any) {
  const repos = (w.repos || []).filter((r: any) => r.worktree || r.branch);
  const [repo, setRepo] = useState(repos[0]?.name || '');
  const [d, setD] = useState<any>(null);
  const key = (w.tickets || [])[0]?.key;
  const [title, setTitle] = useState(key && !w.summary.includes(key) ? `${key} ${w.summary}` : w.summary);
  const [commit, setCommit] = useState(w.summary);
  const [body, setBody] = useState('');
  const [draft, setDraft] = useState(false);
  useEffect(() => { api(wpath(w.id) + '/diff').then(setD).catch(() => setD({ repos: [] })); }, [w.id]);
  const rd = d?.repos?.find((r: any) => r.repo === repo);
  const unc = rd?.uncommitted || 0;
  const go = () => {
    onClose();
    showToast('Waiting for your OK on the approval card');
    api(wpath(w.id) + '/prs', { method: 'POST', body: { repo, title: title.trim(), body, draft, commit: unc ? commit.trim() : undefined } })
      .then((r: any) => showToast('Opened ' + (r?.url || 'the PR')))
      .catch(fail);
  };
  return (
    <Sheet title="Commit & open a PR" onClose={onClose}>
      <h2>Commit &amp; open a PR</h2>
      {repos.length > 1 && <div class="row"><label class="lbl" for="sh-repo">Repo</label>
        <select id="sh-repo" class="field" style="width:auto" value={repo} onChange={(e: any) => setRepo(e.target.value)}>{repos.map((r: any) => <option key={r.name}>{r.name}</option>)}</select></div>}
      {repo && <div class="line"><Badge name={repo} /><b>{repo}</b><span class="muted mono">{repos.find((r: any) => r.name === repo)?.branch}</span><span class="grow" />
        {rd && <span class="small"><span class="plus">+{rd.added}</span> <span class="minus">−{rd.removed}</span> {unc > 0 && <span class="c-warning">{unc} uncommitted</span>}{rd.unpushed > 0 && <span class="c-warning"> · {rd.unpushed} unpushed</span>}</span>}</div>}
      <label class="lbl" for="sh-title">Title</label>
      <input id="sh-title" class="field" value={title} onInput={(e: any) => setTitle(e.target.value)} />
      {unc > 0 && <Fragment><label class="lbl" for="sh-commit">Commit message, for the {unc} uncommitted file{unc === 1 ? '' : 's'}</label>
        <input id="sh-commit" class="field" value={commit} onInput={(e: any) => setCommit(e.target.value)} /></Fragment>}
      <label class="lbl" for="sh-body">Description (optional)</label>
      <textarea id="sh-body" class="field" rows={4} value={body} onInput={(e: any) => setBody(e.target.value)} />
      <label class="row" style="font-size:14px"><input type="checkbox" checked={draft} onChange={(e: any) => setDraft(e.target.checked)} /> Open as a draft</label>
      <p class="small muted" style="margin:0">Lasagna asks for your OK on the work's approval card before it commits, pushes or opens anything. The card lists the files it will commit.</p>
      <div class="acts">
        <button class="btn" onClick={onClose}>Cancel</button>
        <button class="btn primary" disabled={!repo || !title.trim() || (unc > 0 && !commit.trim()) || !d} onClick={go}>Continue</button>
      </div>
    </Sheet>
  );
}

function NewWork({ nodes, onClose, onMade }: any) {
  const [summary, setSummary] = useState('');
  const [space, setSpace] = useState(ls.get('space'));
  const [files, setFiles] = useState<File[]>([]);
  const [over, setOver] = useState(false);
  const [busy, setBusy] = useState(false);
  const [node, setNode] = useState('');
  const add = (list: FileList | File[] | null) => {
    const imgs = [...(list || [])].filter((f) => f.type.startsWith('image/'));
    if (imgs.length) setFiles((cur) => [...cur, ...imgs]);
  };
  const urls = useMemo(() => files.map((f) => URL.createObjectURL(f)), [files]);
  useEffect(() => () => urls.forEach((u) => URL.revokeObjectURL(u)), [urls]);
  const keys = [...new Set((summary.match(/\b[A-Z][A-Z0-9]+-\d+\b/g) || []))];
  const make = async (e: Event) => {
    e.preventDefault();
    if (!summary.trim()) return;
    setBusy(true);
    try {
      ls.set('space', space.trim());
      // Made held so the images are there before the agent starts.
      const w = await api('/works', { method: 'POST', body: { summary: summary.trim(), jira_space: keys.length ? undefined : space.trim() || undefined, hold: true, node: node || undefined } });
      for (const [i, f] of files.entries()) {
        const name = f.name && f.name !== 'image.png' ? f.name : `pasted-${i + 1}.${(f.type.split('/')[1] || 'png')}`;
        await api(wpath(w.id) + '/attachments?name=' + enc(name), { method: 'POST', raw: f });
      }
      await api(wpath(w.id) + '/start', { method: 'POST' });
      onMade(w.id);
    } catch (err) { fail(err); setBusy(false); }
  };
  return (
    <Sheet title="New work" onClose={onClose}>
      <form onSubmit={make} onPaste={(e: any) => add(e.clipboardData?.files)} style="display:flex;flex-direction:column;gap:14px">
        <h2><Mark /> New work</h2>
        <label for="nw-sum" class="sr">What's the work?</label>
        <textarea id="nw-sum" class="field" rows={4} value={summary} placeholder="What's the work? Ticket keys like WEB-142 are linked." onInput={(e: any) => setSummary(e.target.value)} autoFocus
          onKeyDown={(e: any) => { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) make(e); }} />
        {keys.length > 0 ? <div class="row small muted">Links {keys.map((k) => <span key={k} class="tag" style="margin:0">▭ {k}</span>)}</div> : <Fragment>
          <label for="nw-space" class="sr">Jira space</label>
          <input id="nw-space" class="field" value={space} onInput={(e: any) => setSpace(e.target.value.toUpperCase())} placeholder="Jira space for a new ticket (optional)" autocapitalize="characters" />
        </Fragment>}
        {nodes.length > 0 && <div style="display:flex;flex-direction:column;gap:6px">
          <span class="lbl">Run on</span>
          <div class="chips">
            <button type="button" class={node === '' ? 'on' : ''} onClick={() => setNode('')}>This machine</button>
            {nodes.map((n: any) => <button type="button" key={n.id} class={node === n.name ? 'on' : ''} disabled={!n.connected} onClick={() => setNode(n.name)}>▣ {n.name}{n.connected ? '' : ' (offline)'}</button>)}
          </div>
        </div>}
        <div class={'drop' + (over ? ' over' : '')}
          onDragOver={(e: any) => { e.preventDefault(); setOver(true); }} onDragLeave={() => setOver(false)}
          onDrop={(e: any) => { e.preventDefault(); setOver(false); add(e.dataTransfer?.files); }}>
          ▧ Paste or drop screenshots, or <label style="color:var(--primary);cursor:pointer">pick files<input type="file" accept="image/*" multiple class="sr" onChange={(e: any) => { add(e.target.files); e.target.value = ''; }} /></label>
        </div>
        {files.length > 0 && (
          <div class="thumbs">{files.map((f, i) => (
            <div key={i} style="position:relative">
              <img src={urls[i]} alt={f.name} />
              <button type="button" class="icon" style="position:absolute;top:-8px;right:-8px;width:22px;height:22px;background:var(--raised)" aria-label={'Remove ' + f.name}
                onClick={() => setFiles(files.filter((_, j) => j !== i))}>×</button>
            </div>
          ))}</div>
        )}
        <div class="acts">
          <button type="button" class="btn" onClick={onClose}>Cancel</button>
          <button class="btn primary" type="submit" disabled={busy || !summary.trim()}>{busy ? 'Creating…' : 'Create'}</button>
        </div>
      </form>
    </Sheet>
  );
}

function AddLink({ w, onClose }: any) {
  const [url, setUrl] = useState('');
  const [title, setTitle] = useState('');
  const save = async (e: Event) => {
    e.preventDefault();
    try { await api(wpath(w.id) + '/links', { method: 'POST', body: { url: url.trim(), title: title.trim() || undefined } }); onClose(); } catch (err) { fail(err); }
  };
  return (
    <Sheet title="Add a link" onClose={onClose}>
      <form onSubmit={save} style="display:flex;flex-direction:column;gap:14px">
        <h2>Add a link</h2>
        <input class="field" type="url" value={url} placeholder="https://…" onInput={(e: any) => setUrl(e.target.value)} autoFocus required aria-label="URL" />
        <input class="field" value={title} placeholder="Title (optional)" onInput={(e: any) => setTitle(e.target.value)} aria-label="Title" />
        <div class="acts">
          <button type="button" class="btn" onClick={onClose}>Cancel</button>
          <button class="btn primary" type="submit" disabled={!url.trim()}>Add</button>
        </div>
      </form>
    </Sheet>
  );
}

function EditSummary({ w, onClose }: any) {
  const [s, setS] = useState(w.summary);
  const save = async (e: Event) => {
    e.preventDefault();
    try { await api(wpath(w.id), { method: 'PATCH', body: { summary: s.trim() } }); onClose(); } catch (err) { fail(err); }
  };
  return (
    <Sheet title="Edit summary" onClose={onClose}>
      <form onSubmit={save} style="display:flex;flex-direction:column;gap:14px">
        <h2>Edit summary</h2>
        <input class="field" value={s} onInput={(e: any) => setS(e.target.value)} autoFocus aria-label="Summary" />
        <div class="acts"><button type="button" class="btn" onClick={onClose}>Cancel</button><button class="btn primary" type="submit" disabled={!s.trim()}>Save</button></div>
      </form>
    </Sheet>
  );
}

// Completing asks first, says what goes, and is refused when a worktree
// holds work saved nowhere else, unless the user discards it.
function Complete({ w, onClose }: any) {
  const [unsaved, setUnsaved] = useState<any[] | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => { api(wpath(w.id) + '/unsaved').then((u: any) => setUnsaved(u || [])).catch(() => setUnsaved([])); }, [w.id]);
  const go = async (discard: boolean) => {
    setBusy(true);
    try { await api(wpath(w.id) + '/complete', { method: 'POST', body: discard ? { discard: true } : {} }); showToast('Completed'); onClose(); }
    catch (e: any) { if (e.status === 409 && e.json?.unsaved) setUnsaved(e.json.unsaved); else fail(e); }
    setBusy(false);
  };
  return (
    <Sheet title="Complete this work?" onClose={onClose}>
      <h2>Complete this work?</h2>
      <div style="color:var(--text2)">{w.summary}</div>
      <div class="surface" style="padding:12px;display:flex;flex-direction:column;gap:8px;font-size:13px;background:var(--canvas)">
        <span class="small muted">The agent stops, and these go:</span>
        {(w.repos || []).map((r: any) => <div class="line" key={r.name}><Badge name={r.name} /><span>{r.name} worktree</span>{r.branch && <span class="mono muted t">{r.branch}</span>}</div>)}
        <div class="line"><span class="faint" style="width:16px">▢</span>The work's folder and attachments</div>
      </div>
      <span class="small muted">Its summary, tickets, PRs and docs stay in History.</span>
      {unsaved && unsaved.length > 0 && (
        <div style="background:color-mix(in srgb, var(--warning) 9%, transparent);border-radius:12px;padding:12px;display:flex;flex-direction:column;gap:6px">
          <b class="c-warning" style="font-size:13px">Not completed: this holds work saved nowhere else</b>
          {unsaved.map((u: any, i: number) => <div key={i} class="small" style="color:var(--text2)">{u.repo} ({u.branch}): {u.reason}</div>)}
          <span class="small c-danger">Discarding throws this work away for good.</span>
        </div>
      )}
      <div class="acts">
        <button class="btn" onClick={onClose}>Cancel</button>
        {unsaved && unsaved.length > 0 ? <button class="btn danger" disabled={busy} onClick={() => go(true)}>Discard and complete</button>
          : <button class="btn primary" disabled={busy || unsaved === null} onClick={() => go(false)}>Complete</button>}
      </div>
    </Sheet>
  );
}

function History({ onClose }: any) {
  const [list, setList] = useState<Work[] | null>(null);
  useEffect(() => { api('/works?status=completed').then((l: any) => setList((l || []).sort((a: Work, b: Work) => (b.completed || 0) - (a.completed || 0)))).catch(fail); }, []);
  const link = (w: Work) => allPRs(w)[0]?.url || (w.tickets || []).find((t: any) => t.url)?.url;
  return (
    <Sheet title="Completed" onClose={onClose}>
      <h2>Completed {list && <span class="faint" style="font-weight:400;font-size:14px">{list.length}</span>}<span class="grow" /><button class="btn" onClick={onClose}>Done</button></h2>
      {!list && <div class="empty"><span class="spin" /></div>}
      {list && list.length === 0 && <div class="empty"><b>Nothing completed yet</b>Completed works show here with their tickets and PRs.</div>}
      <div style="display:flex;flex-direction:column;gap:2px">{list?.map((w) => (
        <a key={w.id} class="row-w" href={link(w) || undefined} target="_blank" rel="noopener" style="text-decoration:none">
          <div class="l1">{(w.repos || [])[0] && <Badge name={w.repos[0].name} />}<span class="grow" /><span class="faint">{when(w.completed)}</span></div>
          <div class="l2">{w.summary}</div>
          <div class="l3"><span>{[(w.tickets || [])[0]?.key, ...allPRs(w).slice(0, 3).map((p) => '#' + p.number)].filter(Boolean).join('  ·  ')}</span></div>
        </a>
      ))}</div>
    </Sheet>
  );
}

// ---- the app ---------------------------------------------------------------

function useViewport() {
  useEffect(() => {
    const vv = window.visualViewport;
    if (!vv) return;
    const on = () => { document.documentElement.style.setProperty('--vvh', vv.height + 'px'); window.scrollTo(0, 0); };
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
  const { works, live, chats, prompts, activity, loadChat, loadOlder, loadPrompt } = useLive(true);
  const [sel, setSel] = useState(new URLSearchParams(location.hash.slice(1)).get('w') || '');
  const [screen, setScreen] = useState<'list' | 'work'>(sel ? 'work' : 'list');
  const [term, setTerm] = useState(false);
  const [details, setDetails] = useState(isWide());
  const [drawer, setDrawer] = useState(false);
  const [sheet, setSheet] = useState<any>(null);
  const [menu, setMenu] = useState<any>(null);
  const [nodes, setNodes] = useState<any[]>([]);
  const [diff, setDiff] = useState<any>(null);
  useViewport();

  useEffect(() => { api('/nodes').then((n: any) => setNodes(n || [])).catch(() => {}); }, [live]);
  useEffect(() => { history.replaceState(null, '', sel ? '#w=' + enc(sel) : location.pathname); }, [sel]);
  useEffect(() => {
    const on = () => { const id = new URLSearchParams(location.hash.slice(1)).get('w'); if (id) pick(id); };
    window.addEventListener('hashchange', on);
    return () => window.removeEventListener('hashchange', on);
  }, []);
  useEffect(() => { if (!sel && works.length && !isPhone()) setSel(order(works)[0].id); }, [works.length]);

  const w = works.find((x) => x.id === sel) || null;
  const waiting = works.filter((x) => waits(x) && !x.offline).length;
  useEffect(() => { document.title = waiting ? `(${waiting}) Lasagna` : 'Lasagna'; }, [waiting]);

  // A work's chat, dialog and changes load when it is opened; events keep
  // them live after that.
  useEffect(() => {
    if (!w || w.offline) return;
    if (!chats[w.id]) loadChat(w.id);
    loadPrompt(w.id);
  }, [w?.id, w?.offline]);
  useEffect(() => {
    if (!w || w.offline || !(w.repos || []).length) { setDiff(null); return; }
    api(wpath(w.id) + '/diff').then(setDiff).catch(() => setDiff(null));
  }, [w?.id, w?.status]);

  const pick = (id: string) => { setSel(id); setDrawer(false); setScreen('work'); setTerm(false); if (!isWide()) setDetails(false); };
  const resume = () => w && api(wpath(w.id) + '/resume', { method: 'POST' }).catch(fail);
  const pin = (x: Work) => api(wpath(x.id), { method: 'PATCH', body: { pinned: !x.pinned } }).catch(fail);
  const workMenu = (x: Work, mx: number, my: number) => setMenu({
    x: mx, y: my, items: [
      { label: x.pinned ? 'Unpin' : 'Pin to top', run: () => pin(x), disabled: !!x.offline },
      { label: 'Edit summary…', run: () => setSheet({ kind: 'edit', w: x }), disabled: !!x.offline || x.status === 'completed' },
      { label: 'Add link…', run: () => setSheet({ kind: 'link', w: x }), disabled: !!x.offline },
      { label: 'Show terminal', run: () => { pick(x.id); setTerm(true); }, disabled: !!x.offline },
      ...(x.status === 'ended' ? [{ label: 'Resume agent', run: () => api(wpath(x.id) + '/resume', { method: 'POST' }).catch(fail) }] : []),
      '-',
      { label: 'Complete…', danger: true, run: () => setSheet({ kind: 'complete', w: x }), disabled: !!x.offline },
    ],
  });

  const ro = !!w?.offline;
  const prompt = w ? prompts[w.id] : null;

  return (
    <div class={`app screen-${screen}` + (drawer ? ' drawer' : '') + (details && w ? '' : ' no-details')}>
      <Sidebar works={works} sel={sel} live={live} activity={activity} nodes={nodes} onPick={pick} onMenu={workMenu}
        onNew={() => setSheet({ kind: 'new' })} onHistory={() => setSheet({ kind: 'history' })} onLogout={onLogout} />
      <div class="scrim" onClick={() => setDrawer(false)} />
      <main class="center">
        {w ? (
          <Fragment>
            <Header w={w} term={term} setTerm={setTerm} details={details} setDetails={setDetails}
              onBack={() => setScreen('list')} onMenu={() => setDrawer(true)} onShip={() => setSheet({ kind: 'ship', w })}
              onMore={(x: number, y: number) => workMenu(w, x, y)} />
            {ro ? (
              <div class="empty" style="flex:1;justify-content:center"><b>{w.node} is offline</b>Its works come back, live, when it reconnects.</div>
            ) : term ? (
              <Fragment>
                <AgentTerm key={w.id} w={w} onResume={resume} />
                {hasAgent(w) && <InputBar w={w} />}
              </Fragment>
            ) : (
              <Fragment>
                <ChatView w={w} thread={chats[w.id]} onOlder={(c: string) => loadOlder(w.id, c)}
                  onDiff={() => setSheet({ kind: 'diff', w })} onTerminal={() => setTerm(true)} />
                <div class="foot">
                  {prompt && <PromptCard w={w} p={prompt} onTerminal={() => setTerm(true)} onReload={() => loadPrompt(w.id)} />}
                  {(w.approvals || []).map((a: any) => <ApprovalCard key={a.id} a={a} ro={ro} />)}
                  {w.status === 'queued' && <button class="btn primary" style="align-self:center" onClick={() => api(wpath(w.id) + '/start', { method: 'POST' }).catch(fail)}>Start this work</button>}
                  {w.status === 'ended' && <button class="btn" style="align-self:center" onClick={resume}>Resume the agent</button>}
                  <Composer w={w} blocked={!!prompt} onTerminal={() => setTerm(true)} />
                </div>
              </Fragment>
            )}
          </Fragment>
        ) : (
          <Fragment>
            <header class="head"><button class="icon back menu-btn" onClick={() => setDrawer(true)} aria-label="Show works">☰</button></header>
            <div class="empty" style="flex:1;justify-content:center"><b>No work open</b>Pick one on the left, or start one.
              <button class="btn primary" onClick={() => setSheet({ kind: 'new' })}>New work</button></div>
          </Fragment>
        )}
      </main>
      {w && details && <Details w={w} works={works} diff={diff} onPick={pick} onLink={() => setSheet({ kind: 'link', w })} onDiff={() => setSheet({ kind: 'diff', w })} />}
      {w && details && !isWide() && <div class="scrim" style="display:block;position:fixed;inset:0;z-index:21;background:rgba(0,0,0,.3)" onClick={() => setDetails(false)} />}
      {menu && <Menu x={menu.x} y={menu.y} items={menu.items} onClose={() => setMenu(null)} />}
      {sheet?.kind === 'new' && <NewWork nodes={nodes} onClose={() => setSheet(null)} onMade={(id: string) => { setSheet(null); pick(id); }} />}
      {sheet?.kind === 'link' && <AddLink w={sheet.w} onClose={() => setSheet(null)} />}
      {sheet?.kind === 'edit' && <EditSummary w={sheet.w} onClose={() => setSheet(null)} />}
      {sheet?.kind === 'complete' && <Complete w={sheet.w} onClose={() => setSheet(null)} />}
      {sheet?.kind === 'history' && <History onClose={() => setSheet(null)} />}
      {sheet?.kind === 'diff' && <DiffSheet w={sheet.w} onClose={() => setSheet(null)} />}
      {sheet?.kind === 'ship' && <ShipSheet w={sheet.w} onClose={() => setSheet(null)} />}
      <Toast />
    </div>
  );
}

render(<App />, document.getElementById('app')!);
