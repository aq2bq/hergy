import { term } from './terms.generated.js';
import { mark } from './diagnostics.js';
import { profileModelValues, type ProfileModelField } from './profile-model.js';
import type { PromptRequest } from '../templates/prompt-source.js';
import type { EditedRequest } from './editing.js';
// lib/api.ts — the one way a screen talks to the server (spec-boundary 7, r-2cc2).
//
// Every kind of thing a screen reads and writes answers under /api/ in one shape
// (spec-boundary 5): a list, one document, a check, a save, a delete. This file
// holds the call, the token of this run, the shape each answer is read as, and
// the refusal a write can meet. A screen keeps its own look and draws a refusal
// as its own state — nothing here writes the page (webui-preact-design 5 章 1).
//
// Every screen reads the server through this file. `call` answers
// {ok, status, json, text}; the module's own `call` throws Refusal instead, so a
// screen can hold the refusal as a resource's error and draw it (5 章 2・3).
// The page carries this run's token wherever it writes; the activity screen
// holds it on its list, the others on #view (r-a8fa).
//
// The shapes are the API's written promise, not this file's: the answers and
// bodies come from internal/apicontract/api-types.d.ts, made from openapi.yaml
// (n-e3de, r-5a03), so a screen reads an answer's fields through the type the
// server is held to. Nothing here writes a field's name on its own.
import type { components, operations, paths } from '../../../apicontract/api-types';

// Schemas is the shapes the API answers and takes, by their names in the promise.
export type Schemas = components['schemas'];

export const token = document.querySelector<HTMLElement>('[data-token]')?.dataset?.token || '';
const enc = (s: string | number | null | undefined): string => encodeURIComponent(String(s == null ? '' : s));

// Place is where a document stands: the project's own layer or the shared one.
export type Place = 'project' | 'global';

// RawAnswer is one answer as it came: whether the server took it, its status,
// the JSON it wrote (null when it wrote none) and its text.
export type RawAnswer<T = unknown> = { ok: boolean; status: number; json: T | null; text: string };

// CallOptions is what a request may carry: the abort signal of the reading that
// asked for it, so a read that is no longer the screen's is dropped.
export type CallOptions = { signal?: AbortSignal };

// Refusal is the server saying it will not take this: the status it answered,
// the sentence it wrote (its text body, or json.text), and the answer behind it.
// A screen draws the sentence; it builds none of its own (spec-boundary 3).
export class Refusal extends Error {
  status: number;
  text: string;
  json: unknown;

  constructor(status: number, text: string, json: unknown) {
    super(text || `HTTP ${status}`);
    this.name = 'Refusal';
    this.status = status;
    this.text = text;
    this.json = json;
  }
}

// raw sends one request with the token of this run and answers what came back,
// whatever the status. A write carries its body as JSON, and the token rides in
// the header, so POST, PUT and DELETE are one shape (a DELETE carries no body at
// all). Nothing here decides what a screen does with a non-OK answer.
async function raw<T = unknown>(method: string, url: string, payload?: unknown, { signal: stop }: CallOptions = {}): Promise<RawAnswer<T>> {
  mark('api:prepare:start', { method, url });
  const project = new URLSearchParams(location.search).get('project');
  if (project && /^\/api\/(team|role|profile)(\/|\?|$)/.test(url)) {
    const target = new URL(url, location.origin);
    if (!target.searchParams.has('project')) target.searchParams.set('project', project);
    url = target.pathname + target.search;
    if (payload && typeof payload === 'object' && !('project' in payload)) payload = { ...payload, project };
  }
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (token) headers['X-Hergy-Token'] = token;
  const opts: RequestInit = { method, credentials: 'same-origin', headers, signal: stop };
  if (payload !== undefined) {
    headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(payload);
  }
  mark('api:request', { method, url });
  const response = await fetch(url, opts);
  const text = await response.text();
  mark('api:response', { method, url, status: response.status, length: text.length });
  let json: T | null = null;
  if ((response.headers.get('content-type') || '').includes('application/json')) {
    // The boundary: the text the server wrote is the only place a shape is
    // entered from outside TypeScript. Every screen reads the typed answer.
    try { json = JSON.parse(text) as T; } catch { json = null; }
  }
  mark('api:parsed', { method, url, length: text.length });
  return { ok: response.ok, status: response.status, json, text };
}

// call is one request whose refusal is an error: {status, json, text} when the
// server took it, a Refusal (with the sentence in it) when it did not.
async function send<T = unknown>(method: string, url: string, payload?: unknown, opts?: CallOptions): Promise<RawAnswer<T>> {
  const a = await raw<T>(method, url, payload, opts);
  if (!a.ok) throw new Refusal(a.status, sentenceOf(a.json) || a.text, a.json);
  // A write is the one moment the band's numbers can move without a reload:
  // the band's module counts again (r-ea17, ac-7fe6).
  if (method !== 'GET') document.dispatchEvent(new CustomEvent('hergy:wrote', { detail: { method, url } }));
  return a;
}

// sentenceOf is the sentence a refusal's JSON carries, if it carries one: the
// answer is read by what it holds, not by a cast to a shape it may not have.
function sentenceOf(json: unknown): string {
  if (typeof json !== 'object' || json === null || !('text' in json)) return '';
  return typeof json.text === 'string' ? json.text : '';
}

// Direct calls cover operations outside resource editing. Resource save/check
// routes are excluded from this type, so call cannot bypass the editing brand.
type Route<P extends string> = P extends `${infer Head}{${string}}${infer Tail}` ? `${Head}${string}${Route<Tail>}` : P;
type DirectPath = Route<Exclude<keyof paths, '/api/team/prompt-comparison' | `/api/${'team' | 'role' | 'profile'}/{name}` | `/api/${'team' | 'role' | 'profile'}/check`>>;
type DirectURL = DirectPath | `${DirectPath}?${string}`;
export const call = <T = unknown>(method: string, url: DirectURL, payload?: unknown, opts?: CallOptions): Promise<RawAnswer<T>> =>
  send<T>(method, url, payload, opts);

export async function profileModelOptions(kind: string): Promise<Schemas['ProfileModelOptions']> {
  const answer = await call<Schemas['ProfileModelOptions']>('GET', `/api/profile/model-options/${enc(kind)}`);
  return answer.json ?? { unavailable: true };
}

// The prompt reader alone constructs this request. Direct calls cannot keep a
// second reading of a member's text in a screen.
export const readPromptComparison = (request: PromptRequest, opts?: CallOptions): Promise<RawAnswer<Schemas['PromptComparison']>> =>
  send('POST', '/api/team/prompt-comparison', request.body, opts);

// ---- 書き込みと読み込みの形（spec-boundary 5）------------------------------
// One place writes the addresses, so a screen asks for what it wants and not for
// an address. Each takes the request's AbortSignal last, so a resource can drop
// a read that is no longer the screen's (webui-preact-design 5 章 3).
const urls = {
  list: (kind: string) => `/api/${kind}`,
  // get is GET /api/{kind}/{name}?place=&project=: one document. project names
  // the listed project it stands in (d-73fc), empty for this one.
  get: (kind: string, name: string, place: string, project: string) => `/api/${kind}/${enc(name)}?${place ? `place=${enc(place)}&` : ''}${project ? `project=${enc(project)}` : ''}`,
  // del is DELETE /api/{kind}/{name}?place=&hash=&agreement_hash=&project=: take
  // one document away. The team kind takes a whole folder, so it carries the
  // second file's hash too (spec-teams B6).
  del: (kind: string, name: string, place: string, hash: string, agreementHash: string, project: string) => `/api/${kind}/${enc(name)}?place=${enc(place)}&hash=${enc(hash)}${agreementHash ? `&agreement_hash=${enc(agreementHash)}` : ''}${project ? `&project=${enc(project)}` : ''}`,
};

// What one operation answers and takes, read from the operation itself: a
// schema picked by hand can be the wrong one (a count operation answered the note
// beside the count), so every answer here comes from the operation that sends it.
type JsonOf<T> = T extends { content: { 'application/json': infer R } } ? R : never;
export type ApiAnswer<K extends keyof operations> = operations[K] extends { responses: { 200: infer R } } ? JsonOf<R> : never;
// ApiAccepted is what an operation that answers 202 sends: the work goes on
// behind the answer, and the answer is what to watch it with (an apply's launch).
export type ApiAccepted<K extends keyof operations> = operations[K] extends { responses: { 202: infer R } } ? JsonOf<R> : never;
export type ApiBody<K extends keyof operations> = operations[K] extends { requestBody: infer B } ? JsonOf<B> : never;

// KindOps is the kind a screen names and the operations the promise writes for
// it, so `list('team')` answers the team list's own type.
type KindOps = {
  team: { list: 'listTeams'; get: 'getTeam'; check: 'checkTeam'; save: 'saveTeam'; del: 'deleteTeam' };
  role: { list: 'listRoles'; get: 'getRole'; check: 'checkRole'; save: 'saveRole'; del: 'deleteRole' };
  profile: { list: 'listProfiles'; get: 'getProfile'; check: 'checkProfile'; save: 'saveProfile'; del: 'deleteProfile' };
  activity: { list: 'listActivity'; get: 'getActivity'; check: 'checkActivity'; save: 'saveActivity'; del: 'deleteActivity' };
};
export type Kind = keyof KindOps;
type Action = 'list' | 'get' | 'check' | 'save' | 'del';
type Op<K extends Kind, A extends Action> = KindOps[K][A] & keyof operations;

// Answer is what one kind's operation answers with; Request is what it takes.
export type Answer<K extends Kind, A extends Action> = ApiAnswer<Op<K, A>>;
export type Request<K extends Kind, A extends Action> = ApiBody<Op<K, A>>;

// ListItem is one row of a kind's list answer, so a model reads a row by the
// operation that sent it and not by a schema picked here.
type ListItem<K extends Kind> = NonNullable<Answer<K, 'list'>['items']>[number];

// read is a GET whose json is the answer: a list or one document.
export async function read<T>(url: string, opts?: CallOptions): Promise<T> {
  return answerOf(await send<T>('GET', url, undefined, opts), url);
}

// The editor requests an initial value without modifying any saved settings.
export async function suggestSettingsEdit(input: ApiBody<'suggestSettingsEdit'>): Promise<ApiAnswer<'suggestSettingsEdit'>> {
  const url = '/api/settings/editor-suggestion';
  const answer = await raw<ApiAnswer<'suggestSettingsEdit'>>('POST', url, input);
  if (!answer.ok) throw new Refusal(answer.status, sentenceOf(answer.json) || answer.text, answer.json);
  return answerOf(answer, url);
}

export async function suggestWithCurrentNames(input: ApiBody<'suggestSettingsEdit'>, names: () => string[]): Promise<ApiAnswer<'suggestSettingsEdit'>> {
  for (;;) {
    const taken = names();
    const result = await suggestSettingsEdit({ ...input, taken });
    const current = names();
    if (taken.length === current.length && taken.every((name, i) => name === current[i])) return result;
  }
}

// answerOf is the JSON an operation answered with. A 200 that wrote none is the
// server breaking its promise, not a shape a screen can draw.
function answerOf<T>(a: RawAnswer<T>, what: string): T {
  if (a.json === null) throw new Error(`no answer from ${what}`);
  return a.json;
}

export const list = <K extends Kind>(kind: K, opts?: CallOptions): Promise<Answer<K, 'list'>> => read<Answer<K, 'list'>>(urls.list(kind), opts);
export const get = <K extends Kind>(kind: K, name: string, place?: Place | '', project?: string, opts?: CallOptions): Promise<Answer<K, 'get'>> =>
  read<Answer<K, 'get'>>(urls.get(kind, name, place || '', project || ''), opts);
export const getTopology = (name: string, place: Place, project: string, run: string, signal: AbortSignal): Promise<Answer<'team', 'get'>> =>
  read(urls.get('team', name, place, project) + '&run=' + enc(run), { signal });
// check is POST /api/{kind}/check: what is wrong with a draft or a text.
export const check = <K extends Kind>(kind: K, payload: EditedRequest<NoInfer<K>, 'check'>, opts?: CallOptions): Promise<RawAnswer<Answer<K, 'check'>>> =>
  send<Answer<K, 'check'>>('POST', `/api/${kind}/check`, payload.body, opts);
// save is PUT /api/{kind}/{name}: write one document.
export const save = <K extends Kind>(kind: K, payload: EditedRequest<NoInfer<K>, 'save'>, opts?: CallOptions): Promise<RawAnswer<Answer<K, 'save'>>> =>
  send<Answer<K, 'save'>>('PUT', `/api/${kind}/${enc(payload.name)}`, payload.body, opts);
export const del = <K extends Kind>(kind: K, name: string, place: Place, hash: string, agreementHash?: string, project?: string, opts?: CallOptions): Promise<RawAnswer<Answer<K, 'del'>>> =>
  send<Answer<K, 'del'>>('DELETE', urls.del(kind, name, place, hash, agreementHash || '', project || ''), undefined, opts);

// ---- 反映 (n-4b22, d-36ef) -----------------------------------------------
// applyList is GET /api/apply: the members whose template change is not in the
// running team yet, by team, each with the way hergy would apply it (送り直す・
// 起動する・起動し直す・反映できない).
export const applyList = (opts?: CallOptions): Promise<ApiAnswer<'listApply'>> => read('/api/apply', opts);
// applyCount is GET /api/apply/count: the band's number alone.
export const applyCount = (opts?: CallOptions): Promise<ApiAnswer<'countApply'>> => read('/api/apply/count', opts);
// applyMembers is POST /api/apply: apply the named rex members' drift. It
// answers 202 with the launch to watch (the progress and any startup question
// are read at /api/hq/launches/{id}); a refusal comes back as a Refusal.
export async function applyMembers(members: string[], opts?: CallOptions): Promise<ApiAccepted<'applyMembers'>> {
  const a = await send<ApiAccepted<'applyMembers'>>('POST', '/api/apply', { members } satisfies ApiBody<'applyMembers'>, opts);
  return answerOf(a, '/api/apply');
}
// hqList is one headquarters reading: the groups of teams, roles or profiles a
// screen draws beside its own (d-73fc). The answer is the operation's own.
const HQ_LISTS = { teams: 'listHQTeams', roles: 'listHQRoles', profiles: 'listHQProfiles' } as const;
export type HQKind = keyof typeof HQ_LISTS;
export const hqList = <K extends HQKind>(kind: K, opts?: CallOptions): Promise<ApiAnswer<(typeof HQ_LISTS)[K]>> => read(`/api/hq/${kind}`, opts);

// saved says one save wrote. Every screen's successful save says it, and the
// band reads its number again (lib/apply.tsx).
export const saved = (): boolean => document.dispatchEvent(new CustomEvent('hergy:saved'));

// ---- 保存のあとの基準（r-b41c）--------------------------------------------
// A save's answer carries the list as the write left it, and hergy writes the
// rules' ids after the person's own lines (d-4aab): a file the person did not
// touch can move when another file is saved. Base is one file the answer read
// again — the place it stands in, the name it holds, the kind of file it is, and
// the hash of the text that is there now — so a screen puts its own files on the
// answer and its next save is not refused as a change another place made.
export type Base = { place: string; name: string; kind: string; hash: string };

// bases is every file one save's answer read again: the hashes map names a file
// <place>.<name> (the role kind), and the files list names one by place, name
// and kind (the team and profile kinds).
export function bases(answer: {
  hashes?: Record<string, string> | null;
  files?: { place?: string; name?: string; kind?: string; hash?: string }[] | null;
} | null | undefined): Base[] {
  const out: Base[] = [];
  const hashes = (answer && answer.hashes) || {};
  for (const key of Object.keys(hashes)) {
    const at = key.indexOf('.');
    out.push(at > 0
      ? { place: key.slice(0, at), name: key.slice(at + 1), kind: '', hash: hashes[key] }
      : { place: key, name: '', kind: '', hash: hashes[key] });
  }
  for (const one of (answer && answer.files) || []) {
    out.push({ place: one.place || '', name: one.name || '', kind: one.kind || '', hash: one.hash || '' });
  }
  return out;
}

// problemText is the sentence one refusal carries, or the fallback word. The
// refusal is what call threw, and a screen holds it as a resource's error.
export const problemText = (refusal: unknown, fallback: string): string => {
  if (refusal instanceof Refusal && refusal.text) return refusal.text;
  return sentenceOf(refusal) || nestedSentence(refusal) || fallback;
};

// nestedSentence is the sentence a refused answer put under json.text, where a
// thrown object carries the answer rather than a Refusal.
function nestedSentence(value: unknown): string {
  if (typeof value !== 'object' || value === null || !('json' in value)) return '';
  return sentenceOf(value.json);
}

// ---- reading an answer's shape (spec-boundary 5) ---------------------
// One place reads what the server answers; a screen asks for its kind's model
// and draws that. No screen digs into the fields of an answer itself.

const PLACES = ['project', 'global'] as const;
const PLACE_LABEL: Record<Place, string> = { project: term('project'), global: term('global') };
const placeLabel = (place: string): string => (place === 'project' || place === 'global' ? PLACE_LABEL[place] : '');
const countOf = (c: { err?: number | null; warn?: number | null } | null | undefined): { err: number; warn: number } => ({ err: (c && c.err) || 0, warn: (c && c.warn) || 0 });
const jsonOf = (v: unknown): string => JSON.stringify(v || []);

// profileModel is GET /api/profile read as the profile screen's model: the rows
// of the list, the two files the YAML tab draws, and the files' hashes.
export function profileModel(list: Answer<'profile', 'list'> | null, openNames?: string[]) {
  const open = openNames || [];
  return {
    rows: ((list && list.items) || []).map((item) => profileRow(item, open.indexOf(item.name) >= 0)),
    files: ((list && list.files) || []).map((f) => ({
      file: f.place, label: placeLabel(f.place) || f.label, path: f.path, text: f.text, hash: f.hash,
      problems: f.problems || [], problem: f.problem || '',
    })),
    hashes: (list && list.hashes) || {},
  };
}

// ProfilePanel is one place's profile as the row draws it: the document the
// place holds, what it saved, and the counts beside it.
export type ProfilePanel = {
  file: Place; label: string; path: string; saved: boolean;
  other: Place; otherLabel: string;
  name: string; kind: string;
  migrate?: boolean;
  args: string[]; env: Schemas['ProfileEnvPair'][];
  argsJSON: string; envJSON: string;
  savedName: string; savedKind: string; savedArgs: string; savedEnv: string;
  hash: string; users: number; rename_targets: number; err: number; warn: number;
  savedLine: boolean;
  mark?: string;
  // problem is why this place's file cannot be read: the row stands and says so
  // (r-ea17, d-17ab).
  problem: string;
} & Pick<Schemas['ProfileDoc'], ProfileModelField>;

export function profileTuning(effort?: string, fast?: boolean): string {
  return [effort && `推論 ${effort}`, fast === undefined ? '' : fast ? '高速 オン' : '高速 オフ'].filter(Boolean).join(' · ');
}

// ProfileRow is one item read as the row the list draws.
export type ProfileRow = {
  name: string; kind: string; kindClass: string; mark: string;
  new: boolean; open: boolean;
  places: { label: string; state: string }[];
  args: string; env: string[]; more: number;
  users: number; roles: string; err: number; warn: number;
  chips: Schemas['ProfileChip'][]; panels: ProfilePanel[];
} & Pick<Schemas['ProfileSummary'], ProfileModelField>;

// profileRow is one item read as the row the list draws: each place becomes a
// panel, and the item's summary its columns.
function profileRow(item: ListItem<'profile'>, isOpen: boolean): ProfileRow {
  const places = item.places || {};
  const hidden = item.hidden || [];
  const s = item.summary;
  const names = PLACES.filter((f) => places[f]);
  const panels = names.map((file): ProfilePanel => {
    const place = places[file] || {}, doc = place.doc || {};
    const other: Place = file === 'project' ? 'global' : 'project';
    const c = countOf(place.problems);
    return {
      file, label: PLACE_LABEL[file], path: place.path || '', saved: true,
      other, otherLabel: PLACE_LABEL[other],
      name: doc.name || '', kind: doc.kind || '',
      ...profileModelValues(doc), migrate: doc.migrate,
      args: doc.args || [], env: doc.env || [],
      argsJSON: jsonOf(doc.args), envJSON: jsonOf(doc.env),
      savedName: doc.name || '', savedKind: doc.kind || '',
      savedArgs: jsonOf(doc.args), savedEnv: jsonOf(doc.env),
      hash: place.hash || '', users: hidden.length > 0 ? 0 : (s.users || 0),
      rename_targets: place.rename_targets || 0, err: c.err, warn: c.warn,
      savedLine: !!place.savedLine, problem: place.problem || '', mark: (item.mark as string) || '',
    };
  });
  const c = countOf(item.problems);
  return {
    name: item.name || '', kind: s.kind || '', kindClass: s.kindClass || '', mark: item.mark || ((hidden).includes('global') ? 'hidden' : hidden.length ? 'in_effect' : ''),
    new: false, open: !!isOpen,
    places: names.map((file) => ({ label: PLACE_LABEL[file], state: hidden.indexOf(file) >= 0 ? 'shadow' : 'on' })),
    ...profileModelValues(s),
    args: s.args || '', env: s.env || [], more: s.more || 0,
    users: s.users || 0, roles: s.roles || '', err: c.err, warn: c.warn,
    chips: s.chips || [], panels,
  };
}

// HQRoleList is one group of the headquarters' role list (listHQRoles): the roles
// of one listed project, or of the shared layer.
export type HQRoleList = NonNullable<ApiAnswer<'listHQRoles'>['groups']>[number]['list'];

// RoleListLike is a role list as either entrance answers it: the project's own
// list (GET /api/role) and one group of the headquarters' reading are the same
// list (n-3f6c).
export type RoleListLike = Answer<'role', 'list'>;

// RolePlaceDoc is one place's role document as the screen holds it: the document
// the server answered and the file it came from. problem is the sentence the
// row shows when that file cannot be read (r-ea17, d-17ab).
export type RolePlaceDoc = Schemas['RoleDoc'] & { hash: string; text: string; path: string; problem?: string };

// RoleRow is one role of the list: its two places, one of them the effective
// one, or the Markdown a role with no document is drawn from.
export type RoleRow = {
  uid: number;
  effective: Place;
  project: RolePlaceDoc | null;
  global: RolePlaceDoc | null;
  // mark is the owner's word for a name both layers hold (r-ea17).
  mark?: string;
  markdown?: string;
  name?: string;
  noDoc?: boolean;
  isNew?: boolean;
};

// roleModel is GET /api/role read as the role screen's model: the rows, each
// place holding the document behind it.
export function roleModel(list: RoleListLike | null): { roles: RoleRow[] } {
  return { roles: ((list && list.items) || []).map(roleRow) };
}

// RoleListRow is one row of either role list.
type RoleListRow = ListItem<'role'>;

function roleRow(item: RoleListRow, i: number): RoleRow {
  const places = item.places || {};
  const s = item.summary;
  const row: RoleRow = { uid: i + 1, effective: PLACES.find((place) => place === (item.effective || Object.keys(places)[0])) || 'project', project: null, global: null };
  if (s.markdown) {
    row.markdown = s.markdown;
    row.name = item.name || '';
    return row;
  }
  PLACES.forEach((l) => {
    const place = places[l];
    row[l] = (place && place.doc)
      ? Object.assign({}, place.doc, { hash: place.hash || '', text: place.text || '', path: place.path || '', problem: place.problem || '' })
      : null;
  });
  if (s.noDoc) row.noDoc = true;
  if (s.isNew) row.isNew = true;
  row.mark = item.mark || ((item.hidden || []).includes('global') ? 'hidden' : (item.hidden || []).length ? 'in_effect' : '');
  return row;
}

// TeamCard is one team template as the 割り当て tab holds it: the place its
// save writes, that file's hash, and the members' roles.
export type TemplateCard = {
  id: string;
  hash: string;
  place: Place;
  turns: [string, string][];
  members: { name: string; saved: string; draft: string }[];
};

// teamModel is GET /api/team read as the role screen's 割り当て model: one team
// per template, with the members' roles and the place it stands in. The hash
// a save carries is the file of that place: a global template is saved in the
// global file, and every project reading it changes (d-0f32, r-f8b9).
export function templateModel(list: Answer<'team', 'list'> | null): { teams: TemplateCard[] } {
  return {
    teams: ((list && list.items) || []).map((item) => {
      const places = item.places || {};
      const s = item.summary;
      const eff: Place = item.effective || (places.project ? 'project' : 'global');
      const place = places[eff] || {};
      const doc = place.doc;
      return {
        id: item.name || '', hash: place.hash || '', place: eff,
        turns: ((doc && doc.turns) || []).map((t): [string, string] => [t.from, t.to]),
        members: ((s && s.members) || []).map((m) => ({ name: m.name, saved: m.role || '', draft: m.role || '' })),
      };
    }),
  };
}
