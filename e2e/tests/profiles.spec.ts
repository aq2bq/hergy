// PROFILES-P1, PROFILES-P11, PROFILES-C1 and PROFILES-ADB6 — walked in a
// browser. Only what the browser alone can see is compared here (d-3e43): the
// row a person presses opens inside the view (d-d475), the box that rewrites the
// people using a renamed profile is ticked from the start, a person's chip puts
// the cursor on the person's row of the assign tab, the YAML text a person
// types is still theirs after the check answered, and the delete of a profile
// goes through whatever shape the file wrote profiles: in (ac-adb6).
import { test, expect } from './fixtures';
import { readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { hergyBin } from '../scripts/fixture.mjs';

test.use({ reads: 'profiles' });

const row = (name: string) => `#rows .row[data-name="${name}"]`;

test('PROFILES-P1 rows open in place', async ({ page, app }) => {
  await page.goto(`${app.base}/profiles`);
  // Both layers hold this name; this test edits the project's profile.
  const profile = page.locator(`${row('sonnet-fast')}:not([data-group="global"])`);
  await profile.locator('.sum').click();
  await expect(profile.locator('.detail')).toBeVisible();
  await expect(profile.locator('.detail')).toBeInViewport();

  await page.goto(`${app.base}/profiles?open=sonnet-fast`);
  const panel = profile.locator('.panel[data-file=project]');
  await panel.locator('[data-f=name]').fill('sonnet-5.5');
  await expect(panel.locator('.rename')).toBeVisible();
  await expect(panel.locator('.rename input')).toBeChecked();
});

test('PROFILES-P11 usage jumps', async ({ page, app }) => {
  await page.goto(`${app.base}/profiles?open=opus-plan`);
  await page.locator(`${row('opus-plan')}[data-group="global"] .uchip`).first().click();
  await expect(page.locator('.team[data-g=core] .arow[data-k="m-0"]')).toHaveClass(/(^|\s)flash(\s|$)/);
  await expect.poll(() => page.evaluate(() =>
    document.activeElement?.closest('.arow')?.getAttribute('data-k'),
  )).toBe('m-0');
});

test('PROFILES-C1 typing in the YAML tab survives the check, and the save writes it', async ({ page, app }) => {
  // The check answers after typing. Its redraw must keep the typed text and
  // caret; an error closes the save only when that check has answered. Revert
  // restores the file, and a valid edit must still save (PROFILES-C1).
  await page.goto(`${app.base}/profiles/yaml`);
  const editor = page.locator('.yed').first();
  const field = editor.locator('.ytext');
  const save = editor.locator('[data-act=yaml-save]');
  await expect(editor.locator('.vlist .vhead')).toBeVisible();
  const file = await editor.locator('.path').textContent();
  const before = await field.inputValue();
  const typed = 'profiles:\n  x: [\n';

  await field.fill(typed);
  await expect(save, 'the check must close the save over an invalid draft').toBeDisabled();
  await expect(field, 'the check must not replace the typed text').toHaveValue(typed);
  await expect(editor.locator('.vitem').first(), 'the check must show the text problem').toBeVisible();
  await editor.locator('.vitem').first().click();
  await expect.poll(() => field.evaluate((element) => {
    const input = element as HTMLTextAreaElement;
    return input.value.slice(0, input.selectionStart).split('\n').length;
  }), { message: 'pressing the problem must move the caret to its line' }).toBe(2);

  await editor.locator('[data-act=yaml-revert]').click();
  await expect(field, 'revert must restore the file text').toHaveValue(before);
  await field.fill(`${before}\n# a line the check takes\n`);
  await save.click();
  await expect(editor.locator('.ok'), 'the save must confirm it wrote the edit').toHaveText('保存しました');
  expect(readFileSync(path.join(app.proj, file!), 'utf8').endsWith('# a line the check takes\n')).toBe(true);
});

test('PROFILES-ADB6 a profile is deleted from a file hergy could not rewrite', async ({ page, app }) => {
  // ac-adb6, r-430b: the master deleted a profile and hergy stopped with its own
  // bug, so the profile stayed. The file wrote profiles: in a shape the line edit
  // could not take an entry out of: the only profile of a block mapping (the
  // lines left a bare `profiles:`, which reads as a null value and not as the
  // empty mapping the delete means), and a flow mapping on the key's own line
  // (the entry stands on the line the key stands on, so the line edit took the
  // key's line). Both deletes go through, and the file keeps every line the
  // delete did not have to change.
  const file = path.join(app.proj, '.hergy', 'profiles.yaml');
  const cases = [
    { name: 'adb6-one', text: 'version: 1\nprofiles:\n  adb6-one:\n    kind: claude\n', want: 'version: 1\nprofiles: {}\n' },
    { name: 'adb6-doc', text: '---\nversion: 1\nprofiles:\n  adb6-doc:\n    kind: claude\n', want: '---\nversion: 1\nprofiles: {}\n' },
    { name: 'adb6-flow', text: 'version: 1\nprofiles: {adb6-flow: {kind: claude}, adb6-keep: {kind: codex}}\n', want: 'version: 1\nprofiles: {adb6-keep: {kind: codex}}\n' },
  ];
  for (const one of cases) {
    writeFileSync(file, one.text, 'utf8');
    await page.goto(`${app.base}/profiles?open=${one.name}`);
    const panel = `${row(one.name)} .panel[data-file=project]`;
    await page.locator(`${panel} [data-act=del]`).click();
    const answer = page.waitForResponse((r) => r.request().method() === 'DELETE' && r.url().includes(`/api/profile/${one.name}`));
    await page.locator('.confirm .btn.danger.solid').click();
    const res = await answer;
    if (res.status() !== 200) {
      throw new Error(`the delete of ${one.name} was refused (${res.status()}): ${await res.text()}`);
    }
    if (readFileSync(file, 'utf8') !== one.want) {
      throw new Error(`the delete of ${one.name} wrote ${JSON.stringify(readFileSync(file, 'utf8'))}`);
    }
    await expect(page.locator(row(one.name))).toHaveCount(0);
  }
});

test('PROFILES-MODELS keeps model inputs usable while suggestions are unavailable', async ({ page, app }) => {
  const file = path.join(app.proj, '.hergy', 'profiles.yaml');
  const before = `version: 1
profiles:
  model-probe:
    kind: codex
    args: [-m, old-model, -c, model_reasoning_effort=high, -c, service_tier=fast, -c, features.fast_mode=true]
  custom-agent:
    kind: gemini
    args: [--model, manual]
  effort-probe:
    kind: opencode
    args: [--standalone]
`;
  writeFileSync(file, before, 'utf8');
  let answerSuggestions!: () => void;
  const released = new Promise<void>((resolve) => { answerSuggestions = resolve; });
  await page.route('**/api/profile/model-options/**', async (route) => {
    if (route.request().url().includes('/codex')) await released;
    await route.fulfill({ json: { unavailable: true } });
  });
  try {
    await page.goto(`${app.base}/profiles?open=model-probe`);
    const panel = page.locator(`${row('model-probe')} .panel`);
    await expect(panel.getByLabel('モデル', { exact: true })).toHaveValue('old-model');
    await expect(panel.getByLabel('推論の強さ', { exact: true })).toHaveValue('high');
    await expect(panel.getByLabel('高速モード', { exact: true })).toHaveValue('on');
    if (readFileSync(file, 'utf8') !== before) throw new Error('opening the profile changed the file');

    await panel.getByLabel('モデル', { exact: true }).fill('custom-model');
    await panel.getByLabel('高速モード', { exact: true }).selectOption('off');
    answerSuggestions();
    await expect(panel.getByText('候補を取得できませんでした')).toBeVisible();
    await panel.getByRole('button', { name: '保存', exact: true }).click();
    await expect(panel.getByText('保存しました')).toBeVisible();
    const written = readFileSync(file, 'utf8');
    for (const expected of ['model: custom-model', 'effort: high', 'fast: false']) {
      if (!written.includes(expected)) throw new Error(`saved YAML is missing ${expected}`);
    }

    await page.locator(`${row('custom-agent')} .sum`).click();
    const custom = page.locator(`${row('custom-agent')} .panel`);
    await expect(custom.locator('[data-f=arg]').first()).toHaveValue('--model');
    await expect(custom.locator('[data-f=model], [data-f=effort], [data-f=fast]')).toHaveCount(0);

    await page.locator(`${row('effort-probe')} .sum`).click();
    const openCode = page.locator(`${row('effort-probe')} .panel`);
    await expect(openCode.getByLabel('推論の強さ', { exact: true })).toBeDisabled();
    await expect(openCode.getByText('モデルを指定すると選べます')).toBeVisible();
    await openCode.getByLabel('モデル', { exact: true }).fill('provider/model');
    await expect(openCode.getByLabel('推論の強さ', { exact: true })).toBeEnabled();
    await expect(openCode.getByLabel('高速モード', { exact: true })).toHaveCount(0);
  } finally {
    answerSuggestions();
  }
});


test('PROFILES-NEW a new global profile starts with the model entered in its field', async ({ page, app }) => {
  await page.goto(`${app.base}/profiles`);
  await page.locator('[data-act=new][data-place=global]').click();
  const panel = page.locator('.row.open .panel[data-file=global]');
  await expect(panel.locator('[data-f=arg]')).toHaveCount(0);
  await panel.locator('[data-f=name]').fill('new-model');
  await panel.getByLabel('モデル', { exact: true }).fill('opus');
  await panel.getByRole('button', { name: '保存', exact: true }).click();
  await expect(panel.getByText('保存しました')).toBeVisible();

  const team = path.join(app.proj, '.hergy', 'teams', 'core', 'team.yaml');
  writeFileSync(team, readFileSync(team, 'utf8').replace('profile: sonnet-fast', 'profile: new-model'));
  const shown = execFileSync(hergyBin, ['show', 'core'], {
    cwd: app.proj, env: { ...process.env, ...app.env }, encoding: 'utf8',
  });
  const line = shown.split('\n').find((line) => line.trimStart().startsWith('args: --model opus') &&
    !line.includes('opus-'));
  expect(line?.trimStart()).toBe('args: --model opus');
  console.log(`PROFILES-NEW effective ${line?.trim()}`);
});

test('PROFILES-LIST shows and finds the model before and after migration', async ({ page, app }, info) => {
  const file = path.join(app.proj, '.hergy', 'profiles.yaml');
  writeFileSync(file, `version: 1
profiles:
  display-probe:
    kind: claude
    args: [--model, model-before, --effort, high, --settings, '{"fastMode":false}', --verbose]
`);
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto(`${app.base}/profiles`);
  const profile = page.locator(row('display-probe'));
  const summary = profile.locator('.sum');
  const assertSummary = async (model: string) => {
    await expect(summary.locator('.model-name')).toHaveText(model);
    await expect(summary.locator('.c-model')).toContainText('推論 high');
    await expect(summary.locator('.c-model')).toContainText('高速 オフ');
    await expect(summary.locator('.c-args')).toHaveText('--verbose');
  };
  const assertSearch = async (model: string) => {
    const field = page.locator('#hq-q');
    if (!await field.isVisible()) await page.getByRole('button', { name: '探す', exact: true }).click();
    await field.fill(model);
    await expect(page.getByRole('listbox', { name: '探した結果' }).getByRole('option', { name: /display-probe/ }))
      .toContainText(model);
    await field.press('Escape');
  };

  await assertSummary('model-before');
  await page.screenshot({ path: info.outputPath('profiles-before.png') });
  await assertSearch('model-before');
  await page.locator('#q').fill('model-before');
  await expect(profile).toBeVisible();
  await page.locator('#q').fill('');

  const save = profile.getByRole('button', { name: '保存', exact: true });
  const toggle = summary.locator('button.chev');
  await toggle.click();
  await save.click();
  await expect(profile.getByText('保存しました')).toBeVisible();
  await toggle.click();
  await assertSummary('model-before');
  await page.screenshot({ path: info.outputPath('profiles-after.png') });

  await toggle.click();
  await profile.getByLabel('モデル', { exact: true }).fill('model-after');
  await save.click();
  await expect(profile.getByText('保存しました')).toBeVisible();
  await assertSummary('model-after');
  await assertSearch('model-after');
});

test('PROFILES-PICK chooses from all candidates and keeps related settings during edits', async ({ page, app }) => {
  writeFileSync(path.join(app.proj, '.hergy', 'profiles.yaml'), `version: 1
profiles:
  pick-codex:
    kind: codex
    model: alpha
    effort: high
    fast: true
  pick-opencode:
    kind: opencode
    model: provider/one
    effort: high
`);
  await page.route('**/api/profile/model-options/codex', (route) => route.fulfill({ json: {
    models: [
      { name: 'alpha', fast: true, efforts: ['low', 'high'] },
      { name: 'alpha-pro', fast: true, efforts: ['low', 'high'] },
      { name: 'slow', efforts: ['low', 'high'] },
    ],
  } }));
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(`${app.base}/profiles?open=pick-codex`);
  const codex = page.locator(`${row('pick-codex')} .panel`);
  const model = codex.getByLabel('モデル', { exact: true });
  const effort = codex.getByLabel('推論の強さ', { exact: true });
  const fast = codex.getByLabel('高速モード', { exact: true });
  const modelChoices = codex.getByLabel('モデルの候補', { exact: true });
  const effortChoices = codex.getByLabel('推論の強さの候補', { exact: true });
  const save = codex.getByRole('button', { name: '保存', exact: true });
  await expect(model).toHaveValue('alpha');
  await expect(effort).toHaveValue('high');
  await expect(fast).toHaveValue('on');
  await expect(modelChoices).toHaveValue('');
  await expect(modelChoices.locator('option')).toHaveText(['候補から選ぶ', 'alpha', 'alpha-pro', 'slow']);
  await expect(effortChoices.locator('option')).toHaveText(['候補から選ぶ', 'low', 'high']);

  await model.focus();
  await page.keyboard.press('Tab');
  await expect(modelChoices).toBeFocused();
  await page.keyboard.press('s');
  await expect(model).toHaveValue('slow');
  await expect(fast).toHaveValue('on');
  await expect(fast).toBeEnabled();
  await expect(fast).toHaveAttribute('aria-invalid', 'true');
  await expect(codex.getByText('このモデルは高速モードに対応していません')).toBeVisible();
  await expect(save).toBeDisabled();
  for (const control of [modelChoices, effortChoices, fast]) {
    const rect = await control.boundingBox();
    expect(rect).not.toBeNull();
    expect(rect!.x).toBeGreaterThanOrEqual(0);
    expect(rect!.x + rect!.width).toBeLessThanOrEqual(390);
  }
  await expect(fast).toHaveCSS('appearance', 'auto');

  await model.fill('alpha');
  await model.press('End');
  await model.pressSequentially('-pro');
  await expect(model).toHaveValue('alpha-pro');
  await expect(fast).toHaveValue('on');
  await effortChoices.focus();
  await page.keyboard.press('l');
  await expect(effort).toHaveValue('low');
  await model.fill('manual-model');
  await expect(model).toHaveValue('manual-model');
  await save.click();
  await expect(codex.getByText('保存しました')).toBeVisible();

  const openCode = page.locator(row('pick-opencode'));
  await openCode.locator('.sum').click();
  const openCodeModel = openCode.getByLabel('モデル', { exact: true });
  const openCodeEffort = openCode.getByLabel('推論の強さ', { exact: true });
  await openCodeModel.clear();
  await expect(openCodeEffort).toHaveValue('high');
  await expect(openCode.getByRole('button', { name: '保存', exact: true })).toBeDisabled();
  await openCodeModel.fill('provider/two');
  await expect(openCodeEffort).toHaveValue('high');
  await openCode.getByRole('button', { name: '保存', exact: true }).click();
  await expect(openCode.getByText('保存しました')).toBeVisible();
});
