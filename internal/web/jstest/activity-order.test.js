import { expect, spyOn, test } from 'bun:test';
import { serve, settle } from './page.js';

test('the board follows API rank and the browser collation for ties', async () => {
  history.replaceState({}, '', '/activity');
  document.body.innerHTML = '<div class="wrap"><div class="bar"></div><div id="list"></div></div><script id="activity-words" type="application/json">{}</script>';
  const item = (name, state, board_rank, seconds) => ({
    name, project: '', place: 'project',
    summary: { definition: name, state, board_rank, since: { seconds, at: 1000, lower: false } },
  });
  const waiting = item('z-waiting', 'waiting-for-team', 3, 240);
  waiting.summary.turn = { holder: '@audit', text: 'handed to @audit (from lead)' };
  const responseOrder = [
    item('a-handed', 'handed', 1, 90),
    item('aaz', 'waiting-for-permission', 0, 80),
    item('zulu', 'waiting-for-permission', 0, 20),
    item('a-stalled', 'stalled', 2, 99),
    waiting,
    item('a-working', 'working', 3, 0),
  ];
  let items = responseOrder;
  serve((_method, url) => {
    if (url === '/api/activity') return { items, rex: { ok: true }, running: 6, waiting: 3 };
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
      'zulu', 'aaz', 'a-handed', 'a-stalled', 'a-working', 'z-waiting',
    ]);
    const card = document.querySelector('[data-team="z-waiting"]');
    expect(card.querySelector('.st.team-wait').textContent).toBe('別のチームの返事待ち');
    expect(card.querySelector('.hq-tl').textContent).toContain('4 分');
    expect(card.querySelector('[data-role="turn"]').textContent).toContain('@audit');
    expect(card.querySelector('.hq-why')).toBeNull();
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
