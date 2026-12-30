import type { Target, WireLine } from './protocol.js';

/**
 * How sure an explanation is:
 * - confirmed: Kubernetes reported it
 * - likely: PodStory concludes it from the evidence
 * - exit_confirmed: the exit is a fact, the reason for it is not known
 * - unknown: something ended the container, and nothing says what
 * - none: there is no problem to explain
 */
export type Certainty = 'confirmed' | 'likely' | 'exit_confirmed' | 'unknown' | 'none' | (string & {});

export interface CrashStoryData extends Target {
  readonly container: string;
  readonly node?: string;
  readonly restarts: number;
  readonly state: { readonly kind: string; readonly reason?: string; readonly message?: string };
  readonly cause: {
    readonly rule: string;
    readonly title: string;
    readonly detail: string;
    readonly certainty: Certainty;
    readonly evidence: readonly { readonly label: string; readonly value: string }[];
  };
  readonly log: LogExcerpt;
  readonly events: readonly ClusterEvent[];
  readonly eventsNote?: string;
}

export interface LogExcerpt {
  /** Absent if there is no log. */
  readonly run?: 'previous' | 'current' | (string & {});
  readonly lines: readonly WireLine[];
  /** Explains a missing or shortened log. */
  readonly note?: string;
}

export interface ClusterEvent {
  readonly type: 'Normal' | 'Warning' | (string & {});
  readonly reason: string;
  readonly message: string;
  /** Kind and name, such as Pod/api-1. */
  readonly object: string;
  readonly container?: string;
  readonly count: number;
  readonly firstSeen?: string;
  readonly lastSeen?: string;
}
