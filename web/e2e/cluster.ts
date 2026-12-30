import { execFileSync } from 'node:child_process';

export function kubectl(...args: string[]): string {
  return execFileSync('kubectl', args, { encoding: 'utf8', maxBuffer: 64 * 1024 * 1024 });
}

/**
 * Log requests that the API server is serving right now, from its own metrics. The
 * ones that were open before the tests, such as in someone's own browser, do not count.
 */
export function openLogStreams(): number {
  return allLogStreams() - Number(process.env['PODSTORY_OTHER_STREAMS'] ?? 0);
}

export function allLogStreams(): number {
  return kubectl('get', '--raw', '/metrics')
    .split('\n')
    .filter((line) => line.startsWith('apiserver_longrunning_requests{') && line.includes('subresource="log"'))
    .reduce((sum, line) => sum + Number(line.slice(line.lastIndexOf(' '))), 0);
}

export interface PodInfo {
  readonly name: string;
  readonly node: string;
}

export function pods(namespace: string, app: string): PodInfo[] {
  const list = JSON.parse(kubectl('get', 'pods', '-n', namespace, '-l', `app=${app}`, '-o', 'json')) as {
    items: { metadata: { name: string; deletionTimestamp?: string }; spec: { nodeName: string } }[];
  };
  return list.items
    .filter((pod) => !pod.metadata.deletionTimestamp)
    .map((pod) => ({ name: pod.metadata.name, node: pod.spec.nodeName }));
}
