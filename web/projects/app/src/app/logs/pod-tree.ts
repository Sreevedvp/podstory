import { Component, computed, input, output, signal } from '@angular/core';
import type { Container } from '../shared/api';
import { groupPods, healthOf, keyOf, stateOf, type Workload } from './pods';

/** Pods of one namespace. A name opens one log, and a checkbox adds it to others. */
@Component({
  selector: 'app-pod-tree',
  template: `
    @if (podCount() > 8) {
      <input #filter type="search" placeholder="Filter pods" aria-label="Filter pods" [value]="query()" (input)="query.set(filter.value)" />
    }
    @for (workload of shown(); track workload.name) {
      <div class="workload">
        <button type="button" class="toggle" [attr.aria-expanded]="!closed().has(workload.name)" (click)="toggle(workload.name)">
          <span class="arrow" aria-hidden="true"></span>{{ workload.name }}
        </button>
        @if (workload.main.length > 1) {
          <button type="button" class="all" [attr.aria-label]="'Open all ' + workload.name + ' pods'" (click)="openAll(workload)">Open all</button>
        }
      </div>
      @if (!closed().has(workload.name)) {
        @for (pod of workload.pods; track pod.name) {
          <div class="pod" [title]="pod.name + ', ' + pod.state">
            <span class="dot" [class]="pod.health" aria-hidden="true"></span>
            <span class="pod-name">{{ pod.name }}</span>
            @if (pod.health === 'red') {
              <span class="trouble">{{ pod.state }}</span>
            }
          </div>
          @for (c of pod.containers; track c.container) {
            <div class="container" [class.chosen]="isOpen(c)" [title]="state(c)">
              <input type="checkbox" [checked]="isOpen(c)" [attr.aria-label]="'Show ' + c.pod + ' ' + c.container + ' together with others'" (change)="flip(c)" />
              <button type="button" (click)="open.emit([key(c)])">{{ c.container }}</button>
              @if (c.init) {<span class="kind">init</span>}
              @if (pod.containers.length > 1 && health(c) !== 'green') {<span class="dot" [class]="health(c)" aria-hidden="true"></span>}
            </div>
          }
        }
      }
    } @empty {
      <p>{{ podCount() ? 'No pod matches the filter.' : 'No pods are running here.' }}</p>
    }
  `,
  styleUrl: './pod-tree.css',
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
  protected readonly closed = signal<ReadonlySet<string>>(new Set());

  private readonly workloads = computed(() => groupPods(this.containers()));
  protected readonly podCount = computed(() => this.workloads().reduce((n, w) => n + w.pods.length, 0));
  protected readonly shown = computed(() => {
    const query = this.query().trim().toLowerCase();
    if (!query) return this.workloads();
    return this.workloads()
      .map((w) => ({ ...w, pods: w.pods.filter((pod) => pod.name.includes(query)) }))
      .filter((w) => w.pods.length > 0);
  });

  protected isOpen(c: Container): boolean {
    return this.selected().includes(keyOf(c));
  }

  protected flip(c: Container): void {
    const key = keyOf(c);
    this.open.emit(this.isOpen(c) ? this.selected().filter((k) => k !== key) : [...this.selected(), key]);
  }

  protected openAll(workload: Workload): void {
    this.open.emit(workload.main.map(keyOf));
  }

  protected toggle(name: string): void {
    this.closed.update((closed) => {
      const next = new Set(closed);
      if (!next.delete(name)) next.add(name);
      return next;
    });
  }
}
