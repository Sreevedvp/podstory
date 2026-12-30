import { computed, DestroyRef, inject, signal } from '@angular/core';
import { LogStore, type EndReason, type ErrorCode, type StreamRequest } from '@podstory/core';
import { PODSTORY_OPTIONS, PodStoryConnection } from './provide';

export type StreamStatus =
  | { readonly kind: 'idle' }
  | { readonly kind: 'connecting' }
  | { readonly kind: 'live' }
  | { readonly kind: 'reconnecting' }
  | { readonly kind: 'ended'; readonly reason: EndReason }
  | { readonly kind: 'refused'; readonly code: ErrorCode; readonly message: string };

type Outcome = Extract<StreamStatus, { kind: 'ended' | 'refused' }>;

/**
 * One log stream as signals. Lines are collected as they arrive and published
 * once per animation frame. Create it in an injection context.
 */
export class LogStream {
  private readonly connection = inject(PodStoryConnection);
  private readonly request = signal<StreamRequest | null>(null);
  private readonly outcome = signal<Outcome | null>(null);
  private readonly changes = signal(0);
  private readonly waiting = signal(0);
  private readonly isPaused = signal(false);
  private frame = 0;
  private stopStream: (() => void) | null = null;

  /** Read `version` first: the store itself is not a signal. */
  readonly store = new LogStore({ capacity: inject(PODSTORY_OPTIONS).capacity ?? 10_000 });
  /** Changes whenever the content of the store does. */
  readonly version = this.changes.asReadonly();
  /** Lines held back while paused. */
  readonly pending = this.waiting.asReadonly();
  readonly paused = this.isPaused.asReadonly();
  readonly status = computed<StreamStatus>(() => {
    const outcome = this.outcome();
    if (outcome) return outcome;
    if (!this.request()) return { kind: 'idle' };
    const state = this.connection.state();
    if (state === 'open') return { kind: 'live' };
    return { kind: state === 'reconnecting' ? 'reconnecting' : 'connecting' };
  });

  constructor() {
    inject(DestroyRef).onDestroy(() => this.stop());
  }

  /** Clears the view and opens a stream, replacing the one before it. */
  open(request: StreamRequest): void {
    this.stop();
    this.store.clear();
    this.changed();
    this.outcome.set(null);
    this.request.set(request);
    this.stopStream = this.connection.client.subscribe(request, {
      onLines: (lines) => {
        this.store.enqueueLines(lines);
        this.publishSoon();
      },
      onGap: (skipped) => {
        this.store.enqueueGap(skipped);
        this.publishSoon();
      },
      onEnd: (reason) => this.outcome.set({ kind: 'ended', reason }),
      onError: (code, message) => this.outcome.set({ kind: 'refused', code, message }),
    });
  }

  /** Closes the stream and keeps the lines. */
  stop(): void {
    this.stopStream?.();
    this.stopStream = null;
    this.request.set(null);
    cancelAnimationFrame(this.frame);
    this.frame = 0;
  }

  /** Opens the same stream again after it ended. */
  retry(): void {
    const request = this.request();
    if (request) this.open(request);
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
