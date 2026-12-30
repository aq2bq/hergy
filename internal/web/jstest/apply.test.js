// SHOWCASE-A1, 反映 (n-4b22, d-36ef): the band counts the running members whose
// template change is not in the team yet; the sheet names each member's way
// (送り直す・起動する・起動し直す・反映できない) and what changed, starts with the
// members a person can apply picked, and says that 起動し直す loses the
// conversation. A save only reads the number again, and sends nothing; the
// send posts the picked herdr names and hands the launch to the start's own
// sheet, which says how far it got (nothing is said before it does). The answers
// are the test's, so what the part makes of them is what is read.
import { expect, test } from 'bun:test';
import { serve, settle } from './page.js';

// layout writes the band the part mounts its button in, and a place for the
// sheet and the notice.
function layout() {
  document.body.innerHTML = '<div class="wrap"><div class="bar"><nav class="screens"></nav></div><div id="view"></div></div>';
}

const change = (kind, document, rule, text) => ({ kind, document, rule, text });
// answer is the sheet's reading with each way of applying a change.
const answer = () => ({
  rex: { ok: true },
  count: 6,
  teams: [{
    team: 'core', definition: 'core', project_name: '注文 API',
    notes: ['ワーカー w-1 のプロファイルが変わった。次に雇うワーカーから効く'],
    members: [
      { name: 'core-impl-a', role: 'builder', state: 'idle', how: 'resend', can_apply: true, changes: [change('rule', '.hergy/roles/builder.yaml', 'HAAA', '規則 HAAA を書き換えた')] },
      { name: 'core-spec2', role: 'builder', state: 'absent', how: 'start', can_apply: true, changes: [change('prompt', '.hergy/teams/core/team.yaml', '', 'メンバー spec2 を足した')] },
      { name: 'core-lead', role: 'lead', state: 'idle', how: 'restart', can_apply: true, conversation_lost: true, changes: [change('prompt', '.hergy/teams/core/team.yaml', '', 'プロファイルを変えた')] },
      { name: 'core-file', role: 'builder', state: 'idle', how: 'rewrite_instructions', can_apply: true, conversation_preserved: true, changes: [] },
      { name: 'core-resume', role: 'builder', state: 'idle', how: 'resume_with_instructions', can_apply: true, conversation_preserved: true, changes: [] },
      { name: 'core-busy', role: 'builder', state: 'active', how: 'cannot', can_apply: false, why_not: '仕事中なので、今は反映できません', changes: [] },
    ],
  }, {
    // A template that cannot be built has no member to apply: the team's
    // reason stands on its own.
    team: 'ops', definition: 'ops', project_name: '注文 API', notes: [], members: [],
    error: 'チームテンプレートを組み立てられません',
  }],
});

const launch = {
  id: 'l-9', action: 'apply', team: 'core', definition: 'core', place: 'project',
  project: '/work/alpha', project_name: '注文 API',
  workspace: { id: 'w1', label: '本体' }, tab: { id: 't1', label: 'core' },
  members: ['core-impl-a', 'core-spec2', 'core-lead'], phase: 'starting', waiting: null, error: '',
  steps: [{ at: '', kind: 'member', text: 'core-impl-a に初期プロンプトを送り直しました' }],
};

const bandCount = () => Number(document.querySelector('.bar .apl-bandbtn b')?.textContent ?? -1);
const boxes = () => [...document.querySelectorAll('.apl-sheet input[type=checkbox]')];
const checked = () => boxes().filter((el) => el.checked).map((el) => el.dataset.aplName).join(',');
const disabled = () => boxes().filter((el) => el.disabled).map((el) => el.dataset.aplName).join(',');

test('the band, the sheet and the apply hold the members a change is not in yet', async () => {
  history.replaceState({}, '', '/teams');
  layout();
  let count = 6;
  const asked = serve((method, url) => {
    if (url === '/api/apply/count') return { count };
    if (url === '/api/apply') return method === 'POST' ? { launch } : answer();
    if (url.startsWith('/api/hq/launches/')) return { launch: Object.assign({}, launch, { phase: 'done' }) };
    return undefined;
  });
  await import('../src/lib/apply');
  await settle();

  // The band's number, and the button that opens the sheet.
  expect(bandCount()).toBe(6);
  expect(document.querySelector('.bar .apl-bandbtn').hidden).toBe(false);
  document.querySelector('.bar .apl-bandbtn').click();
  await settle();

  // The sheet: the members a person can apply are picked; the one working has no
  // check at all, and says why.
  expect(checked()).toBe('core-impl-a,core-spec2,core-lead,core-file,core-resume');
  expect(disabled()).toBe('');
  expect(boxes().length).toBe(5);
  expect(document.querySelector('.apl-sheet .apl-why').textContent).toBe('仕事中なので、今は反映できません');
  expect(document.querySelector('.apl-sheet .apl-m.no .apl-nopick').textContent).toBe('―');
  // Each member carries its way as the check's own name, and 起動し直し says the
  // conversation is lost.
  const hows = [...document.querySelectorAll('.apl-sheet .apl-how')].map((el) => el.textContent);
  expect(hows).toEqual(['送り直し（会話は残る）', '起動（新しいペインで始める）', '起動し直し（会話が消える）', 'システム指示ファイルの書き換え（会話は残る）', '同じ会話での起動し直しと指示の再送（会話は残る）', '反映できない']);
  expect(document.querySelector('.apl-sheet .apl-cost.lost').textContent).toBe('（会話が消える）');
  // State words stand outside the controls; only a refusal needs an explanation.
  expect([...document.querySelectorAll('.apl-sheet .apl-st')].map((el) => el.textContent))
    .toEqual(['待機中', '動いていない', '待機中', '待機中', '待機中', '仕事中']);
  expect(document.querySelector('.apl-sheet .apl-state').textContent)
    .toBe('待機中');
  expect(document.querySelector('.apl-sheet .apl-state').closest('label')).toBe(null);
  // The team's own note stands under the team's heading (a worker's profile),
  // and a team whose template does not build says why.
  expect(document.querySelector('.apl-sheet .apl-tnote').textContent).toContain('ワーカー w-1 のプロファイル');
  expect(document.querySelector('.apl-sheet [data-role=template-error]').textContent).toBe('チームテンプレートを組み立てられません');
  // The changed rule opens its own place.
  expect(document.querySelector('.apl-sheet .apl-chg').getAttribute('href')).toBe('/roles?open=builder');
  // Opening the sheet sent nothing.
  expect(asked.filter((one) => one.method === 'POST')).toEqual([]);

  // Closing it asks for nothing either.
  document.querySelector('.apl-sheet [data-apl=close]').click();
  await settle();
  expect(document.querySelector('.apl-sheet')).toBe(null);
  expect(asked.filter((one) => one.method === 'POST')).toEqual([]);

  // A save does not open the sheet and does not send: it reads the number again.
  count = 7;
  document.dispatchEvent(new CustomEvent('hergy:saved'));
  await settle();
  expect(document.querySelector('.apl-sheet')).toBe(null);
  expect(bandCount()).toBe(7);
  expect(asked.filter((one) => one.method === 'POST')).toEqual([]);

  // The band's button opens the sheet again, with the answer's own picks.
  document.querySelector('.bar .apl-bandbtn').click();
  await settle();
  expect(document.querySelector('.apl-sheet')).not.toBe(null);

  // Applying posts the picked herdr names, in the answer's own order, and hands
  // the launch to the start's own sheet.
  document.querySelector('.apl-sheet [data-apl=send]').click();
  await settle();
  const sent = asked.filter((one) => one.method === 'POST');
  expect(sent.length).toBe(1);
  expect(sent[0].body.members).toEqual(['core-impl-a', 'core-spec2', 'core-lead', 'core-file', 'core-resume']);
  expect(document.querySelector('.apl-sheet')).toBe(null);
  const sheet = () => document.querySelector('.hq-sheet');
  expect(sheet()).not.toBe(null);
  expect(sheet().querySelector('[data-role=title]').textContent).toBe('反映しています');
  expect(sheet().querySelector('[data-role=steps]').textContent).toContain('core-impl-a に初期プロンプトを送り直しました');
});
