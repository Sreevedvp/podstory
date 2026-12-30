import { computed, DestroyRef, inject, signal } from '@angular/core';
import { LogStore, type EndReason, type ErrorCode, type StreamRequest, type Target } from '@podstory/core';
import { PODSTORY_OPTIONS, PodStoryConnection } from './provide';

export type StreamStatus =
  | { readonly kind: 'idle' }
  | { readonly kind: 'connecting' }
  | { readonly kind: 'live' }
  | { readonly kind: 'reconnecting' }
  | { readonly kind: 'ended'; readonly reason: EndReason }
  | { readonly kind: 'refused'; readonly code: ErrorCode; readonly message: string };

/** Names a container inside one viewer. */
export function sourceOf(target: Target): string {
  return [target.namespace, target.pod, target.container ?? ''].join('/');
}

/** Time for every source to send its first lines, so that they can be sorted. */
const MERGE_DELAY = 400;

type Outcome = Extract<StreamStatus, { kind: 'ended' | 'refused' }>;

/**
 * One log stream, or several merged into one, as signals. Lines are collected as they arrive and published
 * once per animation frame. Create it in an injection context.
 */
export class LogStream {
  private readonly connection = inject(PodStoryConnection);
  private readonly requests = signal<readonly StreamRequest[]>([]);
  private readonly results = signal<ReadonlyMap<string, Outcome>>(new Map());
  private readonly changes = signal(0);
  private readonly waiting = signal(0);
  private readonly isPaused = signal(false);
  private frame = 0;
  private mergeTimer: ReturnType<typeof setTimeout> | undefined;
  private stopStreams: (() => void)[] = [];

  /** Read `version` first: the store itself is not a signal. */
  readonly store = new LogStore({ capacity: inject(PODSTORY_OPTIONS).capacity ?? 10_000 });
  /** Changes whenever the content of the store does. */
  readonly version = this.changes.asReadonly();
  /** Lines held back while paused. */
  readonly pending = this.waiting.asReadonly();
  readonly paused = this.isPaused.asReadonly();
  readonly status = computed<StreamStatus>(() => {
    const count = this.requests().length;
    if (count === 0) return { kind: 'idle' };
    // Several streams count as live until the last one has stopped.
    const results = [...this.results().values()];
    if (results.length === count && results[0]) return results[0];
    const state = this.connection.state();
    if (state === 'open') return { kind: 'live' };
    return { kind: state === 'reconnecting' ? 'reconnecting' : 'connecting' };
  });

  /** Why streams stopped, by source. */
  readonly outcomes = this.results.asReadonly();

  constructor() {
    inject(DestroyRef).onDestroy(() => this.stop());
  }

  /** Clears the view and opens these streams, replacing the ones before. */
  open(...requests: StreamRequest[]): void {
    this.stop();
    this.store.clear();
    this.changed();
    this.results.set(new Map());
    this.requests.set(requests);
    if (requests.length > 1) {
      this.mergeTimer = setTimeout(() => {
        this.mergeTimer = undefined;
        this.publishSoon();
      }, MERGE_DELAY);
    }
    this.stopStreams = requests.map((request) => {
      const source = sourceOf(request.target);
      const stopped = (outcome: Outcome) =>
        this.results.update((results) => new Map(results).set(source, outcome));
      return this.connection.client.subscribe(request, {
        onLines: (lines) => {
          this.store.enqueueLines(lines, source);
          this.publishSoon();
        },
        onGap: (skipped) => {
          this.store.enqueueGap(skipped, source);
          this.publishSoon();
        },
        onEnd: (reason) => stopped({ kind: 'ended', reason }),
        onError: (code, message) => stopped({ kind: 'refused', code, message }),
      });
    });
  }

  /** Closes the streams and keeps the lines. */
  stop(): void {
    for (const stop of this.stopStreams) stop();
    this.stopStreams = [];
    this.requests.set([]);
    clearTimeout(this.mergeTimer);
    this.mergeTimer = undefined;
    cancelAnimationFrame(this.frame);
    this.frame = 0;
  }

  /** Opens the same streams again after they ended. */
  retry(): void {
    this.open(...this.requests());
  }

  /** Holds new lines back. The stream stays open, and the queue is bounded. */
  setPaused(paused: boolean): void {
    this.isPaused.set(paused);
    if (!paused) this.publishSoon();
  }

  /** Changes the store and publishes the result. */
  update(change: (store: LogStore) => void): void {
    change(this.store);
    this.changed();
  }

  private publishSoon(): void {
    if (this.mergeTimer !== undefined) return;
    this.frame ||= requestAnimationFrame(() => {
      this.frame = 0;
      if (this.isPaused()) this.waiting.set(this.store.pending);
      else if (this.store.flush()) this.changed();
    });
  }

  private changed(): void {
    this.waiting.set(this.store.pending);
    this.changes.update((n) => n + 1);
  }
}
