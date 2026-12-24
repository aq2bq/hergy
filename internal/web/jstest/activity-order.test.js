import { expect, test } from 'bun:test';
import { serve, settle } from './page.js';

test('the board puts permission waits first and keeps name order within a state', async () => {
  history.replaceState({}, '', '/activity');
  document.body.innerHTML = '<div class="wrap"><div class="bar"></div><div id="list"></div></div><script id="activity-words" type="application/json">{}</script>';
  const item = (name, state, seconds) => ({
    name, project: '', place: 'project',
    summary: { definition: name, state, since: { seconds, at: 1000, lower: false } },
  });
  const apiOrder = [
    item('a-handed', 'handed', 90),
    item('a-z', 'waiting-for-permission', 80),
    item('a_zzz', 'waiting-for-permission', 20),
    item('a-stalled', 'stalled', 99),
    item('a-working', 'working', 0),
  ];
  serve((_method, url) => {
    if (url === '/api/activity') return { items: apiOrder, rex: { ok: true }, running: 5, waiting: 3 };
    if (url.startsWith('/api/activity/')) return { doc: { nodes: [], hired: [], question: '' } };
    return undefined;
  });
  await import('../src/activity/main');
  await settle();
  expect([...document.querySelectorAll('.hq-tile')].map((node) => node.dataset.team)).toEqual([
    'a_zzz', 'a-z', 'a-handed', 'a-stalled', 'a-working',
  ]);
});
