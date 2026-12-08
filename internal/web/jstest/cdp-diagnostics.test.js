import { EventEmitter } from 'node:events';
import { expect, test } from 'bun:test';
import { diagnosticRecorder, startCDPDiagnostics } from '../../../e2e/tests/cdp-diagnostics';

const profile = { profile: { nodes: [], startTime: 1, endTime: 2 } };
const never = () => new Promise(() => {});

class Session extends EventEmitter {
  calls = [];

  constructor(responses = {}) {
    super();
    this.responses = responses;
  }

  async send(method) {
    this.calls.push(method);
    return this.responses[method]?.();
  }

  async detach() {}
}

test('a DOM request without a reply leaves the CPU profile', async () => {
  const saved = new Map();
  const record = diagnosticRecorder(async (name, body) => { saved.set(name, body); }, 0);
  const page = new Session({
    'Debugger.pause': () => page.emit('Debugger.paused', { reason: 'other', callFrames: [] }),
    'Profiler.stop': () => profile,
  });
  const finish = await startCDPDiagnostics(record, async () => page);
  await Promise.all([
    record.capture('page-dom', never, 'text/html'),
    finish(true, true),
  ]);
  expect(saved.get('page-dom-error')).toContain('no reply');
  expect(JSON.parse(saved.get('page-cpu'))).toEqual(profile);
});

test('a missing stack leaves the deadline, the browser event and the returned observations', async () => {
  const saved = new Map();
  const record = diagnosticRecorder(async (name, body) => { saved.set(name, body); }, 0);
  const page = new Session({
    'Target.getTargetInfo': () => ({ targetInfo: { targetId: 'ours' } }),
    'Debugger.pause': never,
    'Profiler.stop': () => profile,
  });
  const browser = new Session();
  const finish = await startCDPDiagnostics(record, async () => page, async () => browser);
  browser.emit('Target.targetCrashed', { targetId: 'unrelated', status: 'crashed' });
  browser.emit('Target.targetDestroyed', { targetId: 'ours' });
  await Promise.all([
    record.capture('page-console', async () => ['last message']),
    finish(true, true),
  ]);
  expect(saved.get('page-stack-error')).toContain('no reply');
  expect(JSON.parse(saved.get('page-cpu'))).toEqual(profile);
  expect(JSON.parse(saved.get('page-console'))).toEqual(['last message']);
  expect(JSON.parse(saved.get('page-target-events'))).toEqual([
    { event: 'Target.targetDestroyed', targetId: 'ours', time: expect.any(String) },
  ]);
  expect(page.calls).not.toContain('Debugger.resume');
});

test('a failed diagnostic leaves other artifacts and the original test error', async () => {
  const saved = new Map();
  const record = diagnosticRecorder(async (name, body) => {
    if (name === 'page-cpu') throw new Error('disk write failed');
    saved.set(name, body);
  });
  const frame = { functionName: 'render', location: { scriptId: '7', lineNumber: 20, columnNumber: 2 }, url: '' };
  const page = new Session({
    'Debugger.enable': () => page.emit('Debugger.scriptParsed', { scriptId: '7', url: '/roles.js' }),
    'Debugger.pause': () => page.emit('Debugger.paused', { reason: 'other', callFrames: [frame] }),
    'Profiler.stop': () => profile,
  });
  const finish = await startCDPDiagnostics(record, async () => page);
  const original = new Error('test action failed');
  const walk = async () => {
    try { throw original; }
    finally {
      await Promise.all([
        record.capture('page-dom', async () => '<html></html>', 'text/html'),
        finish(true, true),
      ]);
    }
  };
  await expect(walk()).rejects.toBe(original);
  expect(saved.get('page-dom')).toBe('<html></html>');
  expect(saved.get('page-cpu-error')).toContain('disk write failed');
  expect(JSON.parse(saved.get('page-stack'))).toEqual([{ functionName: 'render', ...frame.location, url: '/roles.js' }]);
  expect(page.calls.slice(-3)).toEqual(['Debugger.pause', 'Debugger.resume', 'Profiler.stop']);
});
