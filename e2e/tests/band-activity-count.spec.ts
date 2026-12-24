import { writeFixtureFile } from '../scripts/fixture.mjs';
import { test, expect } from './fixtures';
import { ready } from './helpers';
import { existsSync, readFileSync } from 'node:fs';
import path from 'node:path';

// r-ea17, ac-9b66: the band's アクティビティ and 待ち are the activity screen's
// tiles and waiting rows, on all four screens, and they follow a team that ends
// without the page being read again (the headquarters' own ten-second reading).
test.use({ reads: 'activity' });

// Close the team's registered blocks across all of its windows. Leave the
// registration in place so the next reading has to observe that the panes ended.
function endTeam(work: string, state: string, team: string): void {
  const file = path.join(state, 'hergy', 'teams', team + '.json');
  const saved = JSON.parse(readFileSync(file, 'utf8')) as { rex_attempts: Record<string, { block_id: string }> };
  const blocks = Object.values(saved.rex_attempts).map(attempt => attempt.block_id);
  const layout = path.join(work, 'rex', 'created.json');
  const changes = (existsSync(layout) ? JSON.parse(readFileSync(layout, 'utf8')) : {}) as { Closed?: string[] };
  changes.Closed = [...(changes.Closed ?? []), ...blocks];
  writeFixtureFile(layout, JSON.stringify(changes));
}

test('the band is the activity screen, and it follows a team that ends', async ({ page, app }) => {
  const band = {
    running: () => page.locator('.screens .scr[data-screen="activity"] .n').textContent(),
    waiting: () => page.locator('.screens .scr[data-screen="activity"] .wait').textContent(),
  };
  const tiles = () => page.locator('.hq-tile[data-team]');
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${app.base}/activity`); await ready(page);
  const running = await tiles().count();
  // Each waiting member appears once in its team card; 待ち N reads the same.
  const waiting = await page.locator('.hq-tile .hq-wait').count();
  await expect.poll(band.running).toBe(String(running));
  await expect.poll(band.waiting).toBe(`待ち ${waiting}`);

  // The same two numbers on the other three screens.
  for (const screen of ['teams', 'roles', 'profiles']) {
    await page.goto(`${app.base}/${screen}`); await ready(page);
    await expect.poll(band.running).toBe(String(running));
    await expect.poll(band.waiting).toBe(`待ち ${waiting}`);
  }

  // One team ends behind the screen. The page is not read again: the
  // headquarters' own re-reading carries the number in within ten seconds.
  await page.goto(`${app.base}/activity`); await ready(page);
  endTeam(app.work, app.state, 'research');
  await expect.poll(band.running, { timeout: 15_000 }).toBe(String(running - 1));
  await expect.poll(() => tiles().count(), { timeout: 15_000 }).toBe(running - 1);
  for (const screen of ['teams', 'roles', 'profiles']) {
    await page.goto(`${app.base}/${screen}`); await ready(page);
    await expect.poll(band.running).toBe(String(running - 1));
  }
});
