// lib/hq.js — 本部の帯と欄（n-7f3c、モデルは d-73fc、画面は d-8a45）。module の入口。
//
// この 1 本が持つもの:
//   - 帯の「プロジェクト N」と、その欄（並べる・外す・候補・パスで並べる）
//   - 帯の「探す」（/ キー）。並べたプロジェクトとグローバルのチーム・
//     ワークスペース・メンバー・ロール・規則・プロファイルを一度に探す
//   - チームテンプレートの一覧の「動き」の欄（起動のボタン・動いている・終了する）と、
//     起動・起動している・終了するの欄
//   - 動いているチームの読み。一覧とアクティビティは、この読みから同じ状態を出す
//
// データはすべて本部の API（/api/hq/…）から読む。文はこの画面が持ち、状態の名
// （answer、blocked、…）はサーバのものをそのまま使う。
//
// 中身は 4 つに分かれている: lib/hq/state.js（読みと状態）、lib/hq/figure.js
// （チームの図の部品）、lib/hq/run.js（一覧の「動き」の欄）、lib/hq/sheets.js
// （欄と探す欄）。画面はここから import して読む。
import {
  st, setRunning, projectName, runningInstance, templateOf, bandActivity,
  readAll, readCore, readGroups, readRunning, startReads,
} from './hq/state.js';
import { parseOpen, readOpen, token, writeOpen } from './address.js';
import { RunCell } from './hq/run.js';
import {
  closeSheet, projectsSheet, startSheet, stopSheet, mountSearch, moveSel,
  resetSearch, searchHook, sheetOpen, searchBoxOpen, closeBox,
} from './hq/sheets.js';
import { InstanceFigure } from './hq/figure.js';

declare global {
  interface Window {
    hergyHQSearch?: unknown;
  }
}

// ---- 押す（画面から出るもの） -------------------------------------------
// The lists' start button and 終了する are the parts' own presses now (lib/hq/run.js,
// activity/board.js). The band's プロジェクト N is the server's markup, written
// once, so this part answers that one button where it stands.
document.querySelectorAll('[data-hq="projects"]').forEach((b) => {
  b.addEventListener('click', (e) => { e.preventDefault(); projectsSheet(); });
});

// The sheet closes when a person presses outside it; the search's box closes the
// same way (spec 3 章).
document.addEventListener('click', (e) => {
  if (!(e.target instanceof Element)) return;
  // A press inside the sheet is read from the path the press took: a 取り消す
  // that takes its own notice away is still a press in the sheet (d-aeeb). A
  // notice that lost its row stands in the shared place below the band and is
  // still the sheet's own press, not one outside it (d-2cb2).
  const path = e.composedPath();
  const inside = (selector: string): boolean => path.some((one) => one instanceof Element && one.matches(selector));
  // The shared confirmation is a dialog of its own: a press in it is not a
  // press outside the sheet behind it (r-d480).
  if (sheetOpen() && !inside('.hq-sheet') && !inside('[data-hq]') && !inside('.confirm') && !inside('.undo-fallback')) closeSheet();
  if (searchBoxOpen() && !inside('.hq-sr, .hq-search')) closeBox();
});

// The search's keys (spec 3 章): "/" from anywhere outside a field, Esc closes,
// the arrows walk the rows, Enter goes to the chosen one.
document.addEventListener('keydown', (e) => {
  if (!(e.target instanceof Element)) return;
  if (e.key === 'Escape' && sheetOpen() && !document.querySelector('.confirm')) { closeSheet(); return; }
  if (e.key === 'Escape' && searchBoxOpen()) { resetSearch(); return; }
  if (e.key === '/' && !e.target.closest('input, textarea, select, [contenteditable]')) {
    const q = document.getElementById('hq-q');
    if (q) { e.preventDefault(); showSearch(true); }
    return;
  }
  if (!searchBoxOpen() || !e.target.closest('.hq-search')) return;
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); moveSel(e.key === 'ArrowDown' ? 1 : -1); }
  if (e.key === 'Enter') {
    const pick = searchHook().shown[searchHook().sel];
    if (pick) location.href = pick;
  }
});

// A test hook, the way the other screens carry one: what the search has on show,
// so a walk of the screens can tell a key that did not land from one that did.
window.hergyHQSearch = searchHook;

// ---- 立ち上げ -----------------------------------------------------------
// The page's band is written by the server; the reading keeps its numbers right
// (spec 2 章). The first reading runs now, the groups when a search is opened
// (the activity screen needs them for the figures' turns), and the ten-second one
// while the page is looked at.
readCore().then(() => {
  // The groups a search reads are read when a search is opened (sheets.js's
  // pressSearch); the activity screen needs them for the figures' turns.
  if (location.pathname.indexOf('/activity') === 0) readGroups();
});
startReads();

document.addEventListener('DOMContentLoaded', () => {
  mountSearch();
  stickBar();
});
window.addEventListener('resize', stickBar);
function stickBar() {
  const bar = document.querySelector<HTMLElement>('.bar');
  if (bar) document.documentElement.style.setProperty('--stick', bar.offsetHeight + 'px');
}

// ---- the screens' way in ------------------------------------------------
// A screen imports what it reads: nothing of the headquarters goes through a
// global any more.
export {
  st as state, setRunning, token, parseOpen, readOpen, writeOpen, projectName, runningInstance, templateOf, readGroups, bandActivity,
  readRunning, readCore, readAll, stopSheet, startSheet, closeSheet, RunCell, InstanceFigure,
};

function showSearch(open: boolean): void {
 const band = document.querySelector<HTMLElement>('.bar');
 if (band) band.dataset.searchOpen = String(open);
 document.querySelector('[data-hq="search-toggle"]')?.setAttribute('aria-expanded', String(open));
 if (open) document.getElementById('hq-q')?.focus({ preventScroll: true });
}
document.addEventListener('click', (event) => {
 if (!(event.target instanceof Element)) return;
 const trigger = event.target.closest('[data-hq="search-toggle"]');
 if (trigger) showSearch(trigger.getAttribute('aria-expanded') !== 'true');
});
