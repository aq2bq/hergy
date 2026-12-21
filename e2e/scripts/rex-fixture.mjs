import { createHash } from 'node:crypto';
import { existsSync, readFileSync } from 'node:fs';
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

export function registerFixture(state, work) {
  return {
    ...state,
    backend: 'rex',
    workspace: { ...state.workspace, id: fixtureID('session', state.workspace?.id || 'w1') },
    rex_attempts: fixtureAttempts(work, state.team),
  };
}
