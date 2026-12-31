import { NgTemplateOutlet } from '@angular/common';
import { httpResource } from '@angular/common/http';
import { Component, computed, inject, input, signal } from '@angular/core';
import { Tab, TabContent, TabList, TabPanel, Tabs } from '@angular/aria/tabs';
import { Router, RouterLink } from '@angular/router';
import { LogViewer } from '@podstory/angular';
import type { LineEntry, Target } from '@podstory/core';
import { errorText, reloadEvery, type Container, type Grant, type Namespace, type Preset } from '../shared/api';
import { momentText, rangeText } from '../access/times';
import { Session } from '../shared/session';
import { Shell } from '../shared/shell';
import { PodTree } from './pod-tree';
import { PresetView } from './preset-view';
import { healthOf, keyOf, stateOf } from './pods';
import { TimeLeft } from './time-left';

/** The server allows 20 streams for each tab. */
const MAX_OPEN = 12;

@Component({
  selector: 'app-logs-page',
  imports: [LogViewer, NgTemplateOutlet, PodTree, PresetView, RouterLink, Shell, Tab, TabContent, TabList, TabPanel, Tabs, TimeLeft],
  templateUrl: './logs-page.html',
  styleUrl: './logs-page.css',
})
export class LogsPage {
  private readonly router = inject(Router);
  private readonly session = inject(Session);

  // The address holds the selection, so a link opens the same logs.
  readonly ns = input<string>();
  /** One "pod/container" or several. */
  readonly log = input<string | string[]>();
  readonly view = input<string>();
  /** ID of the open preset, or absent for the live log. */
  readonly ask = input<string>();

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
  /**
   * The name alone. The list of namespaces is loaded again and again, and each time
   * its objects are new. Depending on them would drop and redraw the pods.
   */
  private readonly namespaceName = computed(() => this.namespace()?.name);
  /** Own access that begins later, for people who would otherwise see nothing. */
  private readonly grants = httpResource<Grant[]>(() =>
    this.namespaces.hasValue() && !this.namespace() ? '/api/grants' : undefined,
  );
  protected readonly opening = computed(() => {
    const me = this.session.me()?.email;
    const all = this.grants.hasValue() ? this.grants.value() : [];
    return all.filter((g) => g.email === me && !g.active && g.opensAt);
  });
  protected readonly momentText = momentText;
  protected readonly rangeText = rangeText;

  protected readonly containers = httpResource<Container[]>(() => {
    const name = this.namespaceName();
    return name ? `/api/namespaces/${encodeURIComponent(name)}/pods` : undefined;
  });

  private readonly presets = httpResource<Preset[]>(() => '/api/presets');
  private readonly allPresets = computed(() => (this.presets.hasValue() ? this.presets.value() : []));
  protected readonly podPresets = computed(() => this.allPresets().filter((p) => p.needsPod));
  protected readonly namespacePresets = computed(() => this.allPresets().filter((p) => !p.needsPod));
  protected readonly tab = computed(() =>
    this.podPresets().some((p) => p.id === this.ask()) ? this.ask()! : 'live',
  );

  protected readonly selected = computed<string[]>(() => {
    const log = this.log();
    return [...new Set(log === undefined ? [] : [log].flat())];
  });
  /** What the address names, even if a pod has gone: its log may still open. */
  protected readonly targets = computed<Target[]>(() => {
    const namespace = this.namespaceName();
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
    reloadEvery(10_000, this.containers, computed(() => this.namespaceName() !== undefined));
    reloadEvery(30_000, this.namespaces, computed(() => true));
  }

  protected show(log: string[], ask?: string): void {
    this.line.set(null);
    // Going through broken pods keeps the question that is open.
    const question = ask ?? (log.length === 1 ? this.ask() : undefined);
    void this.router.navigate([], {
      queryParams: { ns: this.namespace()?.name, log, view: this.view(), ask: question },
    });
  }

  protected without(target: Target): string[] {
    return this.selected().filter((key) => key !== keyOf(target));
  }

  protected openTab(id: string | undefined): void {
    if (id === undefined || id === this.tab()) return;
    void this.router.navigate([], {
      queryParams: { ask: id === 'live' ? null : id },
      queryParamsHandling: 'merge',
    });
  }

  protected setView(view: 'split' | null): void {
    void this.router.navigate([], { queryParams: { view }, queryParamsHandling: 'merge' });
  }

  protected details(line: LineEntry): string {
    return line.json ? JSON.stringify(JSON.parse(line.plain), null, 2) : line.plain;
  }
}
