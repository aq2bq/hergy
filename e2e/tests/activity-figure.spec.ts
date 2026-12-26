// ACTIVITY-FIGURE checks the packed labels in a real browser at both requested
// viewport widths, and saves each view for visual comparison (r-8b04).
import { test, expect } from './fixtures';

const members = [
  { name: 'lead', agent: 'large-lead', state: 'working', at: null, doing: '設計を読む' },
  { name: 'webui-design', agent: 'large-webui-design', state: 'idle', at: null },
  { name: 'long-reviewer', agent: 'large-long-reviewer', state: 'waiting-for-permission', at: null },
  { name: 'qa', agent: 'large-qa', state: 'not-running', at: null },
];
const workers = [
  { name: 'impl-b', from: 'lead', state: 'working' },
  { name: 'impl-a', from: 'lead', state: 'working' },
  { name: 'inv-b', from: 'webui-design', state: 'working' },
  { name: 'template-image', from: 'webui-design', state: 'idle' },
  { name: 'html-mail', from: 'long-reviewer', state: 'working' },
  { name: 'listing', from: 'long-reviewer', state: 'working' },
  { name: 'rules-audit', from: 'lead', state: 'working' },
  { name: 'api-contracts', from: 'lead', state: 'idle' },
  { name: 'prompt-review', from: 'webui-design', state: 'working' },
  { name: 'visual-regression', from: 'lead', state: 'working' },
];
const turns = [['human', 'lead'], ['lead', 'webui-design'], ['webui-design', 'long-reviewer'], ['qa', 'lead']];

test.use({ reads: 'activity' });

test('the activity tile and its actions fit at 1440 and 760 pixels', async ({ page, app }, testInfo) => {
  const team = {
    name: 'large', project: app.proj, project_name: 'fixture',
    summary: { definition: 'large', state: 'working' },
  };
  await page.route('**/api/**', async (route) => {
    const pathname = new URL(route.request().url()).pathname;
    let body: unknown = {};
    if (pathname === '/api/activity') body = { items: [team], rex: { ok: true, text: '' }, running: 1, waiting: 0 };
    else if (pathname === '/api/activity/large') body = { doc: { nodes: members, hired: workers, question: '' } };
    else if (pathname === '/api/hq/teams') body = {
      groups: [{
        project: { path: app.proj, name: 'fixture' },
        list: { items: [{ name: 'large', effective: 'project', places: { project: { doc: {
          members: members.map(({ name }) => ({ name })), workers: [], turns: turns.map(([from, to]) => ({ from, to })),
        } } } }] },
      }],
    };
    else if (pathname === '/api/hq/projects') body = { mode: 'listed', current: { path: app.proj, name: 'fixture' }, projects: [{ path: app.proj, name: 'fixture', listed: true, definitions: 1 }], global: { definitions: 0 } };
    else if (pathname === '/api/hq/running') body = { rex: { ok: true, text: '' }, teams: [] };
    else if (pathname === '/api/hq/workspaces') body = { workspaces: [] };
    else if (['/api/hq/teams', '/api/hq/roles', '/api/hq/profiles'].includes(pathname)) body = { groups: [] };
    else if (pathname === '/api/apply/count') body = { count: 0 };
    else if (pathname === '/api/apply') body = { rex: { ok: true, text: '' }, count: 0, teams: [] };
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
  });

  await page.goto(`${app.base}/activity`);
  await expect(page.locator('.hq-tile[data-team="large"] svg.packed')).toBeVisible();
  await expect(page.locator('.hq-detail')).toHaveCount(0);
  await expect(page.locator('.hq-tile[data-team="large"] .wkr')).toHaveCount(10);
  await expect(page.locator('.hq-tile[data-team="large"] .wk-stem')).toHaveCount(3);
  await expect(page.locator('.hq-tile[data-team="large"] .wk-branch')).toHaveCount(10);
  await page.evaluate(() => document.fonts.ready.then(() => true));

  const tree = await page.locator('.hq-tile svg.packed').evaluate((svg) => {
    const stems = [...svg.querySelectorAll<SVGPathElement>('.wk-stem')];
    return {
      startsAtMember: stems.every((stem) => {
        const owner = stem.closest('.hq-column');
        const memberDot = owner?.querySelector<SVGCircleElement>('.hq-n:not(.wkr) .dot');
        const [x, startY] = stem.getAttribute('d')!.match(/-?\d+(?:\.\d+)?/g)!.map(Number);
        return x === Number(memberDot?.getAttribute('cx'))
          && startY === Number(memberDot?.getAttribute('cy')) + 11;
      }),
      branchesEndAtWorker: [...svg.querySelectorAll<SVGPathElement>('.wk-branch')].every((branch) => {
        const owner = branch.closest('.hq-column');
        const worker = [...(owner?.querySelectorAll<SVGGElement>('.wkr') || [])]
          .find((node) => node.getAttribute('data-owner') === branch.getAttribute('data-owner')
            && node.querySelector('title')?.textContent?.startsWith(`${branch.getAttribute('data-worker')} ·`));
        const [, y, endX] = branch.getAttribute('d')!.match(/-?\d+(?:\.\d+)?/g)!.map(Number);
        const dot = worker?.querySelector<SVGCircleElement>('.dot');
        return y === Number(dot?.getAttribute('cy')) && endX === Number(dot?.getAttribute('cx')) - 6;
      }),
      labelsStartAtText: [...svg.querySelectorAll<SVGTextElement>('.hq-n text.left')]
        .every((label) => getComputedStyle(label).textAnchor === 'start'),
    };
  });
  expect(tree.startsAtMember).toBe(true);
  expect(tree.branchesEndAtWorker).toBe(true);
  expect(tree.labelsStartAtText).toBe(true);

  for (const width of [1440, 760]) {
    await page.setViewportSize({ width, height: 1000 });
    const tile = page.locator('.hq-tile svg.packed');
    await expect(tile).toBeVisible();
    await expect(page.locator('.hq-tile .hq-tactions a')).toHaveText('チームテンプレートを開く');
    await expect(page.locator('.hq-tile .hq-tactions [data-hq="stop"]')).toHaveText('チームインスタンスを終了する…');

    const overlaps = await tile.evaluate((svg) => {
      const rects = [...svg.querySelectorAll('text[data-label-width]')].map((label) => {
        const rect = label.getBBox();
        return { text: label.textContent, row: label.getAttribute('data-label-row'), x: rect.x, y: rect.y, right: rect.x + rect.width, bottom: rect.y + rect.height };
      });
      const found: string[] = [];
      for (let i = 0; i < rects.length; i++) for (let j = i + 1; j < rects.length; j++) {
        const a = rects[i], b = rects[j];
        if (a.x < b.right && a.right > b.x && a.y < b.bottom && a.bottom > b.y) found.push(`${a.text} / ${b.text}`);
      }
      return found;
    });
    expect(overlaps).toEqual([]);
    const widths = await page.evaluate(() => ({
      screen: document.documentElement.scrollWidth,
      actions: document.querySelector('.hq-tactions').getBoundingClientRect().width,
      tile: document.querySelector('.hq-tile').getBoundingClientRect().width,
    }));
    expect(widths.screen).toBeLessThanOrEqual(width);
    expect(widths.actions).toBeLessThanOrEqual(widths.tile);
    await page.screenshot({ path: testInfo.outputPath(`activity-figure-${width}.png`), fullPage: true });
  }
});
