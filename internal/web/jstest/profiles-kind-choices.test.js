import { expect, test } from 'bun:test';
import { layout } from './page.js';

test('profile buttons and new drafts follow the embedded choices', async () => {
  layout('profiles-data', { kindChoices: ['first', 'second', 'extra'] });
  const state = await import('../src/profiles/state');
  const panel = state.addRow('project').panels[0];
  expect(state.kindChoicesFor(panel)).toEqual(['first', 'second', 'extra']);
  expect(state.classOf('second')).toBe('k-second');
  expect(state.classOf('extra')).toBe('k-extra');
  expect(state.classOf('custom')).toBe('');
  expect(panel.draft.kind).toBe('first');
  expect(panel.draft.args).toEqual(['--model', '']);
});
