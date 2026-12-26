import { expect, test } from 'bun:test';
import { later, layout, serve, settle } from './page.js';
import { island } from './teams-page.js';

test('switching running teams drops late answers and carries each unsaved figure independently', async () => {
  const data = island();
  const project = '/work';
  data.hq = { projects: { current: { path: project } } };
  layout('teams-data', data);
  const pending = [];
  serve((method, url) => {
    if (method === 'GET' && url.includes('&run=')) {
      const answer = later();
      pending.push(answer);
      return answer.promise;
    }
    return { problems: [] };
  });
  const s = await import('../src/templates/state');
  await s.boot();
  const parent = s.byName('core');
  const choose = (team) => s.chooseFigure(parent, { team, project });
  const answer = (hash) => ({ hash, doc: data.team.items[0].places.project.doc, text: 'yaml' });
  const first = choose('a'), second = choose('b');
  pending[1].resolve(answer('b'));
  await second;
  pending[0].resolve(answer('a'));
  await first;
  expect(s.activeFigure(parent).run).toBe('b');
  expect(s.runRow(parent, 'a')).toBeUndefined();
  const add = (purpose) => s.activeFigure(parent).editing.act([{ kind: 'addWorker', from: 'lead', purpose, profile: 'coder' }]);
  add('for-b');
  const back = choose('a');
  pending[2].resolve(answer('a'));
  await back;
  add('for-a');
  const carried = s.take();
  expect(carried.resources).toHaveLength(2);
  expect(parent.editing.team.dirty.value).toBe(false);
  for (const name of ['a', 'b']) s.runRow(parent, name).editing.replaceOperations([]);
  s.restore(carried);
  pending[4].resolve(answer('a'));
  pending[3].resolve(answer('b'));
  await settle();
  for (const name of ['a', 'b']) {
    expect(s.runRow(parent, name)?.draft.value.workers.at(-1).purpose).toBe('for-' + name);
  }
});
