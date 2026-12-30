import { effect, Injectable, signal } from '@angular/core';

const KEY = 'podstory.sidebar';
export const MIN_WIDTH = 220;
export const MAX_WIDTH = 560;
const DEFAULT_WIDTH = 280;

/** Width of the sidebar, remembered in this browser and shared by all pages. */
@Injectable({ providedIn: 'root' })
export class Sidebar {
  private readonly saved = read();
  readonly width = signal(this.saved.width);
  /** Only a narrow strip with icons is left. */
  readonly collapsed = signal(this.saved.collapsed);

  constructor() {
    effect(() => {
      const state = JSON.stringify({ width: this.width(), collapsed: this.collapsed() });
      try {
        localStorage.setItem(KEY, state);
      } catch {
        // Some browsers block storage. The sidebar then starts at its normal width.
      }
    });
  }

  resize(width: number): void {
    this.width.set(Math.round(Math.min(MAX_WIDTH, Math.max(MIN_WIDTH, width))));
  }

  reset(): void {
    this.width.set(DEFAULT_WIDTH);
  }
}

function read(): { width: number; collapsed: boolean } {
  try {
    const { width, collapsed } = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Record<string, unknown>;
    return {
      width: typeof width === 'number' && width >= MIN_WIDTH && width <= MAX_WIDTH ? width : DEFAULT_WIDTH,
      collapsed: collapsed === true,
    };
  } catch {
    return { width: DEFAULT_WIDTH, collapsed: false };
  }
}
