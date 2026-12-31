import { NgTemplateOutlet } from '@angular/common';
import { Component, computed, input, output, signal } from '@angular/core';
import type { Container } from '../shared/api';
import { groupPods, healthOf, keyOf, stateOf, type PodItem, type Workload } from './pods';

/** With more pods than this, groups without a problem start closed. */
const OPEN_LIMIT = 30;

/**
 * Pods of one namespace, one line for each. A name opens one log, and a checkbox
 * adds it to the ones that are open.
 */
@Component({
  selector: 'app-pod-tree',
  imports: [NgTemplateOutlet],
  templateUrl: './pod-tree.html',
  styleUrl: './pod-tree.css',
  host: { '[class.several]': 'selected().length > 1' },
})
export class PodTree {
  readonly containers = input.required<readonly Container[]>();
  /** Keys of the open containers. */
  readonly selected = input.required<readonly string[]>();
  /** The keys that should be open from now on. */
  readonly open = output<string[]>();

  protected readonly key = keyOf;
  protected readonly state = stateOf;
  protected readonly health = healthOf;
  protected readonly query = signal('');
  protected readonly onlyTrouble = signal(false);
  /** What the user opened or closed. Everything else follows the default. */
  private readonly toggled = signal<ReadonlyMap<string, boolean>>(new Map());

  private readonly workloads = computed(() => groupPods(this.containers()));
  private readonly pods = computed(() => this.workloads().flatMap((w) => w.pods));
  protected readonly podCount = computed(() => this.pods().length);
  protected readonly troubleCount = computed(() => this.pods().filter((pod) => pod.health === 'red').length);
  protected readonly shown = computed(() => {
    const query = this.query().trim().toLowerCase();
    const onlyTrouble = this.onlyTrouble() && this.troubleCount() > 0;
    return this.workloads()
      .map((w) => ({
        ...w,
        pods: w.pods.filter((pod) => pod.name.includes(query) && (!onlyTrouble || pod.health === 'red')),
      }))
      .filter((w) => w.pods.length > 0)
      .toSorted((a, b) => Number(troubled(b) > 0) - Number(troubled(a) > 0));
  });

  protected readonly troubled = troubled;

  protected isWorkloadOpen(workload: Workload): boolean {
    return (
      this.toggled().get(workload.name) ??
      (this.podCount() <= OPEN_LIMIT ||
        this.query() !== '' ||
        troubled(workload) > 0 ||
        workload.pods.some((pod) => this.isPodChosen(pod)))
    );
  }

  /** In a long list, a group that nobody opened shows only what matters in it. */
  protected visiblePods(workload: Workload): readonly PodItem[] {
    const all = this.podCount() <= OPEN_LIMIT || this.query() !== '' || this.toggled().has(workload.name);
    return all ? workload.pods : workload.pods.filter((pod) => pod.health === 'red' || this.isPodChosen(pod));
  }

  protected showAll(workload: Workload): void {
    this.toggle(workload.name, false);
  }

  /** Containers are listed for an open pod, and on request. */
  protected isPodOpen(pod: PodItem): boolean {
    return pod.containers.length > 1 && (this.toggled().get('/' + pod.name) ?? this.isPodChosen(pod));
  }

  protected toggle(name: string, open: boolean): void {
    this.toggled.update((toggled) => new Map(toggled).set(name, !open));
  }

  protected isOpen(c: Container): boolean {
    return this.selected().includes(keyOf(c));
  }

  protected isPodChosen(pod: PodItem): boolean {
    return pod.containers.some((c) => this.isOpen(c));
  }

  protected flip(c: Container): void {
    const key = keyOf(c);
    this.open.emit(this.isOpen(c) ? this.selected().filter((k) => k !== key) : [...this.selected(), key]);
  }

  protected openAll(workload: Workload): void {
    this.open.emit(workload.pods.map((pod) => keyOf(pod.main)));
  }
}

function troubled(workload: Workload): number {
  return workload.pods.filter((pod) => pod.health === 'red').length;
}
