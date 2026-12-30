import { Component, computed, DestroyRef, inject, input, signal } from '@angular/core';

const MINUTE = 60_000;
/** Bars are full at a working day, so two hours looks clearly shorter. */
const FULL = 8 * 60 * MINUTE;

/** Shows how much longer someone may read a namespace, as text and as a bar. */
@Component({
  selector: 'app-time-left',
  template: `
    @if (left() !== null) {
      <span class="text">{{ text() }}</span>
      <span class="track" aria-hidden="true"><span class="fill" [style.width.%]="percent()"></span></span>
    }
  `,
  styles: `
    :host { display: block; color: var(--quiet); font-size: 13px; }
    .track { display: block; height: 4px; margin-top: 4px; border-radius: 2px; background: var(--rule); overflow: hidden; }
    .fill { display: block; height: 100%; min-width: 3px; background: var(--harbor); transition: width 1s linear; }
    :host(.soon) { color: var(--amber); }
    :host(.soon) .fill { background: var(--amber); }
  `,
  host: { '[class.soon]': 'soon()' },
})
export class TimeLeft {
  readonly expiresAt = input<string>();
  private readonly now = signal(Date.now());

  protected readonly left = computed(() => {
    const end = this.expiresAt();
    return end ? Math.max(0, Date.parse(end) - this.now()) : null;
  });
  protected readonly percent = computed(() => Math.min(100, ((this.left() ?? 0) / FULL) * 100));
  protected readonly soon = computed(() => {
    const left = this.left();
    return left !== null && left < 15 * MINUTE;
  });
  protected readonly text = computed(() => {
    const left = this.left() ?? 0;
    if (left === 0) return 'Access has ended';
    if (left < MINUTE) return `${Math.ceil(left / 1000)} s of access left`;
    const minutes = Math.floor(left / MINUTE);
    if (minutes < 60) return `${minutes} min of access left`;
    const hours = Math.floor(minutes / 60);
    if (hours < 48) return `${hours} h ${minutes % 60} min of access left`;
    return `${Math.floor(hours / 24)} days of access left`;
  });

  constructor() {
    const timer = setInterval(() => this.now.set(Date.now()), 1000);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }
}
