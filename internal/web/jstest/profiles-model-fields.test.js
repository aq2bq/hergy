import { expect, test } from 'bun:test';
import { profileModelKeys } from '../src/lib/profile-model';
import { layout, serve, settle } from './page.js';

test('all profile model fields reach the editor and survive a save', async () => {
  const examples = {
    model: { initial: 'first-model', input: ' second-model ', saved: 'second-model', event: 'input' },
    effort: { initial: 'low', input: ' high ', saved: 'high', event: 'input' },
    fast: { initial: true, input: 'off', saved: false, event: 'change' },
  };
  expect(Object.keys(examples).sort()).toEqual([...profileModelKeys].sort());
  const initial = { name: 'sample', kind: 'codex', args: [], env: [] };
  const settings = {};
  for (const key of profileModelKeys) {
    initial[key] = examples[key].initial;
    settings[key] = true;
  }
  const list = (doc, hash) => ({
    hash, hashes: { project: hash }, items: [{
      name: doc.name,
      summary: {
        kind: doc.kind,
        ...Object.fromEntries(profileModelKeys.filter((key) => Object.hasOwn(doc, key)).map((key) => [key, doc[key]])),
      },
      problems: { err: 0, warn: 0 },
      places: { project: { doc, hash, path: 'profiles.yaml' } },
    }],
    files: [],
  });

  layout('profiles-data', { kindChoices: [{ name: initial.kind, settings }], profile: list(initial, 'h1') });
  let revision = 1;
  const asked = serve((method, _url, body) => {
    if (method === 'PUT') return list(body.doc, `h${++revision}`);
  });
  await import('../src/profiles/main');
  const state = await import('../src/profiles/state');
  state.toggleRow(state.rows.value[0].key);
  await settle();

  const enter = (key, value, event) => {
    const field = document.querySelector(`[data-f="${key}"]`);
    expect(field).not.toBeNull();
    field.value = value;
    field.dispatchEvent(new Event(event, { bubbles: true }));
  };
  const row = () => state.rows.value[0];
  const panel = () => row().panels[0];
  for (const key of profileModelKeys) {
    const { initial, input, event } = examples[key];
    expect(row()[key]).toBe(initial);
    expect(panel().draft[key]).toBe(initial);
    expect(panel().editing.flags.value[key]).toBe(false);
    enter(key, input, event);
    expect(panel().editing.flags.value[key]).toBe(true);
  }
  await state.savePanel(panel().key);
  const writes = () => asked.filter(({ method }) => method === 'PUT');
  expect(writes()).toHaveLength(1);
  await settle();
  for (const key of profileModelKeys) {
    const { saved, event } = examples[key];
    expect(writes()[0].body.doc[key]).toBe(saved);
    expect(row()[key]).toBe(saved);
    expect(panel().draft[key]).toBe(saved);
    enter(key, '', event);
    expect(panel().editing.flags.value[key]).toBe(true);
  }

  await state.savePanel(panel().key);
  expect(writes()).toHaveLength(2);
  for (const key of profileModelKeys) {
    expect(writes()[1].body.doc).not.toHaveProperty(key);
    expect(row()[key]).toBeUndefined();
    expect(panel().draft[key]).toBeUndefined();
  }
});
