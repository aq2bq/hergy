import { globalTemplateNotice, noTeamTemplates } from '../lib/screen-words.js';
import { term } from '../lib/terms.generated.js';
import { ProjectView } from '../lib/project-view';
// roles/assign.js — 割り当てのタブ（spec 4 章、spec-roles 2「割り当てのタブ」）。
//
// チームテンプレートごとのカードと、メンバーのロールの選択を描く。押し込みは自分の
// onClick / onChange から state.js の関数を直接呼ぶ（webui-preact-design 5 章 1）。
// 選んだロールは、そのチームの保存が書くまで画面の下書き（state.js）。
import { useEffect, useRef } from '../lib/preact.js';
import {
  HQ, CURRENT, PLACES, LNAME, DIR, TEXT, state, teams, savedRoles, cur, curName, eff,
  roleByName, okOf, teamErrorOf, fill, gotoAsk, pickRole, pressRoleHi, doAssignSave,
} from './state.js';
import type { ComponentChildren } from 'preact';
import { Vm } from '../lib/ruledoc.js';
import { movePage } from '../lib/page-position.js';

type TemplateCard = (typeof teams.value)[number];
type TemplateMember = TemplateCard['members'][number];

function roleOptions(curRole: string): ComponentChildren {
  const rs = savedRoles().filter((r) => !r.group || r.group === CURRENT || r.group === 'global');
  const missing = !rs.some((r) => curName(r) === curRole);
  return <>{missing ? <option selected>{curRole}</option> : ''}{PLACES.map((l) => {
    const mine = rs.filter((r) => eff(r) === l);
    return mine.length ? <optgroup label={LNAME[l]}>{mine.map((r) => <option value={curName(r)} selected={curName(r) === curRole}>{`${curName(r)}　${cur(r).title}`}</option>)}</optgroup> : '';
  })}</>;
}

function ARow({ t, m, i }: { t: TemplateCard; m: TemplateMember; i: number }) {
  const r = roleByName(m.draft);
  const hi = state.value.roleHi;
  const dim = hi && m.draft !== hi;
  // The sentence the server would print for validate, with its values: the
  // member's own name, and where hergy looked, as a person reads a path.
  const places = [DIR.project + m.draft + '.md', DIR.global + m.draft + '.md'].join(TEXT.separator || '、');
  return <div class={['arow', m.changed ? 'changed' : '', r ? '' : 'missing', dim ? 'dim' : ''].filter(Boolean).join(' ')} data-m={m.name}>
      <div class="who"><code>{m.name}</code></div>
      <div class="pick">{m.changed ? <s class="was">{m.saved}</s> : ''}<span class="sel"><select class="pickrole" id={`s-${t.id}-${i}`} data-t={t.id} data-i={i} aria-label={`${m.name} の${term('role')}`} onChange={(e: Event) => { if (e.currentTarget instanceof HTMLSelectElement) pickRole(t.id, i, e.currentTarget.value); }}>{roleOptions(m.draft)}</select></span></div>
      {r ? '' : <ul class="vm"><Vm list={[{ sev: 'err', text: fill(TEXT.no_role_doc, m.name, m.draft, places) }]} /></ul>}
    </div>;
}

function TemplateCardView({ t }: { t: TemplateCard }) {
  const el = useRef<HTMLElement | null>(null);
  // A person's chip sent the cursor here (P11): the row is brought into the
  // window, lit, and the select takes the focus — the press that asked is the
  // one that moved it (5 章 5).
  useEffect(() => {
    const ask = gotoAsk.value;
    if (!ask || ask.team !== t.id || !el.current) return;
    const row = el.current.querySelector(`.arow[data-m="${CSS.escape(ask.member)}"]`);
    if (!row) return;
    movePage('assignPerson', row);
    row.classList.add('flash');
    const select = row.querySelector('select');
    if (select) select.focus({ preventScroll: true });
  }, [gotoAsk.value]);
  const dirty = t.members.filter((m) => m.changed).length;
  const errs = t.members.filter((m) => !roleByName(m.draft)).length;
  const refusal = teamErrorOf(t.id);
  return <section class="team" data-t={t.id} data-place={t.place || 'project'} ref={el}>
      <header class="th"><span class="tl">{term('team-template')}</span><code class="tid">{t.id}</code><span class="pill on">{LNAME[t.place] || LNAME.project}</span>
        <span class="tside">{errs ? <span class="sev err">問題 {errs}</span> : ''}{dirty ? <><span class="dirty">{dirty} 人</span><button class="btn primary" data-act="t-save" disabled={errs > 0} onClick={() => doAssignSave(t.id)}>保存</button></> : okOf('t' + t.id) ? <span class="ok">保存しました</span> : ''}</span>
        {t.place === 'global' ? <span class="tnote" data-role="place-note">{globalTemplateNotice()}</span> : ''}
        {refusal ? <span class="errline">{refusal}</span> : ''}
      </header>
      {t.members.map((m, i) => <ARow key={m.name} t={t} m={m} i={i} />)}
    </section>;
}

// RoleBar is the top of the tab: one chip per role the teams name, with how many
// people hold it. A chip a person picks dims the others (P6).
function RoleBar() {
  const cnt: Record<string, number> = {};
  const hi = state.value.roleHi;
  teams.value.forEach((t) => t.members.forEach((m) => { cnt[m.draft] = (cnt[m.draft] || 0) + 1; }));
  return <div class="rolebar">{savedRoles().filter((r) => (!r.group || r.group === CURRENT || r.group === 'global') && cnt[curName(r)]).map((r) => {
    const n = curName(r);
    return <button class={'rseg' + (hi === n ? ' on' : hi ? ' dim' : '')} data-act="role-hi" data-n={n} aria-pressed={hi === n} onClick={() => pressRoleHi(n)}><code>{n}</code><span>{cur(r).title} · {r.group === 'global' ? term('global') : HQ?.projects.current?.name || term('project')}</span><b>{cnt[n]}</b></button>;
  })}</div>;
}

export function AssignPage() {
  const list = teams.value;
  if (!list.length) return <><ProjectView projects={HQ?.projects} /><p class="none">{noTeamTemplates()}</p></>;
  return <><ProjectView projects={HQ?.projects} /><RoleBar /><div class="teams">{list.map((t) => <TemplateCardView key={t.id} t={t} />)}</div></>;
}
