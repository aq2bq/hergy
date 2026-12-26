import { term } from '../lib/terms.generated.js';
import type { JSX } from 'preact';
import { InstanceFigure } from '../lib/hq/figure.js';
import type { ActivityInstance } from './state.js';
export function Figure({ instance }: { instance: ActivityInstance }): JSX.Element {
  const unknown = instance.workers.some((w) => !instance.crew.some((m) => m.name === w.from));
  return <div class="hq-fig">
    <InstanceFigure instance={instance} turns={instance.turns} W={440} layout="packed" />
    {unknown ? <p class="hq-worker-note">{`雇った${term('member')}を確認できない${term('worker')}がいます。`}</p> : null}
  </div>;
}
