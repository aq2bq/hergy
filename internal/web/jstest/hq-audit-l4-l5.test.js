// r-1db7 L4 and L5: a team being started says 起動の途中 · 許可待ち on its tile,
// the way the 動き column does, and a waiting member whose question the screen
// cannot read says so rather than leaving the field empty.
import { expect, test } from 'bun:test';
import { serve, settle } from './page.js';

function layout() {
  document.body.innerHTML = '<div class="wrap"><div class="bar"></div><div id="tabs"></div><div id="list"></div></div>';
  const words = document.createElement('script');
  words.type = 'application/json';
  words.id = 'activity-words';
  words.textContent = '{}';
  document.body.appendChild(words);
}

test('a starting team and an unread question say what they are', async () => {
  history.replaceState({}, '', '/activity');
  layout();
  serve((method, url) => {
    if (url === '/api/activity?order=board') {
      return {
        items: [
          { name: 'migrate', project: '/work/alpha', project_name: 'alpha', workspace: { id: 'w1', label: '本体' }, summary: { definition: 'migrate', state: 'waiting-for-permission' } },
          { name: 'ledger', project: '/work/alpha', project_name: 'alpha', workspace: { id: 'w1', label: '本体' }, summary: { definition: 'ledger', state: 'waiting-for-permission' } },
        ],
        rex: { ok: true }, running: 2, waiting: 2,
      };
    }
    if (url === '/api/activity/migrate') {
      return { doc: { nodes: [{ name: 'builder', agent: 'migrate-builder', state: 'waiting-for-permission', at: null }], hired: [], question: 'Trust this folder?', reply_targets: [{ name: 'builder', agent: 'migrate-builder', pane: 'block:migrate', kind: 'permission', question: 'Trust this folder?' }] } };
    }
    if (url === '/api/activity/ledger') {
      // The server says this when it cannot read the question (r-1db7 L5); the
      // screen draws the words it is given and writes none of its own.
      return { doc: { nodes: [{ name: 'builder', agent: 'ledger-builder', state: 'waiting-for-permission', at: null }], hired: [], question: '聞いていることは、画面から読めませんでした', reply_targets: [{ name: 'builder', agent: 'ledger-builder', pane: 'block:ledger', kind: 'permission', question: '聞いていることは、画面から読めませんでした' }] } };
    }
    if (url === '/api/hq/running') {
      return {
        rex: { ok: true, text: '' },
        teams: [{
          team: 'migrate', definition: 'migrate', place: 'project', project: '/work/alpha', project_name: 'alpha',
          workspace: { id: 'w1', label: '本体' }, tab: { id: 't1', label: 'migrate' },
          members: [{ name: 'builder', agent: 'migrate-builder', live: true, state: 'waiting-for-permission' }],
          workers: [], waiting: ['builder'], starting: true,
        }, {
          team: 'ledger', definition: 'ledger', place: 'project', project: '/work/alpha', project_name: 'alpha',
          workspace: { id: 'w1', label: '本体' }, tab: { id: 't1', label: 'ledger' },
          members: [{ name: 'builder', agent: 'ledger-builder', live: true, state: 'waiting-for-permission' }],
          workers: [], waiting: ['builder'], starting: false,
        }],
      };
    }
    return undefined;
  });
  await import('../src/activity/main');
  await settle();

  expect(document.querySelector('.hq-tile[data-team="migrate"] .st').textContent).toBe('起動の途中 · 許可待ち');
  expect(document.querySelector('.hq-tile[data-team="ledger"] .st').textContent).toBe('許可待ち');
  expect(document.querySelector('.hq-tile[data-team="migrate"] .hq-wait .hq-question').textContent).toBe('Trust this folder?');
  expect(document.querySelector('.hq-tile[data-team="ledger"] .hq-wait .hq-question').textContent).toBe('聞いていることは、画面から読めませんでした');
});
