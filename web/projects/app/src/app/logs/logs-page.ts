import { httpResource } from '@angular/common/http';
import { Component, computed, inject, input, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { LogViewer } from '@podstory/angular';
import type { LineEntry, Target } from '@podstory/core';
import { errorText, reloadEvery, type Container, type Namespace } from '../shared/api';
import { Shell } from '../shared/shell';
import { PodTree } from './pod-tree';
import { healthOf, keyOf, stateOf } from './pods';
import { TimeLeft } from './time-left';

/** The server allows 20 streams for each tab. */
const MAX_OPEN = 12;

@Component({
  selector: 'app-logs-page',
  imports: [LogViewer, PodTree, RouterLink, Shell, TimeLeft],
  templateUrl: './logs-page.html',
  styleUrl: './logs-page.css',
})
export class LogsPage {
  private readonly router = inject(Router);

  // The address holds the selection, so a link opens the same logs.
  readonly ns = input<string>();
  /** One "pod/container" or several. */
  readonly log = input<string | string[]>();
  readonly view = input<string>();

  protected readonly errorText = errorText;
  protected readonly healthOf = healthOf;
  protected readonly stateOf = stateOf;
  protected readonly keyOf = keyOf;
  protected readonly maxOpen = MAX_OPEN;
  protected readonly line = signal<LineEntry | null>(null);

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

  protected readonly selected = computed<string[]>(() => {
    const log = this.log();
    return [...new Set(log === undefined ? [] : [log].flat())];
  });
  /** What the address names, even if a pod has gone: its log may still open. */
  protected readonly targets = computed<Target[]>(() => {
    const namespace = this.namespace()?.name;
    if (!namespace) return [];
    return this.selected()
      .slice(0, MAX_OPEN)
      .map((key) => {
        const [pod = '', container] = key.split('/');
        return { namespace, pod, ...(container ? { container } : {}) };
      });
  });
  protected readonly split = computed(() => this.view() === 'split' && this.targets().length > 1);
  /** Facts about the one open container, if the cluster still knows it. */
  protected readonly facts = computed(() => {
    const [key, ...others] = this.selected();
    if (!key || others.length > 0 || !this.containers.hasValue()) return undefined;
    return this.containers.value().find((c) => keyOf(c) === key || c.pod === key);
  });

  constructor() {
    reloadEvery(10_000, this.containers, computed(() => this.namespace() !== undefined));
    reloadEvery(30_000, this.namespaces, computed(() => true));
  }

  protected show(log: string[]): void {
    this.line.set(null);
    void this.router.navigate([], { queryParams: { ns: this.namespace()?.name, log, view: this.view() } });
  }

  protected without(target: Target): string[] {
    return this.selected().filter((key) => key !== keyOf(target));
  }

  protected setView(view: 'split' | null): void {
    void this.router.navigate([], { queryParams: { view }, queryParamsHandling: 'merge' });
  }

  protected details(line: LineEntry): string {
    return line.json ? JSON.stringify(JSON.parse(line.plain), null, 2) : line.plain;
  }
}
