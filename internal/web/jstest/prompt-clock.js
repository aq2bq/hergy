import { mock } from 'bun:test';
export async function promptClock() {
  const source = await import('../src/templates/prompt-source.js');
  mock.module('../src/templates/prompt-source.js', () => ({ ...source, ...source.createPromptSource({ wait: 0 }) }));
}
