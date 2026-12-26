// These are ESLint's built-in rules over the actual configuration. No custom
// scanner mirrors the rules: exceptions are checked with the same parser as CI.
import { expect, test } from 'bun:test';
import { ESLint } from '../../../.bin/webtools/node_modules/eslint/lib/api.js';
const lint = new ESLint({ cwd: new URL('../', import.meta.url).pathname, overrideConfigFile: new URL('../../../.bin/webtools/eslint.config.js', import.meta.url).pathname });
async function errors(file, text) {
  return (await lint.lintText(text, { filePath: `src/${file}` }))[0].messages.filter((m) => m.severity === 2).map((m) => m.ruleId);
}
test('native page movements and addresses are rejected outside their owners', async () => {
  expect(await errors('roles/proof.ts', "window.scrollBy(0, 1); el.scrollTop += 2; el.focus(); q.set('open', 'core');")).toEqual(['no-restricted-properties', 'no-restricted-syntax', 'no-restricted-syntax', 'no-restricted-syntax']);
  expect(await errors('lib/page-position.ts', 'window.scrollBy(0, 1); el.scrollTop += 2; el.scrollIntoView();')).toEqual([]);
  expect(await errors('lib/address.ts', "q.get('open'); q.set('open', 'core'); q.delete('open');")).toEqual([]);
});
test('local scroller exceptions do not allow page movement or address writes', async () => {
  expect(await errors('lib/yamltab.tsx', "el.scrollTop = 2; el.scrollLeft = 1; el.focus({preventScroll: true}); window.scrollBy(0, 1); q.get('open');")).toEqual(['no-restricted-properties', 'no-restricted-syntax']);
  expect(await errors('lib/hq/sheets.tsx', 'el.scrollIntoView(); el.scrollTop = 2; el.scrollLeft = 1;')).toEqual(['no-restricted-syntax']);
});
test('resource comparisons stay in editing and transferred prose retains its comparison', async () => {
  const text = 'JSON.stringify(a) === JSON.stringify(b);';
  expect(await errors('roles/proof.ts', text)).toEqual(['no-restricted-syntax', 'no-restricted-syntax']);
  expect(await errors('lib/editing.ts', text)).toEqual([]);
  expect(await errors('lib/prose-transfer.ts', text)).toEqual([]);
});

test('confirmations and raw danger marks cannot bypass their typed owner', async () => {
  expect(await errors('roles/proof.tsx', "window.confirm('go'); window.addEventListener('beforeunload', f); const x = <button data-danger data-danger-act='erase' />;")).toEqual(['no-restricted-properties', 'no-restricted-syntax', 'no-restricted-syntax', 'no-restricted-syntax']);
  expect(await errors('lib/prose-transfer-view.tsx', "window.addEventListener('beforeunload', f); window.removeEventListener('beforeunload', f);")).toEqual([]);
});

test('team editors use the resolved Settings choices for roles and profiles', async () => {
  const legacyRoles = `export function rolesFor(r: Rec) {
  ROLES_REV.value;
  if (!HQ) return ROLES.value;
  const key = rowGroup(r);
  const all = key === 'global'
    ? Object.values(ROLES_BY).flat()
    : (ROLES_BY[key] || []).concat(ROLES_BY.global || []);
  const seen = new Set();
  return all.filter((x) => !seen.has(x.name) && seen.add(x.name));
}`;
  const legacyProfiles = `export function profilesFor(r: Rec) {
  ROLES_REV.value;
  if (!HQ) return PROFILES;
  const key = rowGroup(r);
  const all = key === 'global'
    ? Object.values(PROFILES_BY).flat()
    : (PROFILES_BY[key] || []).concat(PROFILES_BY.global || []);
  const seen = new Set();
  return all.filter((x) => !seen.has(x.name) && seen.add(x.name));
}`;
  for (const source of [legacyRoles, legacyProfiles]) {
    const [result] = await lint.lintText(source, { filePath: 'src/templates/state.ts' });
    expect(result.messages.map((m) => [m.ruleId, m.message])).toEqual([
      ['no-restricted-syntax', 'Resolve the effective role or profile in Settings and read the API choice in the editor.'],
    ]);
  }
  expect(await errors('teams/state.ts', `
    export function rolesFor(r: Rec) {
      ROLES_REV.value;
      return HQ ? (ROLES_BY[rowGroup(r)] || []) : ROLES.value;
    }
    export function profilesFor(r: Rec) {
      ROLES_REV.value;
      return HQ ? (PROFILES_BY[rowGroup(r)] || []) : PROFILES;
    }
  `)).toEqual([]);
});

test('Activity and HQ array operations read the returned order and targets', async () => {
  expect(await errors('activity/state.ts', `
    const waiters = rows.filter((row) => waitingStates.includes(row.state));
    const oldest = rows.toSorted((a, b) => a.last_activity_at - b.last_activity_at);
    const recent = rows.sort((a, b) => b['status_at'] - a['status_at']);
  `)).toEqual(['no-restricted-syntax', 'activity/card-order', 'activity/card-order']);
  expect(await errors('lib/hq/state.ts', `
    const waiters = rows.filter(({ long_permission_wait_since }) => long_permission_wait_since);
  `)).toEqual(['no-restricted-syntax']);
  expect(await errors('lib/hq/state.ts', `
    const targets = team.reply_targets.map((target) => target.agent);
  `)).toEqual([]);
  expect(await errors('activity/state.ts', `
    function sortTeams(rows: ActivityTeam[]): ActivityTeam[] {
      const firstLongWait = (team: ActivityTeam) => team.replyTargets[0]?.long_permission_wait_since ?? Infinity;
      return rows.slice().sort((a, b) => (firstLongWait(a) - firstLongWait(b))
        || (RANK[a.state] - RANK[b.state]) || a.name.localeCompare(b.name));
    }
  `)).toEqual(['activity/card-order']);
  expect(await errors('activity/board.tsx', `
    function countsLine(rows) { return rows.filter((r) => r.state === 'blocked').length; }
  `)).toEqual([]);
});

test('Activity card comparison uses the API rank and locale name', async () => {
  expect(await errors('activity/state.ts', `
    const items = response.items.toSorted((first, second) =>
      first.summary.board_rank - second.summary.board_rank || first.name.localeCompare(second.name));
  `)).toEqual([]);
  expect(await errors('activity/state.ts', `
    const sorted = rows.sort((a, b) => a.reply_targets.length - b.reply_targets.length);
    const since = (x) => x.replyTargets[0]?.long_permission_wait_since ?? Infinity;
    const oldest = rows.toSorted((a, b) => since(a) - since(b));
    const custom = rows.sort(compare);
    const extra = rows.sort((a, b) =>
      a.summary.board_rank - b.summary.board_rank || (a.since - b.since) || a.name.localeCompare(b.name));
    const optional = rows?.toSorted((a, b) => a.replyTargets.length - b.replyTargets.length);
  `)).toEqual(Array(5).fill('activity/card-order'));
  expect(await errors('lib/hq/figure.tsx', `const edgeKey = [a, b].sort().join('|');`)).toEqual([]);
});
