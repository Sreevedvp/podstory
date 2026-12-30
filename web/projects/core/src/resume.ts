import type { WireLine } from './protocol.js';

interface Instant {
  readonly second: number;
  readonly nano: number;
}

const TIMESTAMP = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})$/;

/** Date keeps only milliseconds, but log timestamps have nanoseconds. */
function parseInstant(ts: string): Instant | null {
  const match = TIMESTAMP.exec(ts);
  if (!match) return null;
  const ms = Date.parse(`${match[1]}${match[3]}`);
  if (Number.isNaN(ms)) return null;
  return { second: ms / 1000, nano: Number((match[2] ?? '').padEnd(9, '0')) };
}

function isLater(a: Instant, b: Instant): boolean {
  return a.second !== b.second ? a.second > b.second : a.nano > b.nano;
}

/**
 * Remembers enough of a stream to continue it on a new connection.
 *
 * Kubernetes applies "since" in whole seconds, so a resumed stream repeats the
 * last second. This keeps the lines of that second with a count for each, and
 * removes exactly that many repeats. A line that was really logged twice stays.
 */
export class ResumePoint {
  private lastTs = '';
  private last: Instant | null = null;
  private recent = new Map<string, number>();
  private repeats: Map<string, number> | null = null;
  private repeatSecond = 0;

  /** Time to resume from, or undefined if no timestamp has arrived. */
  get since(): string | undefined {
    return this.lastTs || undefined;
  }

  /** Call when a new connection continues the stream. */
  resume(): void {
    if (!this.last) return;
    this.repeats = new Map(this.recent);
    this.repeatSecond = this.last.second;
  }

  /** Returns the lines that are new, and remembers them. */
  accept(lines: readonly WireLine[]): WireLine[] {
    return lines.filter((line) => {
      const instant = parseInstant(line.ts);
      if (!instant) return true;
      if (this.repeats && this.isRepeat(line, instant, this.repeats)) return false;
      this.remember(line, instant);
      return true;
    });
  }

  private isRepeat(line: WireLine, instant: Instant, repeats: Map<string, number>): boolean {
    if (instant.second < this.repeatSecond) return true;
    if (instant.second > this.repeatSecond) {
      this.repeats = null;
      return false;
    }
    const key = keyOf(line);
    const left = repeats.get(key) ?? 0;
    if (left === 0) return false;
    repeats.set(key, left - 1);
    return true;
  }

  private remember(line: WireLine, instant: Instant): void {
    if (!this.last || instant.second > this.last.second) this.recent = new Map();
    if (!this.last || isLater(instant, this.last)) {
      this.last = instant;
      this.lastTs = line.ts;
    }
    if (instant.second === this.last.second) {
      const key = keyOf(line);
      this.recent.set(key, (this.recent.get(key) ?? 0) + 1);
    }
  }
}

function keyOf(line: WireLine): string {
  return `${line.ts} ${line.text}`;
}
