// tsc checks TypeScript names and private state. These built-in ESLint rules
// guard native DOM operations whose owner TypeScript cannot express. File
// scopes below identify the owner of each local scroller (d-a9ed, d-832b).
import globals from 'globals';
import parser from '@typescript-eslint/parser';

const scrollOwners = {
  'lib/page-position.ts': ['scrollBy', 'scrollTo', 'scrollIntoView', 'scrollTop', 'scrollLeft'],
  'teams/canvas/prompt-comparison.tsx': ['scrollTop'],
  'teams/canvas/yaml.tsx': ['scrollTop'],
  'lib/yamltab.tsx': ['scrollTop', 'scrollLeft'],
  'lib/prose-transfer-view.tsx': ['scrollTop'],
  'lib/hq/sheets.tsx': ['scrollTop', 'scrollIntoView'],
  'teams/role-modal.tsx': ['scrollIntoView'],
};
const activityPresentation = {
  'activity/board.tsx': 'countsLine',
  'lib/hq/figure.tsx': 'TeamFigure|PackedFigure',
};
const settingsChoices = ['profiles/state.ts', 'roles/state.ts', 'teams/state.ts'];
const scoped = [...new Set([...Object.keys(scrollOwners), ...Object.keys(activityPresentation), ...settingsChoices,
  'activity/state.ts', 'lib/address.ts', 'lib/editing.ts', 'lib/prose-transfer.ts', 'lib/danger.ts'])];
const restriction = (selector, message) => ({ selector, message });
const activityPath = (file) => file.startsWith('activity/') || file.startsWith('lib/hq/');

function activityReadingRules(file) {
  // The existing figures and counts convert state to display marks. Answer
  // targets and the ability to reply come from Turn-taking's API projection.
  const presentation = activityPresentation[file];
  const outsidePresentation = presentation ? `:not(FunctionDeclaration[id.name=/^(${presentation})$/] *)` : '';
  const comparisons = ['left', 'right'].flatMap((side) => [
    `[${side}.property.name='state']`, `[${side}.property.value='state']`,
  ]).join(',');
  const message = 'Choose response targets and actions in Turn-taking and read its Activity/HQ API fields. Only format state in a display projection.';
  const collectionMessage = 'Have Turn-taking choose and order the members or panes in the Activity/HQ reading. Render the returned targets in that order.';
  const observationField = '/^(state|status|at|since|timestamp|status_at|statusAt|last_activity_at|lastActivityAt|long_permission_wait_since|longPermissionWaitSince)$/';
  const callbackReading = `> :matches(ArrowFunctionExpression,FunctionExpression) :matches(MemberExpression[property.name=${observationField}],MemberExpression[property.value=${observationField}],ObjectPattern Property[key.name=${observationField}])`;
  const outsideCounts = file === 'activity/board.tsx' ? ':not(FunctionDeclaration[id.name="countsLine"] *)' : '';
  // The Activity screen preserves its existing team-card order. It does
  // not use that order to choose members, actions, or reply targets.
  const outsideTeamCards = file === 'activity/state.ts' ? ':not(FunctionDeclaration[id.name="sortTeams"] *)' : '';
  return [
    restriction(`BinaryExpression[operator=/^(===|!==|==|!=)$/]:matches(${comparisons})${outsidePresentation}`, message),
    restriction(`SwitchStatement:matches([discriminant.property.name='state'],[discriminant.property.value='state'])${outsidePresentation}`, message),
    restriction(`CallExpression[callee.property.name='filter']${outsideCounts} ${callbackReading}`, collectionMessage),
    restriction(`CallExpression[callee.property.name=/^(sort|toSorted)$/]${outsideTeamCards} ${callbackReading}`, collectionMessage),
  ];
}

function settingsChoiceRules() {
  const message = 'Resolve the effective role or profile in Settings and read the API choice in the editor.';
  return [
    restriction("LogicalExpression[operator='||'][left.property.name='effective'][right.type='ConditionalExpression']", message),
    restriction("LogicalExpression[operator='||'][left.callee.property.name='find'][right.callee.property.name='find']:has(Literal[value='global'])", message),
    restriction("ConditionalExpression:has(CallExpression[callee.name='live'][arguments.1.value='project']):has(CallExpression[callee.name='live'][arguments.1.value='global'])", message),
    restriction("CallExpression[callee.property.name='concat']:has(MemberExpression[object.name=/^(ROLES_BY|PROFILES_BY)$/]:matches([property.name='global'],[property.value='global']))", message),
  ];
}

function rules(file, activity = activityPath(file)) {
  const allowed = scrollOwners[file] || [];
  const syntax = ['scrollTop', 'scrollLeft'].filter((p) => !allowed.includes(p)).flatMap((p) => [
    restriction(`AssignmentExpression[left.type='MemberExpression'][left.property.name='${p}']`, '欄のスクロールは、その欄の持ち主だけが動かします。'),
    restriction(`UpdateExpression[argument.type='MemberExpression'][argument.property.name='${p}']`, '欄のスクロールは、その欄の持ち主だけが動かします。'),
  ]);
  if (file !== 'lib/page-position.ts') syntax.push(restriction("CallExpression[callee.type='MemberExpression'][callee.property.name='focus']:not(:has(Property[key.name='preventScroll'][value.value=true]))", 'focus は preventScroll: true を渡します。'));
  if (file !== 'lib/address.ts') syntax.push(restriction("CallExpression[callee.type='MemberExpression'][callee.property.name=/^(get|set|delete)$/][arguments.0.value='open']", '開いている行の住所は address の操作で読み書きします。'));
  if (!['lib/editing.ts', 'lib/prose-transfer.ts'].includes(file)) syntax.push(restriction("BinaryExpression[operator=/^(===|!==|==|!=)$/] > CallExpression[callee.object.name='JSON'][callee.property.name='stringify']", '編集中のリソースの変更は editing の読み取りで答えます。'));
  syntax.push(restriction("JSXAttribute[name.name=/^data-danger(-act)?$/]", '危険操作の印は dangerAttrs の既知の操作名から作ります。'));
  if (!['lib/danger.ts', 'lib/prose-transfer-view.tsx'].includes(file)) syntax.push(restriction("CallExpression[callee.type='MemberExpression'][callee.property.name=/^(addEventListener|removeEventListener)$/][arguments.0.value='beforeunload']", 'ページを閉じる確認は danger の操作で扱います。'));
  if (activity) syntax.push(...activityReadingRules(file));
  if (settingsChoices.includes(file)) syntax.push(...settingsChoiceRules());
  return {
    'no-restricted-properties': ['error', { object: 'window', property: 'confirm', message: '確認は runDanger の操作で行います。' }, ...['scrollBy', 'scrollTo', 'scrollIntoView'].filter((p) => !allowed.includes(p)).map((property) => ({ property, message: 'ページの位置は movePage の操作で動かします。' }))],
    'no-restricted-syntax': ['error', ...syntax],
    'no-restricted-globals': ['error', { name: 'confirm', message: '確認は runDanger の操作で行います。' }],
  };
}
export default [
  { files: ['**/*.js'], languageOptions: { ecmaVersion: 'latest', sourceType: 'module', globals: { ...globals.browser } }, linterOptions: { noInlineConfig: true }, rules: { 'no-undef': 'error', 'no-unused-vars': ['error', { args: 'none', caughtErrors: 'none' }] } },
  { files: ['src/**/*.{ts,tsx}'], languageOptions: { parser, parserOptions: { ecmaFeatures: { jsx: true } } }, linterOptions: { noInlineConfig: true }, rules: rules('') },
  { files: ['src/activity/**/*.{ts,tsx}', 'src/lib/hq/**/*.{ts,tsx}'], rules: rules('', true) },
  ...scoped.map((file) => ({ files: [`src/${file}`], rules: rules(file) })),
];
