import { expect, spyOn, test } from 'bun:test';
import { serve, settle } from './page.js';

test('the board follows API rank and the browser collation for ties', async () => {
  history.replaceState({}, '', '/activity');
  document.body.innerHTML = '<div class="wrap"><div class="bar"></div><div id="list"></div></div><script id="activity-words" type="application/json">{}</script>';
  const item = (name, state, board_rank, seconds) => ({
    name, project: '', place: 'project',
    summary: { definition: name, state, board_rank, since: { seconds, at: 1000, lower: false } },
  });
  const responseOrder = [
    item('a-handed', 'handed', 1, 90),
    item('aaz', 'waiting-for-permission', 0, 80),
    item('zulu', 'waiting-for-permission', 0, 20),
    item('a-stalled', 'stalled', 2, 99),
    item('a-working', 'working', 3, 0),
  ];
  let items = responseOrder;
  serve((_method, url) => {
    if (url === '/api/activity') return { items, rex: { ok: true }, running: 5, waiting: 3 };
    if (url.startsWith('/api/activity/')) return { doc: { nodes: [], hired: [], question: '' } };
    return undefined;
  });
  const danish = new Intl.Collator('da');
  const localeCompare = spyOn(String.prototype, 'localeCompare').mockImplementation(function (other) {
    return danish.compare(String(this), other);
  });
  try {
    await import('../src/activity/main');
    await settle();
    expect([...document.querySelectorAll('.hq-tile')].map((node) => node.dataset.team)).toEqual([
      'zulu', 'aaz', 'a-handed', 'a-stalled', 'a-working',
    ]);
    items = responseOrder.map((team) => team.name === 'a-working'
      ? { ...team, summary: { ...team.summary, board_rank: -1 } }
      : team);
    const { refresh } = await import('../src/activity/state');
    await refresh();
    await settle();
    expect(document.querySelector('.hq-tile').dataset.team).toBe('a-working');
  } finally {
    localeCompare.mockRestore();
  }
});
