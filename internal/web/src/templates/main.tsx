// templates/main.tsx — チームテンプレートの画面の入口（webui-preact-design 4 章）。
//
// mount と、住所・帯への受け渡しだけを持つ。描くのは view.tsx（一覧・パネル・
// YAML）と canvas.tsx（トポロジー）、状態は state.ts の signal、押し込みは部品が
// 自分の onClick / onInput / onKeyDown から state.ts の関数を直接呼ぶ（依頼書 2）。
// ここも DOM を書かない（5 章 1）。
import { installWheel } from '../lib/page-position.js';
import { effect, render as draw } from '../lib/preact.js';
import { movePage } from '../lib/page-position.js';
import { setDirty } from '../lib/nav.js';
import {
  view, tabsEl, state, boot, take, dirty, lost, tellDirty, setStick, readAddress,
  narrow, thin,
} from './state.js';
import { Tabs, App } from './view.js';
import { mountCanvas, fitYboxes, fitFigures } from './canvas.js';

if (view) {
  // The page says what it is through window.hergyPage (nav.js reads it, 5 章 7).
  // settled turns true once the reads that follow the first frame have answered
  // (the roles, the HQ's roles and profiles, the first checks).
  const page = { screen: 'teams', dirty, lost, settled: false, take, tellDirty };
  Object.assign(window, { hergyPage: page });

  // The two trees the page holds stand where the server drew them, and stay
  // where they are: a signal they read draws them again (5 章 2).
  if (tabsEl) draw(<Tabs />, tabsEl);
  draw(<App />, view);

  mountCanvas(view);

  // The band's number is the list's own — it counts the templates that are
  // saved (spec-nav 1.1) — and its dot follows whether the files differ from
  // what the screen holds (nav.js 1.5).

  effect(() => { setDirty(dirty()); });

  let wasNarrow = narrow();
  let rt: ReturnType<typeof setTimeout> | undefined;
  window.addEventListener('resize', () => {
    clearTimeout(rt);
    rt = setTimeout(() => {
      setStick();
      if (narrow() !== wasNarrow) { wasNarrow = narrow(); thin.value = wasNarrow; }
      else { fitYboxes(); }
      fitFigures();
    }, 160);
  });
  // Where the save's band stands is a matter of where the page is, so the box
  // is capped again as the page moves (監査 R2). The work is left to one frame.
  let ft = false;
  window.addEventListener('scroll', () => {
    if (ft || state.value.tab !== 'list') return;
    ft = true;
    requestAnimationFrame(() => { ft = false; fitYboxes(); });
  }, { passive: true });
  // The back button comes back to the place the address names: the rows it
  // opens, the rule it opens and the file it chose are read again.
  window.addEventListener('popstate', () => { readAddress(); });

  boot().catch(() => {
    // A screen that could not read its documents draws what it has: the walk
    // says what is missing where it looks for it.
  }).finally(() => {
    // The address opened a row: bring the first one into the screen before the
    // page says it is settled, so nothing a person does is moved under it.
    const opened = view?.querySelector<HTMLElement>('.tdef.open');
    if (opened) movePage('openByURL', opened, { instant: true });
    page.settled = true;
  });
}

// The wheel over an input nobody is typing in sends the page (r-ddb7).
installWheel();
