import { problemText, profileTuning } from '../lib/api.js';
import { globalPlaceNotice } from '../lib/screen-words.js';
// profiles/view.tsx — 一覧のタブ（spec 4 章、r-c683）。
//
// 行と、行の中の面（プロジェクト / グローバル）を描く。class と data-* は CSS
// と e2e が読むので、移す前のマークアップから 1 つも変えない（webui-preact-design
// 5 章 6）。ここは state.ts の signal を読んで描き、押し込みは自分の onClick /
// onInput から actions.ts の関数を直接呼ぶ（5 章 1）。DOM は自分では書かない
// （ドラッグの途中の class だけは、動かしている間の印として付ける）。
import { term } from '../lib/terms.generated.js';
import { useEffect, useRef, useState } from '../lib/preact.js';
import { Field } from '../lib/field.js';
import { profileModelLabels } from '../lib/profile-model.js';
import { ConflictNotice } from '../lib/conflict.js';
import { movePage } from '../lib/page-position.js';
import {
  rows, chips, shownRows, filterKind, query, groupName, GROUPS, placeGroups,
  panelFlags, saveBlocked, rowUnsaved, classOf, kindChoicesFor, DEFAULT_KIND,
  focusAsk, panelByKey, HQ, canCopy, files, settingsForKind, optionsForKind, loadModelOptions,
  effortNeedsModel, modelDisallowsFast, pressOverwrite, pressRevertConflict, pressUndoConflict,
} from './state.js';
import {
  pressNew, pressFilter, pressQuery, pressToggle, pressSetKind,
  pressArgAdd, pressArgDel, pressEnvAdd, pressEnvDel, pressSave, pressDup, pressCopy,
  pressDiscard, pressDelYes, pressRename, inputField,
  reorderArgs, scheduleCheck,
} from './actions.js';
import type { ChangeSet, Panel as PanelState, Problem, ProfileChip, Row } from './types.js';
import type { PlaceGroup } from './state.js';
import { runDanger, dangerAttrs } from '../lib/danger.js';

// inputValue is what a field holds after a person typed in it. A field is an
// input, a textarea or a select; anything else has no value to read.
function inputValue(e: Event): string {
  const t = e.target;
  return t instanceof HTMLInputElement || t instanceof HTMLTextAreaElement || t instanceof HTMLSelectElement ? t.value : '';
}

// checkedOf is whether a box stands ticked after a person pressed it.
function checkedOf(e: Event): boolean {
  return e.target instanceof HTMLInputElement ? e.target.checked : false;
}

// chipsURL is where a filter's link points: the same kind and search the state
// holds, so a middle press and a copied address mean the same list.
function chipsURL(kind: string): string {
  const params = new URLSearchParams();
  if (kind) params.set('kind', kind);
  if (query.value) params.set('q', query.value);
  const search = params.toString();
  return '/profiles' + (search ? '?' + search : '');
}

// Toolbar is the list's own: the kind filters and the search. The place heads
// carry the add buttons (r-410c). The chips' numbers are the rows', so a save
// that moves a kind's number moves the chip with it.
export function Toolbar() {
  return (
    <div class="toolbar">
      <div class="filters">
        {chips.value.map((chip) => (
          <a class={'fchip' + (chip.name === filterKind.value ? ' on' : '')} data-act="kind-filter" data-k={chip.name} href={chipsURL(chip.name)} aria-pressed={chip.name === filterKind.value ? 'true' : 'false'} onClick={(e: Event) => { e.preventDefault(); pressFilter(chip.name); }}>
            {chip.name ? <><i class={'sw ' + chip.kindClass}></i>{chip.name}</> : 'すべて'}<span class="n">{chip.count}</span>
          </a>
        ))}
      </div>
      <Field id="q" class="search" type="search" placeholder="名前・モデルで探す" value={query.value} autocomplete="off" onInput={(e: Event) => pressQuery(inputValue(e))} />
    </div>
  );
}

// PersonChip is one person who uses a profile: the team, the member and the
// role, and where the assign tab puts the cursor (P11).
function PersonChip({ c }: { c: ProfileChip }) {
  const inner = c.worker
    ? <><span class="wk">{term('worker')}</span><span class="r">{c.role}</span></>
    : <>{c.who}<span class="g">{c.role}</span></>;
  return (
    <a class="uchip" href={'/profiles/assign#' + c.def + '.' + c.id} data-act="goto" data-g={c.def} data-k={c.id}>
      <span class="g">{c.def}</span>{inner}
    </a>
  );
}

// PlacePills is the row's 置き場所 column (spec 4 章, d-e77c): the place's name.
// A project that overrides a global name carries the crossed-out グローバル, and
// the global row says which projects override it.
function PlacePills({ row }: { row: Row }) {
  const globalGroup = (GROUPS || []).find((g) => g.global);
  const over = (globalGroup && globalGroup.overridden_by) || {};
  return (
    <>
      <span class="pill on">{row.group === 'global' ? term('global') : groupName(row.group)}</span>
      {row.group && row.group !== 'global' && (over[row.name] || []).includes(row.group) ? <span class="pill shadow">{term('global')}</span> : ''}
      {row.group === 'global' ? (over[row.name] || []).map((p) => <span class="pill hq-ov">{groupName(p)} で上書き</span>) : ''}
    </>
  );
}

// Row is one profile: the summary a person reads and presses, and the detail it
// opens (P1: under itself, inside the view).
export function Row({ row }: { row: Row }) {
  const detail = useRef<HTMLDivElement>(null);
  const sum = useRef<HTMLButtonElement>(null);

  const first = row.panels[0];
  const name = row.isNew && first ? first.draft.name : row.name;
  const kind = row.isNew && first ? first.draft.kind : row.kind;
  const kindClass = row.isNew && first ? classOf(first.draft.kind) : row.kindClass;
  const settings = row.isNew && first ? first.draft : row;
  const tuning = profileTuning(settings.effort, settings.fast);
  return (
    <div class={'row' + (row.open ? ' open' : '') + (rowUnsaved(row) ? ' unsaved' : '')} data-key={row.key} data-name={row.name} data-group={row.group || ''} data-kind={row.isNew ? DEFAULT_KIND : kind}>
      <div class="sum" role="group" data-act="toggle" onClick={() => pressToggle(row.key)}>
        <button type="button" class="chev disclosure" ref={sum} aria-label={`${name || `新しい${term('profile')}`} を開閉する`} aria-expanded={row.open} onClick={(e) => { e.stopPropagation(); pressToggle(row.key); }}></button>
        <span class="c-name">
          <span class="nm">{name ? name : <span class="none">—</span>}</span>
          {row.mark ? <span class={'state ' + (row.mark === 'hidden' ? 'off' : 'on')}>{row.mark === 'hidden' ? term('inactive') : term('preferred')}</span> : null}
          {row.isNew ? <span class="tag">新規</span> : ''}
          {row.err > 0 ? <span class="sev err">問題 {row.err}</span> : row.warn > 0 ? <span class="sev warn">警告 {row.warn}</span> : ''}
        </span>
        <span class="c-kind">{kind ? <><i class={'sw ' + kindClass}></i>{kind}</> : ''}</span>
        <span class="c-place">{row.isNew && (row.places || []).length === 0 ? <span class="pill pending">{groupName(row.group)}</span> : <PlacePills row={row} />}</span>
        <span class="c-model">
          {settings.model ? <span class="model-name">{settings.model}</span> : null}
          {tuning ? <small>{tuning}</small> : null}
        </span>
        <span class="c-args">{row.args || ''}</span>
        <span class="c-env">{(row.env && row.env.length) ? [row.env.map((value) => <span>{value}</span>), row.more > 0 ? <span class="more">+{row.more}</span> : ''] : ''}</span>
        <span class="c-users">{row.users > 0 ? <><b><span class="usage-label">使用 </span>{row.users}<span class="usage-label"> 人</span></b><span class="usage-names">{row.roles}</span></> : <b class="none">未使用</b>}</span>
      </div>
      <div class="detail" ref={detail} hidden={!row.open}>
        {row.open ? <>
          {(row.chips && row.chips.length) ? <div class="usage"><span class="lbl">使っている人</span>{row.chips.map((c) => <PersonChip c={c} />)}</div> : ''}
          <div class={'panels' + (row.panels.length > 1 ? ' two' : '')}>{row.panels.map((panel) => <Panel key={panel.key} panel={panel} />)}</div>
        </> : ''}
      </div>
    </div>
  );
}

// badOf is what the check named, read the way markBad read it: a field, an
// argument's number, or an environment variable's key and value.
function badOf(panel: PanelState): { name: boolean; kind: boolean; args: Set<number>; env: Map<number, { key?: boolean; value?: boolean }> } {
  const out = { name: false, kind: false, args: new Set<number>(), env: new Map<number, { key?: boolean; value?: boolean }>() };
  (panel.problems || []).forEach((p) => {
    const at = p.at === 'line' ? '' : (p.at || '');
    const parts = at.split('.');
    if (parts[0] === 'name') out.name = true;
    else if (parts[0] === 'kind') out.kind = true;
    else if (parts[0] === 'args') out.args.add(Number(parts[1]));
    else if (parts[0] === 'env') {
      const i = Number(parts[1]);
      const was = out.env.get(i) || {};
      out.env.set(i, { ...was, [parts[2] === 'value' ? 'value' : 'key']: true });
    }
  });
  return out;
}

// Panel is one layer's face of a profile: what the file holds, the draft, the
// problems the check answered, and the save.
function Panel({ panel }: { panel: PanelState }) {
  const [copyError, setCopyError] = useState('');
  const duplicate = () => {
    setCopyError('');
    void pressDup(panel.key).catch((error: unknown) => setCopyError(problemText(error, String(error))));
  };
  const changed = panelFlags(panel);
  const bad = badOf(panel);
  // held is why 保存 is shut, in the server's own sentences (ac-456e): the save's
  // refusal and the errors the check named. Each problem stands beside its field,
  // and the way to fix a shut save stands beside the save too.
  const held: string[] = [];
  const say = (text: string | undefined) => { if (text && !held.includes(text)) held.push(text); };
  if (!panel.draft.name.trim()) say(`${term('profile-name')}を入力してください。`);
  say(panel.refusal);
  (panel.problems || []).filter((p) => p.sev === 'err').forEach((p) => say(p.text));
  const nameInput = useRef<HTMLInputElement>(null);
  const hints = panel.rename_targets > 0 && panel.saved && panel.draft.name && panelFlags(panel).name;

  // Focus goes where a person just pressed (5 章 5): a new row's name, the
  // copy's name (all of it, so typing replaces it), the 削除する they asked for.
  useEffect(() => {
    const ask = focusAsk.value;
    if (!ask || ask.key !== panel.key) return;
    if (ask.field === 'name' && nameInput.current) {
      nameInput.current.focus({ preventScroll: true });
      if (ask.select) nameInput.current.select();
      // A copy brings the page to the row it made (d-022a): the row a person
      // pressed stands in the other place, and the copy is off the screen.
      const row = ask.scroll ? nameInput.current.closest('.row') : null;
      if (row instanceof HTMLElement) movePage('copyRow', row);
    }
  }, [focusAsk.value]);

  const saved = panel.saved;
  if (panel.problem) {
    // The file cannot be read: the row stands and says why (r-ea17, d-17ab),
    // with no form that would write over what it could not read.
    return (
      <section class="panel" data-key={panel.key} data-file={panel.file} data-group={panel.group || ''} data-problem={panel.file}>
        <header class="ph">
          <span class="ln">{groupName(panel.group)}</span>
          <code class="path">{panel.path}</code>
        </header>
        <div class="dh"><ul class="vm dhvm"><li><span class="sev err">問題</span><span>{`${panel.path} を読めません: ${panel.problem}`}</span></li></ul></div>
      </section>
    );
  }
  const acts = (
    <>
      {saved ? <button class="btn" data-act="dup" onClick={duplicate}>複製</button> : ''}
          {copyError ? <span role="alert">{copyError}</span> : null}
      {saved && canCopy(panel) ? <button class="btn" data-act="copy" onClick={() => pressCopy(panel.key)}>{panel.otherLabel}にコピー</button> : ''}
      {saved ? <button class="btn danger" data-act="del" {...dangerAttrs('deleteProfile')} onClick={() => runDanger('deleteProfile', { run: () => pressDelYes(panel.key), loss: { kind: 'profile', name: panel.draft.name || panel.saved?.name || '', place: panel.file, project: panel.group }, confirm: { title: `${term('profile')} ${panel.draft.name || panel.saved?.name || ''} を削除しますか`, label: `削除する${panel.users ? `（${panel.users} 人が使っている）` : ''}` } })}>削除</button> : <button class="btn danger" data-act="discard" {...dangerAttrs('discardRow')} onClick={() => {
        // A panel nobody touched since it was made goes at once (r-d480).
        if (!panel.saved && !panel.editing.bornLost.value.length) { pressDiscard(panel.key); return; }
        runDanger('discardRow', { run: () => pressDiscard(panel.key), lost: panel.editing.bornLost.value, confirm: { title: '入力した内容を捨てますか', label: '破棄する' } });
      }}>取り消し</button>}
    </>
  );
  return (
    <section class="panel" data-key={panel.key} data-file={panel.file} data-group={panel.group || ''} data-saved={saved ? '1' : undefined} data-users={panel.users} data-rename-users={panel.rename_targets} data-hash={panel.hash}>
      <header class="ph">
        <span class="ln">{groupName(panel.group)}</span>
        <code class="path">{panel.path}</code>
        {panel.mark ? <span class={'state ' + (panel.mark === 'hidden' ? 'off' : 'on')}>{panel.mark === 'hidden' ? term('inactive') : term('preferred')}</span> : ''}
        <span class="acts">{acts}</span>
      </header>
      <div class="field"><label>{term('profile-name')}</label><div>
        <Field aria-label={term('profile-name')} class={'in-name' + (changed.name ? ' changed' : '') + (bad.name ? ' bad' : '')} data-f="name" value={panel.draft.name} spellcheck={false} autocomplete="off" fieldRef={nameInput} onInput={(e: Event) => inputField(panel.key, 'name', 0, inputValue(e))} />
        <label class="rename" hidden={!hints}><input type="checkbox" data-f="rename" checked={panel.rename} onChange={(e: Event) => pressRename(panel.key, checkedOf(e))} /><span>{hints ? `使っている ${panel.rename_targets} 人の指定も ${panel.draft.name} に書き換える` : ''}</span></label>
        <ul class="vm" data-for="name">{problemsOf(panel, 'name')}</ul>
      </div></div>
      <div class="field"><label>{term('kind')}</label><div>
        <div class={'seg' + (changed.kind ? ' changed' : '') + (bad.kind ? ' bad' : '')} data-f="kind">
          {kindChoicesFor(panel).map((k) => <button key={k} type="button" class={panel.draft.kind === k ? 'on' : ''} data-act="set-kind" data-k={k} aria-pressed={panel.draft.kind === k ? 'true' : 'false'} onClick={() => pressSetKind(panel.key, k)}><i class={'sw ' + classOf(k)}></i>{k}</button>)}
        </div>
        <ul class="vm" data-for="kind">{problemsOf(panel, 'kind')}</ul>
      </div></div>
      <ModelFields panel={panel} changed={changed} />
      <div class="field"><label>引数</label><div>
        <Args panel={panel} changed={changed} bad={bad} />
        <ul class="vm" data-for="args">{problemsOf(panel, 'args')}</ul>
      </div></div>
      <div class="field"><label>環境変数</label><div>
        <div class="env">
          {panel.draft.env.map((pair, i) => <EnvRow key={'env' + i} index={i} pair={pair} changed={changed.env[i] || {}} bad={bad.env.get(i) || {}} panelKey={panel.key} />)}
          <button class="add" data-act="env-add" aria-label="環境変数を足す" onClick={() => pressEnvAdd(panel.key)}>＋</button>
        </div>
        <ul class="vm" data-for="env">{problemsOf(panel, 'env')}</ul>
      </div></div>
      {panel.conflict ? <ConflictNotice c={panel.conflict.c} mine={(files.value.find((f) => f.file === panel.file) || { text: '' }).text || ''} undone={panel.conflict.undone}
        onOverwrite={() => pressOverwrite(panel.key)}
        onRevert={() => { pressRevertConflict(panel.key); scheduleCheck(panel.key); }}
        onUndo={() => { pressUndoConflict(panel.key); scheduleCheck(panel.key); }} /> : null}
      <footer class="pf">
        <button class="btn primary" data-act="save" disabled={saveBlocked(panel)} onClick={() => pressSave(panel.key)}>保存</button><span class="dirty">{saved && changed.count ? `${changed.count} か所` : ''}</span><span class="vcount">{counts(panel)}</span>{panel.savedLine ? <span class="ok">保存しました</span> : ''}{held.length ? <span class="sev err refusal">{held.join(' ')}</span> : null}

      </footer>
    </section>
  );
}

function ModelFields({ panel, changed }: { panel: PanelState; changed: ChangeSet }) {
  const { kind, model, effort, fast } = panel.draft;
  const settings = settingsForKind(kind);
  const options = optionsForKind(kind);
  useEffect(() => { void loadModelOptions(kind); }, [kind]);

  const models = options.models ?? [];
  const picked = models.find((choice) => choice.name === model?.trim());
  const efforts = picked?.efforts ?? options.efforts ?? [];
  const needModel = effortNeedsModel(kind, model);
  const noFast = modelDisallowsFast(kind, model);
  const incompatibleFast = noFast && fast === true;
  const ariaInvalid = (field: string) => panel.problems.some((problem) => problem.sev === 'err' && problem.at === field);
  return <>
    {settings.model ? <div class="field"><label for={`model-${panel.key}`}>{profileModelLabels.model}</label><div>
      <div class="model-picker">
        <Field id={`model-${panel.key}`} data-f="model" value={model}
          class={`in-model${changed.model ? ' changed' : ''}`} aria-invalid={ariaInvalid('model')}
          placeholder="指定なし" autocomplete="off" spellcheck={false} onInput={(e: Event) => inputField(panel.key, 'model', 0, inputValue(e))} />
        <ModelCandidates label="モデルの候補" values={models.map((choice) => choice.name)}
          onPick={(value) => inputField(panel.key, 'model', 0, value)} />
      </div>
      {options.unavailable ? <small class="model-field-hint">候補を取得できませんでした</small> : null}
      <ul class="vm" data-for="model">{problemsOf(panel, 'model')}</ul>
    </div></div> : null}
    {settings.effort ? <div class="field"><label for={`effort-${panel.key}`}>{profileModelLabels.effort}</label><div>
      <div class="model-picker">
        <Field id={`effort-${panel.key}`} data-f="effort" value={effort} disabled={needModel && !effort}
          class={`in-model${changed.effort ? ' changed' : ''}`} aria-invalid={(needModel && !!effort?.trim()) || ariaInvalid('effort')}
          aria-describedby={needModel ? `effort-hint-${panel.key}` : undefined} placeholder="指定なし"
          autocomplete="off" spellcheck={false} onInput={(e: Event) => inputField(panel.key, 'effort', 0, inputValue(e))} />
        <ModelCandidates label="推論の強さの候補" values={efforts} disabled={needModel}
          onPick={(value) => inputField(panel.key, 'effort', 0, value)} />
      </div>
      {needModel ? <small class="model-field-hint" id={`effort-hint-${panel.key}`}>モデルを指定すると選べます</small> : null}
      <ul class="vm" data-for="effort">{problemsOf(panel, 'effort')}</ul>
    </div></div> : null}
    {settings.fast ? <div class="field"><label for={`fast-${panel.key}`}>{profileModelLabels.fast}</label><div>
      <select id={`fast-${panel.key}`} data-f="fast" class={`model-select${changed.fast ? ' changed' : ''}`}
        value={fast === undefined ? '' : fast ? 'on' : 'off'} disabled={noFast && fast === undefined}
        aria-invalid={incompatibleFast || ariaInvalid('fast')}
        aria-describedby={noFast || settings.fastMayBeUnavailable ? `fast-hint-${panel.key}` : undefined}
        onChange={(e: Event) => inputField(panel.key, 'fast', 0, inputValue(e))}>
        <option value="">指定なし</option>
        <option value="on" disabled={noFast}>オン</option>
        <option value="off">オフ</option>
      </select>
      {noFast || settings.fastMayBeUnavailable ? <small class="model-field-hint" id={`fast-hint-${panel.key}`}>
        {noFast ? 'このモデルは高速モードに対応していません' : 'モデルによっては効きません'}
      </small> : null}
      <ul class="vm" data-for="fast">{problemsOf(panel, 'fast')}</ul>
    </div></div> : null}
  </>;
}

function ModelCandidates({ label, values, disabled, onPick }: {
  label: string; values: string[]; disabled?: boolean; onPick: (value: string) => void;
}) {
  if (!values.length) return null;
  return <select class="model-select" aria-label={label} value="" disabled={disabled} onChange={(event) => {
    const select = event.currentTarget;
    onPick(select.value);
    select.value = '';
  }}>
    <option value="" disabled>候補から選ぶ</option>
    {values.map((value) => <option key={value} value={value}>{value}</option>)}
  </select>;
}

// Args is the argument chips and the press that adds one. A dragged chip's order
// is the order the save writes (spec 4 章): the drop works it out from the
// panel's own draft, not from where the elements stand (5 章 2).
function Args({ panel, changed, bad }: { panel: PanelState; changed: ChangeSet; bad: ReturnType<typeof badOf> }) {
  const drop = (event: DragEvent): void => {
    const found = event.target instanceof Element ? event.target.closest('.arg') : null;
    const target = found instanceof HTMLElement ? found : null;
    const holder = event.currentTarget instanceof HTMLElement ? event.currentTarget : null;
    const dragged = holder ? holder.querySelector('.dragging') : null;
    const source = dragged instanceof HTMLElement ? dragged : null;
    if (!target || !source || target === source) return;
    event.preventDefault();
    const draft = (panelByKey(panel.key) || { draft: { args: [] } }).draft;
    const order = draft.args.slice();
    const from = Number(source.dataset.i), to = Number(target.dataset.i);
    const rect = target.getBoundingClientRect();
    if (!(from in order) || !(to in order)) return;
    const [moved] = order.splice(from, 1);
    const at = event.clientX < rect.left + rect.width / 2 ? (to > from ? to - 1 : to) : (to >= from ? to : to + 1);
    order.splice(at, 0, moved);
    source.classList.remove('dragging');
    source.removeAttribute('draggable');
    reorderArgs(panel.key, order);
  };
  return (
    <div class="args" onDragOver={(e: DragEvent) => { if (e.target instanceof Element && e.target.closest('.arg')) e.preventDefault(); }} onDrop={drop}>
      <span class="bin">{panel.draft.kind}</span>
      {panel.draft.args.map((arg, i) => <ArgChip key={'arg' + i} index={i} arg={arg} changed={changed.args[i] || false} bad={bad.args.has(i)} panelKey={panel.key} />)}
      <button class="add" data-act="arg-add" aria-label="引数を足す" onClick={() => pressArgAdd(panel.key)}>＋</button>
    </div>
  );
}

function problemsOf(panel: PanelState, field: string) {
  const list = (panel.problems || []).filter((p) => (p.at === 'line' ? '' : (p.at || '')).split('.')[0] === field);
  return list.map((p) => <li><span class={'sev ' + (p.sev === 'err' ? 'err' : 'warn')}>{p.sev === 'err' ? '問題' : '警告'}</span><span>{p.text}</span></li>);
}

function counts(panel: PanelState) {
  const errs = (panel.problems || []).filter((p: Problem) => p.sev === 'err').length;
  const warns = (panel.problems || []).length - errs;
  return [errs ? <span class="sev err">問題 {errs}</span> : '', warns ? <span class="sev warn">警告 {warns}</span> : ''];
}

// ArgChip is one argument: the grip that moves it, the field, and the × that
// takes it away.
function ArgChip({ index, arg, changed, bad, panelKey }: { index: number; arg: string; changed: boolean; bad: boolean; panelKey: string }) {
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    const ask = focusAsk.value;
    if (ask && ask.key === panelKey && ask.field === 'arg' && ask.index === index && input.current) input.current.focus({ preventScroll: true });
  }, [focusAsk.value]);
  const size = Math.max(String(arg).length, 3);
  return (
    <span class={'arg' + (String(arg).startsWith('-') ? ' flag' : '') + (changed ? ' changed' : '') + (bad ? ' bad' : '')} data-i={index} onPointerDown={(e: PointerEvent) => { if (e.target instanceof Element && e.target.closest('.grip') && e.currentTarget instanceof HTMLElement) e.currentTarget.setAttribute('draggable', 'true'); }} onDragStart={(e: DragEvent) => { if (e.currentTarget instanceof HTMLElement) e.currentTarget.classList.add('dragging'); }} onDragEnd={(e: DragEvent) => { if (e.currentTarget instanceof HTMLElement) { e.currentTarget.classList.remove('dragging'); e.currentTarget.removeAttribute('draggable'); } }}>
      <span class="grip" aria-hidden="true">⋮</span>
      <Field data-f="arg" data-i={index} value={arg} size={size} spellcheck={false} autocomplete="off" fieldRef={input} onInput={(e: Event) => inputField(panelKey, 'arg', index, inputValue(e))} />
      <button class="x" data-act="arg-del" data-i={index} aria-label={`${arg} を消す`} onClick={() => pressArgDel(panelKey, index)}>×</button>
    </span>
  );
}

// EnvRow is one environment variable: the key, the value and the ×.
function EnvRow({ index, pair, changed, bad, panelKey }: { index: number; pair: { key: string; value: string }; changed: { key?: boolean; value?: boolean }; bad: { key?: boolean; value?: boolean }; panelKey: string }) {
  const key = useRef<HTMLInputElement>(null);
  const val = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    const ask = focusAsk.value;
    if (ask && ask.key === panelKey && ask.field === 'ek' && ask.index === index && key.current) key.current.focus({ preventScroll: true });
  }, [focusAsk.value]);
  useEffect(() => {
    if (!val.current) return;
    val.current.style.height = 'auto';
    val.current.style.height = `${val.current.scrollHeight + 2}px`;
  }, [pair.value]);
  return (
    <div class="envrow" data-i={index}>
      <Field class={(changed.key ? 'changed' : '') + (bad.key ? ' bad' : '')} data-f="ek" data-i={index} value={pair.key} spellcheck={false} autocomplete="off" fieldRef={key} onInput={(e: Event) => inputField(panelKey, 'ek', index, inputValue(e))} />
      <span class="eq">=</span>
      <Field as="textarea" class={(changed.value ? 'changed' : '') + (bad.value ? ' bad' : '')} data-f="ev" data-i={index} rows={1} spellcheck={false} value={pair.value} fieldRef={val} onInput={(e: Event) => inputField(panelKey, 'ev', index, inputValue(e))} />
      <button class="x" data-act="env-del" data-i={index} aria-label={`${pair.key} を消す`} onClick={() => pressEnvDel(panelKey, index)}>×</button>
    </div>
  );
}

// List is the tab: the toolbar, the column line, the rows under each place's
// head, and the button each head carries to add a profile to that place alone
// (r-410c).
export function List() {
  const visible = shownRows.value;
  return (
    <>
      <Toolbar />
      {HQ && HQ.error
        ? <p class="hq-err" data-role="hq-error">{HQ.error}</p>
        : <div class="list">
          <div class="head"><span></span><span>{term('profile-name')}</span><span>{term('kind')}</span><span>{term('place')}</span><span>モデル</span><span>引数</span><span>環境変数</span><span>使っている人</span></div>
          <div id="rows">
            {visible.length === 0 && rows.value.length > 0 ? <p class="none" id="no-match">{`合う${term('profile')}はありません`}</p> : ''}
            {placeGroups().map((g) => {
              const list = visible.filter((row) => (row.group || '') === g.key);
              return <>{GroupHead({ group: g })}{list.map((row) => <Row key={row.key} row={row} />)}
              </>;
            })}
          </div>
        </div>}
    </>
  );
}

// GroupHead is one place's head (spec 4 章, d-e77c): its name, the file it
// writes, and the button that adds a profile to this place alone.
function GroupHead({ group }: { group: PlaceGroup }) {
  const target = group.key === 'global' ? 'global' : 'project';
  const said = group.key === 'global' ? term('global') : group.name;
  const count = rows.value.filter((row) => (row.group || '') === group.key).length;
  return <div class={'hq-gh' + (group.global ? ' global' : '')} data-group={group.key} data-place={target} aria-label={`${term('place')}: ${said}`}>
      <span class="hq-gn">{group.name}</span><span class="hq-gp">{group.display || ''}</span>
      {group.global
        ? <span class="hq-gc">{globalPlaceNotice()}</span>
        : <span class="hq-gc">{`${term('profile')} `}<b>{count}</b></span>}
      <button class="btn sm hq-add" data-act="new" data-group={group.key} data-place={target} onClick={() => pressNew(group.key)}>＋ {said}{` に${term('profile')}を追加`}</button>
    </div>;
}
