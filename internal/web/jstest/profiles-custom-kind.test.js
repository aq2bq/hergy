import { expect, test } from 'bun:test';
import { layout, serve } from './page.js';

function item(name, kind, args, hash) {
  return {
    name, summary: { kind }, problems: { err: 0, warn: 0 },
    places: { project: { doc: { name, kind, args, env: [] }, hash, path: 'profiles.yaml' } },
  };
}

test('a profile kind outside the embedded choices stays selected and survives saving', async () => {
  history.replaceState({}, '', '/profiles?open=custom,standard');
  const makeList = (args, hash) => ({
    hashes: { project: hash }, files: [],
    items: [item('custom', 'pi', args, hash), item('standard', 'claude', [], hash)],
  });
  layout('profiles-data', {
    kindChoices: [{ name: 'claude' }, { name: 'codex' }],
    profile: makeList(['original'], 'h1'),
  });
  const asked = serve((method) => method === 'PUT' ? makeList(['edited'], 'h2') : { problems: [] });
  await import('../src/profiles/main');
  const { rows, changeDraft, savePanel } = await import('../src/profiles/state');

  const kindField = (name) => document.querySelector(`.row[data-name="${name}"] [data-f="kind"]`);
  const custom = kindField('custom');
  const selected = custom.querySelector('button[aria-pressed="true"]').dataset.k;
  expect(selected).toBe('pi');
  expect([...custom.querySelectorAll('button')].map((button) => button.dataset.k)).toEqual(['claude', 'codex', 'pi']);
  expect([...kindField('standard').querySelectorAll('button')].map((button) => button.dataset.k)).toEqual(['claude', 'codex']);
  expect(custom.querySelector('select')).toBe(null);

  const panel = rows.value.find((row) => row.name === 'custom').panels[0];
  changeDraft(panel.key, (draft) => ({ ...draft, args: ['edited'] }));
  await savePanel(panel.key);
  const saved = asked.filter(({ method }) => method === 'PUT');
  expect(saved).toHaveLength(1);
  expect(saved[0].body.doc).toEqual({ name: 'custom', kind: 'pi', args: ['edited'], env: [] });
  expect(rows.value.find((row) => row.name === 'custom').panels[0].saved.kind).toBe('pi');
});
