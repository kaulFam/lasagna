// Workflows: the user's rules, "when X happens to a work, do Y". The page
// lists them as sentences of dropdown pills, switches them on and off, makes
// new ones from a typed sentence (checked by the daemon before saving) or
// step by step, and deletes them. The chat shows each firing as a card.
import { h, Fragment } from 'preact';
import { useState, useEffect } from 'preact/hooks';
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
      <select value={a.kind} onChange={(e: any) => onChange({ kind: e.target.value })} aria-label="Action"><Options list={cat.actions} /></select>
      {item?.value === 'text' && field('text', a.kind === 'notify' ? 'what to tell you' : 'what to tell the agent', true)}
      {item?.value === 'helper' && pick('helper', cat.helpers || [], cat.helpers?.length ? 'helper' : 'no helpers set up')}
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
        <select value="" onChange={(e: any) => { const k = e.target.value; e.target.value = ''; if (k) onChange({ ...r, actions: [...acts, { kind: k }] }); }} aria-label="Add an action">
          <option value="">+</option>
          <Options list={cat.actions} />
        </select>
      </span>
    </div>
  );
}

// The editor of a rule: new (a draft, from a sentence or step by step) or
// saved (with its switch and delete).
function RuleCard({ rule, cat, draft, onSaved, onCancel }: any) {
  const [r, setR] = useState<Rule>(rule);
  const [busy, setBusy] = useState(false);
  const [problems, setProblems] = useState<string[]>(draft?.problems || []);
  useEffect(() => { setR(rule); setProblems(draft?.problems || []); }, [rule, draft]);
  const isNew = !rule.id;
  const dirty = isNew || JSON.stringify(strip(r)) !== JSON.stringify(strip(rule));
  const unmapped = (draft?.parts || []).filter((p: any) => !p.mapped);
  // A draft's unmapped parts hold it until the user fixes the rule by hand.
  const [touched, setTouched] = useState(false);
  const blocked = isNew && draft && !draft.ok && !touched;
  const change = (n: Rule) => { setR(n); setTouched(true); setProblems([]); };

  const save = async () => {
    setBusy(true);
    try {
      const body = strip(r);
      const saved = isNew ? await api('/workflows', { method: 'POST', body }) : await api('/workflows/' + enc(rule.id), { method: 'PUT', body });
      showToast(isNew ? `Saved “${saved.name}”` : 'Saved');
      setProblems([]);
      onSaved?.(saved);
    } catch (e: any) {
      if (e instanceof HttpError && e.json?.problems) setProblems(e.json.problems); else fail(e);
    } finally { setBusy(false); }
  };
  const toggle = (on: boolean) => api('/workflows/' + enc(rule.id), { method: 'PATCH', body: { on } }).catch(fail);
  const remove = () => {
    if (!confirm(`Delete the workflow “${rule.name}”? This can't be undone.`)) return;
    api('/workflows/' + enc(rule.id), { method: 'DELETE' }).catch(fail);
  };
  const last = rule.last_run;
  return (
    <div class={'surface wf-card' + (isNew ? ' draft' : '') + (!isNew && !rule.on ? ' off' : '')}>
      <div class="wf-head">
        {isNew || dirty ? <input class="wf-name" value={r.name} placeholder="Name it" onInput={(e: any) => setR({ ...r, name: e.target.value })} aria-label="Name" />
          : <span class="wf-title">{rule.name}</span>}
        {!isNew && <span class="faint small">{last ? `last ran ${agoText(last.created)} on ${last.ref || last.work_summary || last.work}` : 'hasn’t run yet'}</span>}
        {r.ask_first && <span class="wf-tag">ASKS FIRST</span>}
        <span class="grow" />
        {!isNew && <Switch on={!!rule.on} label={rule.on ? 'Turn off' : 'Turn on'} onChange={toggle} />}
        {!isNew && <button class="icon" onClick={remove} title="Delete" aria-label="Delete">🗑</button>}
      </div>
      {isNew && draft && (draft.ok
        ? <div class="small c-success">✓ Lasagna can do this</div>
        : unmapped.map((p: any, i: number) => (
          <div key={i} class="small c-danger">✗ “{p.text}”: {p.reason}{p.closest?.length ? <Fragment> Closest: {p.closest.map((c: string, j: number) => <Fragment key={c}>{j > 0 && ' or '}<b>{c}</b></Fragment>)}.</Fragment> : null}</div>
        )))}
      <RuleSentence r={r} cat={cat} onChange={change} />
      {problems.length > 0 && (!draft || touched || draft.ok) && <div class="small c-danger">{problems.map((p, i) => <div key={i}>✗ {p}</div>)}</div>}
      {draft && !draft.ok && !touched && (draft.problems || []).filter((p: string) => !p.startsWith('part of it')).map((p: string, i: number) => <div key={i} class="small c-danger">✗ {p}</div>)}
      {(isNew || dirty) && (
        <div class="wf-foot">
          <label class="check-row"><input type="checkbox" checked={!!r.ask_first} onChange={(e: any) => setR({ ...r, ask_first: e.target.checked })} /> Ask me first</label>
          <label class="check-row"><input type="checkbox" checked={!!r.once_per_pr} onChange={(e: any) => setR({ ...r, once_per_pr: e.target.checked })} /> Once per PR</label>
          <span class="grow" />
          <button class="btn" onClick={() => (isNew ? onCancel() : setR(rule))}>Cancel</button>
          <button class="btn primary" disabled={busy || blocked || !r.trigger?.kind || !(r.actions || []).length} onClick={save}>{busy ? 'Saving…' : 'Save'}</button>
        </div>
      )}
    </div>
  );
}

// What's sent: the rule without what the daemon adds.
function strip(r: Rule) {
  const { last_run, ...rest } = r || {};
  return rest;
}

export function WorkflowsSheet({ list, onClose }: { list: any; onClose: () => void }) {
  const [cat, setCat] = useState<Catalog | null>(null);
  const [rules, setRules] = useState<Rule[] | null>(null);
  const [text, setText] = useState('');
  const [parsing, setParsing] = useState(false);
  const [draft, setDraft] = useState<any>(null);
  useEffect(() => { api('/workflows/catalog').then(setCat).catch(fail); }, []);
  useEffect(() => {
    if (list) setRules(list.workflows || []);
    else api('/workflows').then((l: any) => setRules(l.workflows || [])).catch(fail);
  }, [list]);

  const parse = async () => {
    const s = text.trim(); if (!s || parsing) return;
    setParsing(true);
    try {
      const d = await api('/workflows/parse', { method: 'POST', body: { sentence: s } });
      setDraft({ ...d, rule: { ...blankRule(), ...d.workflow } });
    } catch (e) { fail(e); } finally { setParsing(false); }
  };
  const stepByStep = () => setDraft({ rule: blankRule(), ok: false, parts: [], problems: [], manual: true });
  const on = (rules || []).filter((r) => r.on).length;
  return (
    <Sheet title="Workflows" onClose={onClose} cls="wf-sheet">
      <h2>⚡ Workflows <span class="faint" style="font-weight:400;font-size:14px">{on} on</span><span class="grow" /><button class="btn" onClick={onClose}>Done</button></h2>
      <div class="muted small">When something happens to a work, do something about it.</div>
      <div class="wf-new">
        <span aria-hidden="true">⚡</span>
        <input class="field" value={text} placeholder="New workflow: say it…" disabled={parsing} aria-label="New workflow"
          onInput={(e: any) => setText(e.target.value)} onKeyDown={(e: any) => { if (e.key === 'Enter') parse(); }} />
        {parsing && <span class="spin" />}
      </div>
      {!draft && <button class="btn quiet" style="align-self:flex-start" onClick={stepByStep}>or build it step by step</button>}
      {!cat && <div class="empty"><span class="spin" /></div>}
      {cat && draft && (
        <RuleCard rule={draft.rule} cat={cat} draft={draft.manual ? null : draft}
          onSaved={() => { setDraft(null); setText(''); }} onCancel={() => setDraft(null)} />
      )}
      {cat && rules && rules.length === 0 && !draft && <div class="empty"><b>No workflows yet</b>Try “when checks fail, tell the agent to fix them”.</div>}
      {cat && (rules || []).map((r) => <RuleCard key={r.id} rule={r} cat={cat} />)}
    </Sheet>
  );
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
  if (r.state === 'pending') {
    return (
      <div class="surface pcard wf-ask">
        <span class="lab">⚡ WORKFLOW</span>
        <div class="ttl">{r.rule_name}</div>
        <div style="font-size:13px;color:var(--text2)">wants to run: {r.why}</div>
        {(r.plan || []).map((p: string, i: number) => <div key={i} class="small muted">Will {p.charAt(0).toLowerCase() + p.slice(1)}</div>)}
        {ro ? <div class="small muted">Answer it once that machine is back.</div> : (
          <div class="row"><button class="btn primary" disabled={busy} onClick={() => decide(true)}>Run now</button>
            <button class="btn" disabled={busy} onClick={() => decide(false)}>Skip</button></div>
        )}
      </div>
    );
  }
  const what = r.state === 'skipped' ? 'Skipped.' : r.state === 'running' ? 'Running…' : (r.did || []).join(' · ');
  return (
    <div class={'surface wf-ran' + (r.state === 'failed' ? ' failed' : '')}>
      <div class="wf-ran-head"><span class="wf-bolt" aria-hidden="true">⚡</span><b>{r.rule_name}</b>
        <span class="muted small">{r.state === 'skipped' ? 'was skipped' : 'ran because ' + r.why}</span>
        <span class="grow" /><span class="faint small">{r.created ? agoText(r.created) : ''}</span></div>
      {what && <div class="small muted">{what}</div>}
      {r.error && <div class="small c-danger">✗ {r.error}</div>}
    </div>
  );
}
