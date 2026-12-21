import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import path from 'node:path';

export function fixtureID(kind, label) {
  if (String(label).startsWith(`${kind}:`)) return label;
  const hash = createHash('sha256').update(String(label)).digest('hex');
  return `${kind}:${hash.slice(0, 8)}-${hash.slice(8, 12)}-7${hash.slice(13, 16)}-8${hash.slice(17, 20)}-${hash.slice(20, 32)}`;
}

const mainSession = fixtureID('session', 'w1');

function read(file, fallback) {
  return existsSync(file) ? JSON.parse(readFileSync(file, 'utf8')) : fallback;
}

export function fixtureAgents(work) {
  return read(path.join(work, 'rex', 'agents.json'), {}).result?.agents ?? [];
}

export function fixtureTabs(work) {
  return read(path.join(work, 'rex', 'tabs.json'), {}).result?.tabs ?? [];
}

export function fixtureAttempts(work, team) {
  const tabs = fixtureTabs(work).filter(tab => tab.label === team || tab.label.startsWith(`worker:${team}/`));
  return Object.fromEntries(fixtureAgents(work).flatMap(agent => {
    const tab = tabs.find(tab => tab.tab_id === agent.tab_id);
    if (!agent.name?.startsWith(`${team}-`) || !tab) return [];
    return [[agent.name, {
      id: fixtureID('attempt', agent.name), label: agent.name, kind: agent.agent || 'codex',
      block_id: fixtureID('block', agent.pane_id), window_id: fixtureID('window', tab.tab_id),
    }]];
  }));
}

function atomically(file, data) {
  const temp = `${file}.${process.pid}.tmp`;
  writeFileSync(temp, JSON.stringify(data));
  renameSync(temp, file);
}

export function registerFixture(state, work) {
  return {
    ...state,
    backend: 'rex',
    workspace: { ...state.workspace, id: fixtureID('session', state.workspace?.id || 'w1') },
    rex_attempts: fixtureAttempts(work, state.team),
  };
}

function argsFor(argv) {
  const end = argv.indexOf('--');
  return { args: end < 0 ? argv : argv.slice(0, end), command: end < 0 ? [] : argv.slice(end + 1) };
}

function ownerFor(agent) {
  const app = agent?.agent || 'codex';
  return { app: app === 'claude' ? 'claude-code' : app, owner: { pid: 31, name: app } };
}

export function runRexFixture(work, argv) {
  const { args, command } = argsFor(argv.filter(arg => !arg.startsWith('--autostart=') && !arg.startsWith('--color=')));
  const flag = name => args.includes(name) ? args[args.indexOf(name) + 1] : '';
  const session = flag('-s') || mainSession;
  const block = flag('-b');
  const dir = path.join(work, 'rex');
  mkdirSync(dir, { recursive: true });
  const dataFile = path.join(dir, 'created.json');
  const created = read(dataFile, { sessions: [], tabs: [], agents: [], closed: [] });
  const save = () => atomically(dataFile, created);
  const agents = [...fixtureAgents(work), ...created.agents].filter(a => !created.closed.includes(fixtureID('block', a.pane_id)));
  const tabs = [...fixtureTabs(work), ...created.tabs].filter(t => !created.closed.includes(fixtureID('window', t.tab_id)));
  const configured = read(path.join(dir, 'workspaces.json'), {}).result?.workspaces;
  const initial = configured?.map(space => ({ session_id: fixtureID('session', space.workspace_id), label: space.label })) ?? [{ session_id: mainSession, label: 'main' }];
  const allSessions = [...initial, ...created.sessions];
  const current = allSessions.find(s => s.session_id === session);
  const agent = agents.find(a => fixtureID('block', a.pane_id) === block);
  const body = () => JSON.parse(readFileSync(0, 'utf8') || '{}');
  const json = value => process.stdout.write(JSON.stringify(value) + '\n');
  switch (args[0]) {
  case 'ls':
    return json({ sessions: allSessions });
  case 'new': {
    const id = fixtureID('session', args[1]);
    created.sessions.push({ session_id: id, label: args[1] });
    save();
    return json({ session_id: id });
  }
  case 'run': {
    const anchor = agents.find(a => fixtureID('block', a.pane_id) === block);
    const label = flag('--label');
    const window = anchor?.tab_id || fixtureID('window', `${session}/${label}`);
    const pane = fixtureID('block', `${session}/${label}/${created.agents.length}`);
    if (!anchor) created.tabs.push({ tab_id: window, label, workspace_id: session });
    const kind = command.includes('claude') ? 'claude' : command.includes('opencode') ? 'opencode' : 'codex';
    created.agents.push({ tab_id: window, pane_id: pane, name: label, agent: kind, agent_status: 'idle', created: true });
    // The real terminal removes the launch environment file before exec.
    const env = command[command.indexOf('hergy-rex') + 1];
    if (command.includes('hergy-rex') && env) rmSync(env, { force: true });
    save();
    return json({ window_id: window, block_ids: [pane] });
  }
  case 'api':
    if (args.includes('session.view')) {
      return json({ session_id: session, label: current?.label, windows: tabs.filter(t => fixtureID('session', t.workspace_id || 'w1') === session).map(t => ({
        window_id: fixtureID('window', t.tab_id), label: t.label,
        layers: [{ blocks: agents.filter(a => a.tab_id === t.tab_id).map(a => ({ block_id: fixtureID('block', a.pane_id), label: a.name })) }],
      })) });
    }
    if (args.includes('session.set_window_label')) {
      const request = body();
      const window = created.tabs.find(t => t.tab_id === request.window_id);
      if (window) window.label = request.label;
      save();
    }
    if (args.includes('session.close_window') || args.includes('block.close')) {
      const request = body();
      created.closed.push(request.window_id || request.block_id);
      save();
    }
    return json({});
  case 'block':
    if (args.includes('process')) {
      return json(agent ? { foreground: ownerFor(agent).owner } : { last_exit: { exit_code: 0 } });
    }
    if (args.includes('program_status')) {
      return json({ records: agent ? [{ ...ownerFor(agent), state: agent.agent_status || 'idle', title: agent.title || agent.terminal_title_stripped, updated_at: agent.status_at || process.env.HERGY_E2E_NOW }] : [] });
    }
    return json({});
  case 'do': {
    const { text } = body();
    if (agent && text) writeFileSync(path.join(dir, `${agent.name}.shown`), text);
    return process.stdout.write('hergy:submitted\nhergy:received\n');
  }
  case 'capture': {
    if (!agent) break;
    const files = [path.join(dir, `${agent.name}.shown`), path.join(dir, 'screens', `${agent.name}.txt`)];
    const file = files.find(existsSync);
    if (file) return process.stdout.write(readFileSync(file, 'utf8'));
    break;
  }
  default:
    return json({});
  }
  process.exitCode = 1;
}

if (process.argv[1] && process.argv[1].endsWith('/rex-fixture.mjs')) {
  runRexFixture(process.env.REX_FIXTURE, process.argv.slice(2));
}
