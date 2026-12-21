import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, renameSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { hergyBin } from '../scripts/fixture.mjs';
import { test, expect } from './fixtures';
import { ready } from './helpers';
import { registerRunningTeam, receiveRunningPrompts, refreshFixtureAttempts } from './running-state';

test.use({ reads: 'teams' });

test('edit, apply and reset the figure of just one running team', async ({ app, page }, info) => {
  const source = path.join(app.proj, '.hergy/teams/core/team.yaml');
  const original = readFileSync(source, 'utf8');
  const tabs = ['alpha', 'beta'].map((label, i) => ({ label, tab_id: 't' + i, workspace_id: 'w1' }));
  const agents = tabs.flatMap(({ label, tab_id, workspace_id }) => {
    const plan = JSON.parse(execFileSync(hergyBin, ['up', 'core', '--as', label, '--dry', '--json', '--lang', 'ja'],
      { cwd: app.proj, env: { ...process.env, ...app.env }, encoding: 'utf8' }));
    registerRunningTeam(app, label, 'core');
    receiveRunningPrompts(app, label, plan.members, hergyBin);
    return plan.members.map(({ name }: { name: string }, i: number) => ({
      name, agent: 'claude', agent_status: 'idle', pane_id: tab_id + 'p' + i, tab_id, workspace_id,
    }));
  });
  const dir = path.join(app.work, 'rex');
  mkdirSync(dir, { recursive: true });
  for (const [name, rows] of Object.entries({ agents, tabs })) {
    const file = path.join(dir, name + '.json');
    writeFileSync(file + '.tmp', JSON.stringify({ result: { [name]: rows } }));
    renameSync(file + '.tmp', file);
  }

  refreshFixtureAttempts(app);

  await page.setViewportSize({ width: 1440, height: 960 });
  await page.goto(app.base + '/teams?open=core');
  await ready(page);
  const card = page.locator('.tdef[data-name=core]');
  const picker = card.locator('[data-act=figure-target]');
  const workers = card.locator('.cv-n.worker');
  await picker.selectOption('alpha');
  await card.locator('.cv-n.member[data-cv-n=lead]').click();
  await card.locator('[data-cv-act=w-add]').first().click();
  await card.locator('[data-cv-f=w-purpose]').fill('臨時の検証');
  await card.getByRole('button', { name: 'alpha に保存' }).click();
  await expect(card.locator('[data-act=reset-topology]')).toBeVisible();
  const apply = card.locator('[data-act=apply-team]');
  await expect(apply).toBeVisible();
  await page.screenshot({ path: info.outputPath('team.png') });
  await apply.click();
  const sheet = page.locator('.apl-sheet');
  await expect(sheet.locator('.apl-team')).toHaveCount(1);
  await expect(sheet.locator('.apl-m')).toHaveCount(1);
  await expect(sheet.locator('[data-apl-name=alpha-lead]')).toBeVisible();
  await expect(sheet.locator('.apl-what')).toContainText('臨時の検証');
  await sheet.locator('button.apl-x').click();

  await picker.selectOption('beta');
  await expect(workers).toHaveCount(2);
  await expect(apply).toHaveCount(0);
  await picker.selectOption('');
  await expect(workers).toHaveCount(2);
  await picker.selectOption('alpha');
  await expect(workers).toHaveCount(3);
  await card.locator('[data-act=reset-topology]').click();
  await page.locator('dialog.confirm .danger').click();
  await expect(workers).toHaveCount(2);
  await expect(card.locator('[data-act=reset-topology]')).toHaveCount(0);
  expect(readFileSync(source, 'utf8')).toBe(original);
});
