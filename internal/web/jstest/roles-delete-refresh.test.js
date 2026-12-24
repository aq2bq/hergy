import { expect, test } from 'bun:test';
import { later, layout, serve, settle } from './page.js';

function role(name, place) {
  return {
    name, effective: place, summary: {},
    places: { [place]: { doc: { name, title: name, text: '## Work\n' }, text: '## Work\n', hash: 'role-hash', path: `roles/${name}.md` } },
  };
}

test('deleting a role removes its open row before headquarters choices are refreshed', async () => {
  const project = { path: '/work/alpha', name: 'alpha' };
  const shared = { global: true, list: { items: [role('shared', 'global')] } };
  history.replaceState({}, '', '/roles');
  layout('roles-data', {
    role: { items: [] }, team: { items: [] },
    hq: {
      projects: { mode: 'listed', current: project, projects: [project] },
      roles: [{ project, list: { items: [role('builder', 'project')] } }, shared],
    },
  });

  const refreshStarted = later();
  const refreshAnswer = later();
  serve((method, url) => {
    if (method === 'DELETE' && url.startsWith('/api/role/builder?')) return { items: [] };
    if (method === 'GET' && url === '/api/hq/roles') {
      refreshStarted.resolve();
      return refreshAnswer.promise;
    }
    return { problems: [] };
  });
  await import('../src/roles/main');
  const screen = await import('../src/roles/state');
  await settle();

  const deleted = screen.roles.value.find((row) => row.project?.saved?.name === 'builder');
  screen.pressToggle(deleted.uid);
  await settle();
  const row = () => document.querySelector(`.role[data-uid="${deleted.uid}"]`);
  expect(row()?.classList.contains('open')).toBe(true);

  const emptyRows = [];
  const unsubscribe = screen.roles.subscribe((rows) => {
    emptyRows.push(...rows.filter((item) => !item.markdown && !item.project && !item.global));
  });
  const deleting = screen.doDelete(deleted.uid, 'project');
  try {
    await refreshStarted.promise;
    await settle();
    expect(emptyRows).toEqual([]);
    expect(screen.roles.value.some((item) => item.uid === deleted.uid)).toBe(false);
    expect(screen.state.value.open.has(deleted.uid)).toBe(false);
    expect(row()).toBeNull();
    expect(document.querySelector('#rows').textContent).toContain('shared');
  } finally {
    refreshAnswer.resolve({ groups: [{ project, list: { items: [] }, assignable_roles: [] }, shared] });
    await deleting;
    unsubscribe();
  }
});
