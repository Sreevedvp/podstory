import type { Container } from '../shared/api';

export type Health = 'green' | 'amber' | 'red' | 'grey';

export interface PodItem {
  readonly name: string;
  readonly node: string;
  readonly restarts: number;
  readonly containers: readonly Container[];
  /** The container to open for the pod: a failing one, or else the first. */
  readonly main: Container;
  readonly health: Health;
  readonly state: string;
}

export interface Workload {
  readonly name: string;
  /** Failing pods come first. */
  readonly pods: readonly PodItem[];
}

/** Reasons a container waits during a normal start. */
const STARTING = new Set(['ContainerCreating', 'PodInitializing', undefined, '']);

export function healthOf(c: Container): Health {
  if (c.state === 'running') return c.ready ? 'green' : 'amber';
  if (c.state === 'terminated') return c.reason === 'Completed' ? 'grey' : 'red';
  return STARTING.has(c.reason) ? 'amber' : 'red';
}

export function stateOf(c: Container): string {
  if (c.state === 'running') return c.ready ? 'Running' : 'Running, not ready';
  return c.reason || (c.state === 'waiting' ? 'Waiting' : 'Stopped');
}

/** The key of a container in the address. Kubernetes names never hold a slash. */
export function keyOf(c: { readonly pod: string; readonly container?: string }): string {
  return c.container ? `${c.pod}/${c.container}` : c.pod;
}

/** Groups pods by the name that their Deployment or similar gave them. */
export function groupPods(containers: readonly Container[]): Workload[] {
  const order: Health[] = ['red', 'amber', 'green', 'grey'];
  const pods = [...Map.groupBy(containers, (c) => c.pod)].map(([name, list]): PodItem => {
    const worst = list.toSorted((a, b) => order.indexOf(healthOf(a)) - order.indexOf(healthOf(b)))[0]!;
    return {
      name,
      node: list[0]!.node ?? '',
      restarts: list.reduce((sum, c) => sum + c.restarts, 0),
      containers: list,
      main: list.find((c) => !c.init && healthOf(c) === 'red') ?? list.find((c) => !c.init) ?? list[0]!,
      health: healthOf(worst),
      state: stateOf(worst),
    };
  });
  return [...Map.groupBy(pods, (pod) => pod.name.replace(/(-[a-z0-9]{8,10})?-[a-z0-9]{5}$/, ''))].map(
    ([name, group]) => ({
      name,
      pods: group.toSorted((a, b) => Number(b.health === 'red') - Number(a.health === 'red')),
    }),
  );
}
