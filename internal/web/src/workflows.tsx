// Workflows: the user's rules, "when X happens to a work, do Y". The page
// lists them as sentences of dropdown pills, switches them on and off, makes
// new ones from a typed sentence (checked by the daemon before saving) or
// step by step, and deletes them. The chat shows each firing as a card.
import { h, Fragment } from 'preact';
import { useState, useEffect, useRef } from 'preact/hooks';
import { api, enc, wpath, fail, showToast, Sheet, Switch, HttpError } from './common';

type Rule = any;
type Catalog = any;

const blankRule = (): Rule => ({ name: '', on: true, trigger: { kind: '' }, scope: { kind: 'any' }, actions: [], once_per_pr: true, ask_first: false });

function agoText(unix: number) {
  const s = Math.floor(Date.now() / 1000 - unix);
  if (s < 60) return 'just now';
  if (s < 3600) return Math.floor(s / 60) + ' min ago';
  if (s < 86400) return Math.floor(s / 3600) + 'h ago';
  return Math.floor(s / 86400) + 'd ago';
}

// Groups a catalog list by its menu group, in order.
function groups(list: any[]): [string, any[]][] {
  const out: [string, any[]][] = [];
  for (const it of list || []) {
    const g = it.group || '';
    const last = out[out.length - 1];
    if (last && last[0] === g) last[1].push(it); else out.push([g, [it]]);
  }
  return out;
}

function Options({ list }: { list: any[] }) {
  return (
    <Fragment>
      {groups(list).map(([g, items]) => g
        ? <optgroup key={g} label={g.toUpperCase()}>{items.map((it) => <option key={it.id} value={it.id}>{it.label}</option>)}</optgroup>
        : items.map((it) => <option key={it.id} value={it.id}>{it.label}</option>))}
    </Fragment>
  );
}

// One action pill: its kind, and its value inline.
function ActionPill({ a, cat, onChange, onRemove }: any) {
  const item = (cat.actions || []).find((x: any) => x.id === a.kind);
  const set = (k: string, v: string) => onChange({ ...a, [k]: v });
  const field = (k: string, ph: string, wide = false) => (
    <input class={'wf-in' + (wide ? ' wide' : '')} value={a[k] || ''} placeholder={ph} onInput={(e: any) => set(k, e.target.value)} aria-label={ph} />
  );
  const pick = (k: string, list: string[], ph: string) => (
    <select class="wf-in" value={a[k] || ''} onChange={(e: any) => set(k, e.target.value)} aria-label={ph}>
      <option value="" disabled>{ph}</option>
      {list.map((x) => <option key={x} value={x}>{x}</option>)}
    </select>
  );
  return (
    <span class="wf-pill act">
      <select value={a.kind} onChange={(e: any) => onChange(e.target.value === 'review_helper' ? { kind: e.target.value, outcome: 'fix' } : { kind: e.target.value })} aria-label="Action"><Options list={cat.actions} /></select>
      {item?.value === 'text' && field('text', a.kind === 'notify' ? 'what to tell you' : 'what to tell the agent', true)}
      {item?.value === 'helper' && pick('helper', cat.helpers || [], cat.helpers?.length ? 'helper' : 'no helpers set up')}
      {a.kind === 'review_helper' && (
        <select class="wf-in" value={a.outcome || 'fix'} onChange={(e: any) => set('outcome', e.target.value)} aria-label="Then">
          {(cat.outcomes || [{ id: 'fix', label: 'fix findings' }, { id: 'report', label: 'report' }, { id: 'comment', label: 'comment on PR' }])
            .map((o: any) => <option key={o.id} value={o.id}>{o.label}</option>)}
        </select>
      )}
      {item?.value === 'teammate' && pick('teammate', cat.teammates || [], cat.teammates?.length ? 'teammate' : 'no teammates yet')}
      {a.kind === 'prereview' && (
        <select class="wf-in" value={a.outcome || 'report'} onChange={(e: any) => set('outcome', e.target.value)} aria-label="Then">
          <option value="report">report</option><option value="fix">fix findings</option>
        </select>
      )}
      {item?.value === 'reviewer' && field('reviewer', 'user or org/team')}
      {item?.value === 'status' && field('status', 'status')}
      {item?.value === 'box' && pick('box', cat.boxes || [], 'box')}
      <button class="wf-x" onClick={onRemove} title="Remove this action" aria-label="Remove this action">×</button>
    </span>
  );
}

// A rule as one wrapping sentence of pills: When [trigger] in [scope] →
// [action] → … [+]. A saved rule is edited the same way.
export function RuleSentence({ r, cat, onChange }: { r: Rule; cat: Catalog; onChange: (r: Rule) => void }) {
  const trig = (cat.triggers || []).find((x: any) => x.id === r.trigger?.kind);
  const scopeKind = r.scope?.kind || 'any';
  const setScope = (kind: string, value = '') => onChange({ ...r, scope: { kind, value } });
  const acts = r.actions || [];
  return (
    <div class="wf-sentence">
      <span class="wf-word">When</span>
      <span class={'wf-pill' + (r.trigger?.kind ? '' : ' missing')}>
        <select value={r.trigger?.kind || ''} onChange={(e: any) => onChange({ ...r, trigger: { kind: e.target.value } })} aria-label="Trigger">
          <option value="" disabled>Choose a trigger</option>
          <Options list={cat.triggers} />
        </select>
        {trig?.value === 'status' && <input class="wf-in" value={r.trigger.status || ''} placeholder="any status"
          onInput={(e: any) => onChange({ ...r, trigger: { ...r.trigger, status: e.target.value } })} aria-label="To status" />}
      </span>
      <span class="wf-word">in</span>
      <span class="wf-pill">
        <select value={scopeKind} onChange={(e: any) => setScope(e.target.value)} aria-label="Where">
          {(cat.scopes || []).map((s: any) => <option key={s.id} value={s.id}>{s.label}</option>)}
        </select>
        {scopeKind === 'repo' && <select class="wf-in" value={r.scope.value || ''} onChange={(e: any) => setScope('repo', e.target.value)} aria-label="Repo">
          <option value="" disabled>repo</option>{(cat.repos || []).map((x: string) => <option key={x}>{x}</option>)}</select>}
        {scopeKind === 'machine' && <select class="wf-in" value={r.scope.value || ''} onChange={(e: any) => setScope('machine', e.target.value)} aria-label="Machine">
          <option value="" disabled>machine</option>{(cat.machines || []).map((x: string) => <option key={x}>{x}</option>)}</select>}
        {scopeKind === 'ticket_prefix' && <input class="wf-in" value={r.scope.value || ''} placeholder="BIL-" onInput={(e: any) => setScope('ticket_prefix', e.target.value)} aria-label="Ticket prefix" />}
      </span>
      {acts.map((a: any, i: number) => (
        <Fragment key={i}>
          <span class="wf-word">→</span>
          <ActionPill a={a} cat={cat}
            onChange={(na: any) => onChange({ ...r, actions: acts.map((x: any, j: number) => (j === i ? na : x)) })}
            onRemove={() => onChange({ ...r, actions: acts.filter((_: any, j: number) => j !== i) })} />
        </Fragment>
      ))}
      <span class="wf-pill add">
        <select value="" onChange={(e: any) => { const k = e.target.value; e.target.value = ''; if (k) onChange({ ...r, actions: [...acts, k === 'review_helper' ? { kind: k, outcome: 'fix' } : { kind: k }] }); }} aria-label="Add an action">
          <option value="">＋ Add step</option>
          <Options list={cat.actions} />
        </select>
      </span>
    </div>
  );
}

// Readable summary of a rule: "When Checks failed in api → Tell the agent: "…"".
function labelOf(list: any[], id: string) { return (list || []).find((x: any) => x.id === id)?.label || id; }
export function summary(r: Rule, cat: Catalog) {
  let t = r.trigger?.kind ? labelOf(cat.triggers, r.trigger.kind) : 'Choose a trigger';
  if (r.trigger?.status) t += ' to ' + r.trigger.status;
  const sc = r.scope || {};
  const where = sc.kind === 'repo' ? sc.value : sc.kind === 'ticket_prefix' ? 'tickets ' + sc.value : sc.kind === 'machine' ? 'works on ' + sc.value : 'any work';
  const acts = (r.actions || []).map((a: any) => {
    let l = labelOf(cat.actions, a.kind);
    if (a.kind === 'review_helper') {
      const o = (cat.outcomes || []).find((x: any) => x.id === (a.outcome || 'fix'));
      return 'Review with ' + (a.helper || 'a helper') + ' → ' + (o?.label || ({ fix: 'fix findings', report: 'report', comment: 'comment on PR' } as any)[a.outcome || 'fix']);
    }
    if (a.kind === 'prereview') return 'Get ' + (a.teammate || 'a teammate') + "'s take → " + (a.outcome === 'fix' ? 'fix findings' : 'report');
    if (a.text) l += ': “' + a.text + '”';
    else if (a.helper) l += ': ' + a.helper;
    else if (a.reviewer) l += ': ' + a.reviewer;
    else if (a.status) l += ' to ' + a.status;
    else if (a.box) l += ' to ' + a.box;
    return l;
  });
  return ['When ' + t + ' in ' + where, ...acts].join(' → ');
}

// The parts of a draft the model couldn't map that the user hasn't fixed:
// a trigger part is fixed by choosing a trigger, an action part by changing
// the actions, a scope part by changing the scope.
function openParts(draft: any, start: Rule, r: Rule) {
  const same = (a: any, b: any) => JSON.stringify(a) === JSON.stringify(b);
  return (draft?.parts || []).filter((p: any) => {
    if (p.mapped) return false;
    if (p.role === 'trigger') return !r.trigger?.kind;
    if (p.role === 'action') return same(r.actions, start.actions);
    if (p.role === 'scope') return same(r.scope, start.scope);
    return same(strip(r), strip(start));
  });
}

// The check result of a rule being made or edited: the unmapped parts left
// and the daemon's problems with it as it stands. Save follows from it.
function useCheck(r: Rule, draft: any, start: Rule, active: boolean) {
  const [problems, setProblems] = useState<string[] | null>(draft ? (draft.problems || []).filter((p: string) => !p.startsWith('part of it')) : null);
  const [checking, setChecking] = useState(false);
  const key = JSON.stringify(strip(r));
  useEffect(() => {
    if (!active) return;
    if (draft && key === JSON.stringify(strip(start))) return; // the parse just checked it
    let gone = false;
    setChecking(true);
    const t = setTimeout(() => {
      api('/workflows/check', { method: 'POST', body: strip(r) })
        .then((res: any) => { if (!gone) setProblems(res.problems || []); })
        .catch(() => { if (!gone) setProblems(null); })
        .finally(() => { if (!gone) setChecking(false); });
    }, 250);
    return () => { gone = true; clearTimeout(t); };
  }, [key, active]);
  const parts = openParts(draft, start, r);
  const ok = !checking && problems !== null && problems.length === 0 && parts.length === 0;
  return { parts, problems: problems || [], checking, ok, setProblems };
}

// The one result row under a rule being edited: ready, or what's wrong with
// the closest supported choices as buttons that apply them.
function ResultRow({ chk, cat, onUse }: any) {
  if (chk.checking) return <div class="wf-result muted small"><span class="spin" /> Checking…</div>;
  if (chk.ok) return <div class="wf-result c-success">✓ Ready to save</div>;
  return (
    <div class="wf-result">
      {chk.parts.map((p: any, i: number) => (
        <div key={'p' + i} class="wf-problem">
          <span class="c-danger">✗ {p.reason || 'Lasagna can’t do this.'}</span>
          <span class="muted small">“{p.text}”</span>
          {(p.closest || []).length > 0 && <span class="wf-closest"><span class="muted small">Use instead:</span>
            {p.closest.map((c: string) => <button key={c} class="btn" onClick={() => onUse(p, c)}>{c}</button>)}</span>}
        </div>
      ))}
      {chk.problems.map((p: string, i: number) => <div key={'q' + i} class="c-danger">✗ {p.charAt(0).toUpperCase() + p.slice(1)}</div>)}
    </div>
  );
}

// Applies a closest option (a trigger or action label) to the rule.
function useOption(r: Rule, cat: Catalog, label: string): Rule {
  const t = (cat.triggers || []).find((x: any) => x.label === label);
  if (t) return { ...r, trigger: { kind: t.id } };
  const a = (cat.actions || []).find((x: any) => x.label === label);
  if (a) return { ...r, actions: [...(r.actions || []), a.id === 'review_helper' ? { kind: a.id, outcome: 'fix' } : { kind: a.id }] };
  const s = (cat.scopes || []).find((x: any) => x.label === label);
  if (s) return { ...r, scope: { kind: s.id } };
  return r;
}

// The editor of a rule being made: name, the sentence it came from, the
// pills, the result row, options and Cancel / Save.
function DraftCard({ draft, cat, onSaved, onCancel }: any) {
  const start = draft.rule;
  const [r, setR] = useState<Rule>(start);
  const [busy, setBusy] = useState(false);
  const chk = useCheck(r, draft.manual ? null : draft, start, true);
  const save = async () => {
    setBusy(true);
    try {
      const saved = await api('/workflows', { method: 'POST', body: strip(r) });
      showToast(`Saved “${saved.name}”. It's on.`);
      onSaved(saved);
    } catch (e: any) {
      if (e instanceof HttpError && e.json?.problems) chk.setProblems(e.json.problems); else fail(e);
    } finally { setBusy(false); }
  };
  return (
    <div class="surface wf-card draft">
      <label class="wf-field"><span class="small muted">Name</span>
        <input class="field" value={r.name} placeholder="Name this workflow" onInput={(e: any) => setR({ ...r, name: e.target.value })} /></label>
      {r.sentence && <div class="small faint">From “{r.sentence}”</div>}
      <RuleSentence r={r} cat={cat} onChange={setR} />
      <ResultRow chk={chk} cat={cat} onUse={(_p: any, c: string) => setR(useOption(r, cat, c))} />
      <div class="wf-foot">
        <label class="check-row"><input type="checkbox" checked={!!r.ask_first} onChange={(e: any) => setR({ ...r, ask_first: e.target.checked })} /> Ask me first</label>
        <label class="check-row"><input type="checkbox" checked={!!r.once_per_pr} onChange={(e: any) => setR({ ...r, once_per_pr: e.target.checked })} /> Once per PR</label>
        <span class="grow" />
        <button class="btn quiet" onClick={onCancel}>Cancel</button>
        <button class="btn primary" disabled={busy || !chk.ok} onClick={save}>{busy ? 'Saving…' : 'Save'}</button>
      </div>
    </div>
  );
}

// A saved rule: a compact summary, its switch, Edit, the last run, and
// Delete in its overflow menu. Edit opens the same pills as a new rule.
function RuleCard({ rule, cat, focus }: any) {
  const [editing, setEditing] = useState(!!focus);
  const [r, setR] = useState<Rule>(rule);
  const [menu, setMenu] = useState(false);
  const [busy, setBusy] = useState(false);
  const dirty = JSON.stringify(strip(r)) !== JSON.stringify(strip(rule));
  // A refreshed list keeps what's being edited.
  useEffect(() => { if (!editing || !dirty) setR(rule); }, [rule]);
  useEffect(() => { if (focus) { setEditing(true); document.getElementById('wf-' + rule.id)?.scrollIntoView({ block: 'center' }); } }, [focus]);
  const chk = useCheck(r, null, rule, editing && dirty);
  const save = async () => {
    setBusy(true);
    try {
      await api('/workflows/' + enc(rule.id), { method: 'PUT', body: strip(r) });
      showToast('Saved'); setEditing(false);
    } catch (e: any) {
      if (e instanceof HttpError && e.json?.problems) chk.setProblems(e.json.problems); else fail(e);
    } finally { setBusy(false); }
  };
  const toggle = (on: boolean) => api('/workflows/' + enc(rule.id), { method: 'PATCH', body: { on } }).catch(fail);
  const remove = () => {
    setMenu(false);
    if (!confirm(`Delete the workflow “${rule.name}”? This can't be undone.`)) return;
    api('/workflows/' + enc(rule.id), { method: 'DELETE' }).catch(fail);
  };
  const last = rule.last_run;
  return (
    <div id={'wf-' + rule.id} class={'surface wf-card' + (rule.on ? '' : ' off') + (editing ? ' editing' : '')}>
      <div class="wf-head">
        {editing ? <input class="field wf-name" value={r.name} aria-label="Name" onInput={(e: any) => setR({ ...r, name: e.target.value })} />
          : <span class="wf-title">{rule.name}</span>}
        {rule.ask_first && <span class="wf-tag">ASKS FIRST</span>}
        <span class="grow" />
        {!editing && <button class="btn" onClick={() => setEditing(true)} title="Edit workflow">✎ Edit</button>}
        <span class="wf-menu-wrap">
          <button class="btn quiet" aria-haspopup="menu" aria-expanded={menu} title="More" aria-label="More" onClick={() => setMenu(!menu)}>⋯</button>
          {menu && <div class="menu wf-menu" role="menu"><button role="menuitem" class="danger" onClick={remove}>Delete…</button></div>}
        </span>
        <Switch on={!!rule.on} label={(rule.on ? 'Turn off ' : 'Turn on ') + rule.name} onChange={toggle} />
      </div>
      {editing ? (
        <Fragment>
          <RuleSentence r={r} cat={cat} onChange={setR} />
          {dirty && <ResultRow chk={chk} cat={cat} onUse={(_p: any, c: string) => setR(useOption(r, cat, c))} />}
          <div class="wf-foot">
            <label class="check-row"><input type="checkbox" checked={!!r.ask_first} onChange={(e: any) => setR({ ...r, ask_first: e.target.checked })} /> Ask me first</label>
            <label class="check-row"><input type="checkbox" checked={!!r.once_per_pr} onChange={(e: any) => setR({ ...r, once_per_pr: e.target.checked })} /> Once per PR</label>
            <span class="grow" />
            <button class="btn quiet" onClick={() => { setR(rule); setEditing(false); }}>Cancel</button>
            <button class="btn primary" disabled={busy || !dirty || !chk.ok} onClick={save}>{busy ? 'Saving…' : 'Save'}</button>
          </div>
        </Fragment>
      ) : <div class="wf-summary">{summary(rule, cat)}</div>}
      {last ? (
        <details class="wf-last">
          <summary class="small muted">Last run: {runOutcome(last)}, {agoText(last.created)} on {last.ref || last.work_summary || last.work}</summary>
          <div class="small">
            {last.why && <div class="muted">Ran because {last.why}</div>}
            {last.work_summary && <div class="muted">Work: {last.work_summary}{last.pr && <Fragment> · <a href={last.pr} target="_blank" rel="noopener">{last.ref || 'PR'}</a></Fragment>}</div>}
            {(last.did || []).map((d: string, i: number) => <div key={i}>• {d}</div>)}
            {last.state === 'pending' && (last.plan || []).map((d: string, i: number) => <div key={'p' + i} class="muted">Will {d.charAt(0).toLowerCase() + d.slice(1)}</div>)}
            {last.error && <div class="c-danger">✗ {last.error}</div>}
          </div>
        </details>
      ) : <div class="small faint">Never ran</div>}
    </div>
  );
}

function runOutcome(run: any) {
  return ({ done: 'ran', failed: 'failed', skipped: 'skipped', pending: 'waiting for you', running: 'running' } as any)[run.state] || run.state;
}

// What's sent: the rule without what the daemon adds.
function strip(r: Rule) {
  const { last_run, ...rest } = r || {};
  return rest;
}

const examples = ['When checks fail, tell the agent to fix them', 'When a PR opens, have Codex review it'];

export function WorkflowsSheet({ list, focus, onClose }: { list: any; focus?: string; onClose: () => void }) {
  const [cat, setCat] = useState<Catalog | null>(null);
  const [rules, setRules] = useState<Rule[] | null>(null);
  const [composing, setComposing] = useState(false);
  const [text, setText] = useState('');
  const [parsing, setParsing] = useState(false);
  const [err, setErr] = useState('');
  const [draft, setDraft] = useState<any>(null);
  const box = useRef<HTMLTextAreaElement>(null);
  useEffect(() => { api('/workflows/catalog').then(setCat).catch(fail); }, []);
  useEffect(() => {
    if (list) setRules(list.workflows || []);
    else api('/workflows').then((l: any) => setRules(l.workflows || [])).catch(fail);
  }, [list]);
  useEffect(() => { if (composing) box.current?.focus(); }, [composing]);

  const begin = (s = '') => { setDraft(null); setErr(''); setText(s); setComposing(true); setTimeout(() => box.current?.focus(), 0); };
  const parse = async () => {
    const s = text.trim(); if (!s || parsing) return;
    setParsing(true); setErr('');
    try {
      const d = await api('/workflows/parse', { method: 'POST', body: { sentence: s } });
      setDraft({ ...d, rule: { ...blankRule(), ...d.workflow } });
    } catch (e: any) { setErr(e?.message || String(e)); } finally { setParsing(false); }
  };
  const stepByStep = () => setDraft({ rule: blankRule(), ok: false, parts: [], problems: [], manual: true });
  const done = () => { setDraft(null); setText(''); setComposing(false); };
  const on = (rules || []).filter((r) => r.on).length;
  const empty = rules && rules.length === 0;
  return (
    <Sheet title="Workflows" onClose={onClose} cls="wf-sheet">
      <div class="wf-pagehead">
        <div>
          <h2 class="wf-h">Workflows {rules && rules.length > 0 && <span class="faint small" style="font-weight:400">{on} on</span>}</h2>
          <div class="muted small">Run actions when a pull request, check, or ticket changes.</div>
        </div>
        <span class="grow" />
        {!composing && <button class="btn primary" onClick={() => begin()}>＋ New workflow</button>}
        <button class="btn quiet" onClick={onClose}>Done</button>
      </div>
      {composing && !draft && (
        <div class="surface wf-composer">
          <textarea ref={box} class="field" rows={3} value={text} disabled={parsing} aria-label="Describe the workflow"
            placeholder="Describe what should happen, e.g. when checks fail, tell the agent to fix them"
            onInput={(e: any) => setText(e.target.value)}
            onKeyDown={(e: any) => { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); parse(); } }} />
          {err && <div class="small c-danger">✗ {err}</div>}
          <div class="wf-foot">
            <button class="btn" onClick={stepByStep} disabled={parsing}>Build step by step</button>
            <span class="grow" />
            <button class="btn quiet" onClick={done} disabled={parsing}>Cancel</button>
            <button class="btn primary" onClick={parse} disabled={parsing || !text.trim()} title="⌘↩">{parsing ? 'Checking…' : 'Check workflow'}</button>
          </div>
        </div>
      )}
      {!cat && <div class="empty"><span class="spin" /></div>}
      {cat && draft && <DraftCard key={JSON.stringify(draft.rule)} draft={draft} cat={cat} onSaved={done} onCancel={() => setDraft(null)} />}
      {cat && empty && !composing && (
        <div class="surface wf-starter">
          <div class="wf-starter-h">Create your first workflow</div>
          <div class="small muted">Say what should happen. Lasagna checks it and shows you the rule before anything is saved.</div>
          {examples.map((ex) => <button key={ex} class="btn wf-example" onClick={() => begin(ex)}><span>{ex}</span><span class="faint" aria-hidden="true">↖</span></button>)}
        </div>
      )}
      {cat && (rules || []).map((r) => <RuleCard key={r.id} rule={r} cat={cat} focus={focus === r.id} />)}
    </Sheet>
  );
}

// Asks the app to open the Workflows page on a rule, in edit mode.
export function editWorkflow(id: string) {
  window.dispatchEvent(new CustomEvent('lasagna:edit-workflow', { detail: id }));
}

// ---- in the chat ----------------------------------------------------------

// A firing in a work's chat: what ran and why, or what wants to run with
// Run now and Skip.
export function WorkflowCard({ it, workId, ro }: { it: any; workId: string; ro?: boolean }) {
  const r = it.workflow || {};
  const [busy, setBusy] = useState(false);
  const decide = async (run: boolean) => {
    setBusy(true);
    try { await api(wpath(workId) + '/workflow-runs/' + enc(r.id) + '/' + (run ? 'run' : 'skip'), { method: 'POST' }); }
    catch (e) { fail(e); } finally { setBusy(false); }
  };
  const edit = <button class="btn" onClick={() => editWorkflow(r.rule)}>Edit workflow</button>;
  if (r.state === 'pending') {
    return (
      <div class="surface wf-ask">
        <div class="wf-ran-head"><b>{r.rule_name}</b>
          <span class="grow" /><span class="faint small">{r.created ? agoText(r.created) : ''}</span></div>
        <div class="wf-why c-warning">Wants to run: {r.why}</div>
        {(r.plan || []).map((p: string, i: number) => <div key={i} class="small">Will {p.charAt(0).toLowerCase() + p.slice(1)}</div>)}
        <div class="wf-foot">
          <button class="btn primary" disabled={busy || ro} onClick={() => decide(true)}>{busy ? 'Working…' : 'Run now'}</button>
          <button class="btn" disabled={busy || ro} onClick={() => decide(false)}>Skip</button>
          {ro && <span class="small muted">Answer it once that machine is back.</span>}
          <span class="grow" />{edit}
        </div>
      </div>
    );
  }
  const state = r.state === 'failed' ? 'Failed' : r.state === 'skipped' ? 'Skipped' : r.state === 'running' ? 'Running…' : '';
  return (
    <div class={'surface wf-ran' + (r.state === 'failed' ? ' failed' : '') + (r.state === 'skipped' ? ' skipped' : '')}>
      <div class="wf-ran-head"><b>{r.rule_name}</b>
        {state && <span class={'wf-state ' + r.state}>{state}</span>}
        <span class="grow" /><span class="faint small">{r.created ? agoText(r.created) : ''}</span></div>
      <div class="wf-why muted small">{r.state === 'skipped' ? 'You skipped it. It would have run because ' + r.why : 'Ran because ' + r.why}</div>
      {r.state !== 'skipped' && (r.did || []).map((d: string, i: number) => <div key={i} class="small">✓ {d}</div>)}
      {r.state === 'skipped' && (r.plan || []).map((p: string, i: number) => <div key={i} class="small faint">Would have: {p.charAt(0).toLowerCase() + p.slice(1)}</div>)}
      {r.error && <div class="small c-danger wf-err">✗ {r.error}</div>}
      <div class="wf-foot"><span class="grow" />{edit}</div>
    </div>
  );
}
