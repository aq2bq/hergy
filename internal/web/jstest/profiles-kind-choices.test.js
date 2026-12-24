import { expect, test } from 'bun:test';
import { layout, serve, settle } from './page.js';

test('profile buttons and new drafts follow the embedded choices', async () => {
  layout('profiles-data', { kindChoices: [{ name: 'first' }, { name: 'second' }, { name: 'future-agent' }] });
  serve(() => undefined);
  await import('../src/profiles/main');
  const state = await import('../src/profiles/state');
  const panel = state.addRow('project').panels[0];
  await settle();
  expect([...document.querySelectorAll('[data-f="kind"] button')].map((button) => [
    button.dataset.k, button.textContent, button.getAttribute('aria-pressed'),
  ])).toEqual([
    ['first', 'first', 'true'],
    ['second', 'second', 'false'],
    ['future-agent', 'future-agent', 'false'],
  ]);
  expect(state.kindChoicesFor(panel)).toEqual(['first', 'second', 'future-agent']);
  expect(state.classOf('second')).toBe('k-second');
  expect(state.classOf('future-agent')).toBe('k-future-agent');
  expect(state.classOf('custom')).toBe('');
  expect(panel.draft.kind).toBe('first');
  expect(panel.draft.args).toEqual(['--model', '']);
});
