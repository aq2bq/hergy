import { expect, test } from 'bun:test';
import { layout } from './page.js';

test('profile buttons, other kinds and new drafts follow the embedded choices', async () => {
  layout('profiles-data', {
    kindChoices: [
      { name: 'first', quick: true },
      { name: 'second', quick: true },
      { name: 'extra', quick: false },
    ],
  });
  const state = await import('../src/profiles/state');
  expect(state.QUICK_KINDS).toEqual(['first', 'second']);
  expect(state.otherKinds()).toEqual(['extra']);
  expect(state.classOf('second')).toBe('k-second');
  expect(state.classOf('extra')).toBe('');
  expect(state.addRow('project').panels[0].draft.kind).toBe('first');
});
