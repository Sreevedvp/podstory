import { HttpErrorResponse } from '@angular/common/http';
import { effect, type Signal } from '@angular/core';
import type { ClusterEvent, CrashStoryData, LogExcerpt } from '@podstory/core';

export interface Namespace {
  readonly name: string;
  /** When access ends. Absent if it does not. */
  readonly expiresAt?: string;
}

export interface Container {
  readonly namespace: string;
  readonly pod: string;
  readonly container: string;
  readonly node?: string;
  readonly init?: boolean;
  readonly state: 'running' | 'waiting' | 'terminated';
  readonly reason?: string;
  readonly ready: boolean;
  readonly restarts: number;
  readonly lastExit?: string;
}

export interface Preset {
  readonly id: string;
  readonly name: string;
  readonly description: string;
  readonly action: 'story' | 'start' | 'logs' | 'pods' | 'events';
  readonly needsPod: boolean;
}

/** The answer to a preset, in the field that fits its action. */
export interface PresetResult {
  readonly story?: CrashStoryData;
  readonly log?: LogExcerpt;
  readonly pods?: readonly Container[];
  readonly events?: readonly ClusterEvent[];
}

export interface Grant {
  readonly id: string;
  readonly email: string;
  readonly namespace: string;
  readonly role: 'viewer' | 'owner';
  readonly grantedBy: string;
  readonly createdAt: string;
  readonly startsAt: string;
  readonly expiresAt?: string;
  /** Hours of each day, on the clock of the time zone. Absent for whole days. */
  readonly daily?: { readonly from: string; readonly to: string; readonly timeZone: string };
  /** Whether it gives access right now, and until when. */
  readonly active: boolean;
  readonly activeUntil?: string;
  /** When it gives access next. */
  readonly opensAt?: string;
  /** Whether this user may remove it. */
  readonly manageable: boolean;
}

export interface AuditEntry {
  readonly id: number;
  readonly email: string;
  readonly action: string;
  readonly namespace: string;
  readonly pod?: string;
  readonly at: string;
  readonly details: Readonly<Record<string, string | undefined>>;
}

/** The server's own explanation, or a general one if it could not be reached. */
export function errorText(error: unknown): string {
  if (error instanceof HttpErrorResponse) {
    const message: unknown = error.error?.error?.message;
    if (typeof message === 'string') return message;
    if (error.status === 0) return 'The PodStory server cannot be reached.';
  }
  return 'Something went wrong. Reload the page to try again.';
}

/** Reloads a resource at an interval, while the page is visible. */
export function reloadEvery(ms: number, resource: { reload(): boolean }, active: Signal<boolean>): void {
  effect((onCleanup) => {
    if (!active()) return;
    const timer = setInterval(() => document.hidden || resource.reload(), ms);
    onCleanup(() => clearInterval(timer));
  });
}
