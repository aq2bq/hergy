import type { CDPSession } from '@playwright/test';

type Save = (name: string, body: string, contentType: string) => Promise<void>;

async function beforeDeadline<T>(read: () => Promise<T>, timeout: number): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    const deadline = new Promise<never>((_, reject) => {
      timer = setTimeout(() => reject(new Error('no reply before the diagnostic deadline')), timeout);
    });
    return await Promise.race([read(), deadline]);
  } finally {
    clearTimeout(timer);
  }
}

export function diagnosticRecorder(save: Save, timeout = 2_000) {
  async function run<T>(stage: string, read: () => Promise<T>): Promise<T | undefined> {
    try {
      return await beforeDeadline(read, timeout);
    } catch (error) {
      // Even a failed artifact write must leave the original test error intact.
      await beforeDeadline(() => save(stage + '-error', String(error), 'text/plain'), timeout).catch(() => {});
    }
  }

  async function capture(name: string, read: () => Promise<unknown>, contentType = 'application/json') {
    const value = await run(name, read);
    if (value !== undefined) {
      await run(name, () => save(name, contentType === 'application/json' ? JSON.stringify(value) : String(value), contentType));
    }
  }

  return { run, capture };
}

type Recorder = ReturnType<typeof diagnosticRecorder>;

export async function startCDPDiagnostics(
  record: Recorder,
  openPage: () => Promise<CDPSession>,
  openBrowser?: () => Promise<CDPSession>,
) {
  const [page, browser] = await Promise.all([
    record.run('page-cdp-connect', openPage),
    openBrowser && record.run('browser-cdp-connect', openBrowser),
  ]);
  const scripts = new Map<string, string>();
  const targets: unknown[] = [];
  const [debuggerReady, profiling] = await Promise.all([
    page && record.run('Debugger.enable', async () => {
      page.on('Debugger.scriptParsed', ({ scriptId, url }) => scripts.set(scriptId, url));
      await page.send('Debugger.enable');
      return true;
    }),
    page && record.run('Profiler.start', async () => {
      await page.send('Profiler.enable');
      await page.send('Profiler.setSamplingInterval', { interval: 1_000 });
      await page.send('Profiler.start');
      return true;
    }),
    page && browser && record.run('browser-target-discovery', async () => {
      const { targetInfo: { targetId } } = await page.send('Target.getTargetInfo');
      for (const event of ['Target.targetCrashed', 'Target.targetDestroyed'] as const) {
        browser.on(event, (details) => {
          if (details.targetId === targetId) targets.push({ event, time: new Date().toISOString(), ...details });
        });
      }
      await browser.send('Target.setDiscoverTargets', { discover: true, filter: [{ type: 'page' }] });
    }),
  ]);

  async function stack(session: CDPSession) {
    type CallFrame = { functionName: string; location: { scriptId: string; lineNumber: number; columnNumber?: number }; url: string };
    let onPaused: ((payload: { reason: string; callFrames: CallFrame[] }) => void) | undefined;
    let paused = false;
    try {
      await record.capture('page-stack', () => new Promise((resolve, reject) => {
        onPaused = ({ reason, callFrames }) => {
          if (reason !== 'other') return;
          paused = true;
          resolve(callFrames.map(({ functionName, location, url }) => ({
            functionName, ...location, url: scripts.get(location.scriptId) ?? url,
          })));
        };
        session.on('Debugger.paused', onPaused);
        void session.send('Debugger.pause').catch(reject);
      }));
    } finally {
      if (onPaused) session.off('Debugger.paused', onPaused);
      if (paused) await record.run('Debugger.resume', () => session.send('Debugger.resume'));
    }
  }

  return async function finish(failed: boolean, keepProfile: boolean) {
    if (page && debuggerReady && failed) await stack(page);
    if (page && profiling) {
      if (keepProfile) await record.capture('page-cpu', () => page.send('Profiler.stop'));
      else await record.run('Profiler.stop', () => page.send('Profiler.stop'));
    }
    if (failed && browser) await record.capture('page-target-events', async () => targets);
    await Promise.all([
      page && record.run('page-cdp-detach', () => page.detach()),
      browser && record.run('browser-cdp-detach', () => browser.detach()),
    ]);
  };
}
