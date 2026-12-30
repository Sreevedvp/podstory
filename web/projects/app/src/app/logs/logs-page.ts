import { httpResource } from '@angular/common/http';
import { Component, computed, input, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { LogViewer } from '@podstory/angular';
import type { LineEntry } from '@podstory/core';
import { errorText, reloadEvery, type Container, type Namespace } from '../shared/api';
import { TimeLeft } from './time-left';

interface Pod {
  readonly name: string;
  /** The generated end of the name, shown quieter than the rest. */
  readonly stem: string;
  readonly suffix: string;
  readonly node: string;
  readonly restarts: number;
  readonly trouble: string;
  readonly containers: readonly Container[];
}

@Component({
  selector: 'app-logs-page',
  imports: [LogViewer, RouterLink, TimeLeft],
  templateUrl: './logs-page.html',
  styleUrl: './logs-page.css',
})
export class LogsPage {
  // The address holds the selection, so a link opens the same log.
  readonly ns = input<string>();
  readonly pod = input<string>();
  readonly container = input<string>();

  protected readonly errorText = errorText;
  protected readonly line = signal<LineEntry | null>(null);
  protected readonly podFilter = signal('');

  protected readonly namespaces = httpResource<Namespace[]>(() => '/api/namespaces');
  protected readonly namespace = computed(() => {
    if (!this.namespaces.hasValue()) return undefined;
    const all = this.namespaces.value();
    const wanted = this.ns();
    return wanted ? all.find((n) => n.name === wanted) : all[0];
  });
  protected readonly containers = httpResource<Container[]>(() => {
    const name = this.namespace()?.name;
    return name ? `/api/namespaces/${encodeURIComponent(name)}/pods` : undefined;
  });
  protected readonly pods = computed(() =>
    this.containers.hasValue() ? groupByPod(this.containers.value()) : [],
  );
  protected readonly shownPods = computed(() => {
    const filter = this.podFilter().trim().toLowerCase();
    return this.pods().filter((pod) => pod.name.includes(filter));
  });
  /** What the address names, even if the pod has gone: its log may still open. */
  protected readonly target = computed(() => {
    const [namespace, pod, container] = [this.namespace()?.name, this.pod(), this.container()];
    return namespace && pod ? { namespace, pod, ...(container ? { container } : {}) } : null;
  });

  constructor() {
    reloadEvery(10_000, this.containers, computed(() => this.namespace() !== undefined));
    reloadEvery(30_000, this.namespaces, computed(() => true));
  }

  protected isCurrent(container: Container): boolean {
    return container.pod === this.pod() && container.container === this.container();
  }

  protected details(line: LineEntry): string {
    return line.json ? JSON.stringify(JSON.parse(line.plain), null, 2) : line.plain;
  }
}

function groupByPod(containers: readonly Container[]): Pod[] {
  const groups = Map.groupBy(containers, (c) => c.pod);
  return [...groups].map(([name, list]) => {
    const suffix = /(-[a-z0-9]{8,10})?-[a-z0-9]{5}$/.exec(name)?.[0] ?? '';
    return {
      name,
      stem: name.slice(0, name.length - suffix.length),
      suffix,
      node: list[0]?.node ?? '',
      restarts: list.reduce((sum, c) => sum + c.restarts, 0),
      trouble: list.find((c) => isTrouble(c))?.reason ?? '',
      containers: list,
    };
  });
}

function isTrouble(c: Container): boolean {
  if (c.state === 'running') return false;
  return !['Completed', 'ContainerCreating', 'PodInitializing', undefined].includes(c.reason);
}
