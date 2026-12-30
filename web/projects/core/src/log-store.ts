import { parseLine, type LogLevel, type ParsedLine } from './parse.js';
import type { WireLine } from './protocol.js';
import { RingBuffer } from './ring-buffer.js';
import { createMatcher, type Matcher, type SearchQuery } from './search.js';

export const DEFAULT_CAPACITY = 10_000;

export interface LineEntry extends ParsedLine {
  readonly kind: 'line';
  /** Grows by one per entry and never repeats, so it works as a tracking key. */
  readonly seq: number;
}

export interface GapEntry {
  readonly kind: 'gap';
  readonly seq: number;
  readonly skipped: number;
}

export type LogEntry = LineEntry | GapEntry;

export type LogFormat = 'formatted' | 'raw';

export interface LogStoreOptions {
  readonly capacity?: number;
}

/**
 * Holds the newest lines of one stream.
 *
 * Incoming data waits in a queue until flush, so a UI can take everything that
 * arrived since its last frame in one step. The queue is as bounded as the
 * buffer: a paused view or a background tab cannot use endless memory.
 */
export class LogStore {
  private readonly entries: RingBuffer<LogEntry>;
  private readonly queue: RingBuffer<WireLine | { readonly skipped: number }>;
  private nextSeq = 0;
  private evictedCount = 0;
  private matcher: Matcher | null = null;
  private matches: number[] = [];
  private matchHead = 0;
  private currentFormat: LogFormat = 'formatted';

  constructor(options: LogStoreOptions = {}) {
    const capacity = options.capacity ?? DEFAULT_CAPACITY;
    this.entries = new RingBuffer(capacity);
    this.queue = new RingBuffer(capacity);
  }

  get length(): number {
    return this.entries.length;
  }

  /** Entries waiting for the next flush. */
  get pending(): number {
    return this.queue.length;
  }

  /** Entries dropped because the buffer was full. */
  get evicted(): number {
    return this.evictedCount;
  }

  get capacity(): number {
    return this.entries.capacity;
  }

  get format(): LogFormat {
    return this.currentFormat;
  }

  get matchCount(): number {
    return this.matches.length - this.matchHead;
  }

  enqueueLines(lines: readonly WireLine[]): void {
    for (const line of lines) if (this.queue.push(line)) this.evictedCount++;
  }

  enqueueGap(skipped: number): void {
    if (skipped > 0 && this.queue.push({ skipped })) this.evictedCount++;
  }

  /** Moves waiting entries into the buffer. Returns false if there were none. */
  flush(): boolean {
    if (this.queue.length === 0) return false;
    for (const item of this.queue) {
      const seq = this.nextSeq++;
      const entry: LogEntry =
        'skipped' in item
          ? { kind: 'gap', seq, skipped: item.skipped }
          : { kind: 'line', seq, ...parseLine(item) };
      const evicted = this.entries.push(entry);
      if (evicted) {
        this.evictedCount++;
        if (this.matches[this.matchHead] === evicted.seq) this.matchHead++;
      }
      if (this.matcher && this.isMatch(entry, this.matcher)) this.matches.push(seq);
    }
    this.queue.clear();
    if (this.matchHead > 1024 && this.matchHead * 2 > this.matches.length) {
      this.matches = this.matches.slice(this.matchHead);
      this.matchHead = 0;
    }
    return true;
  }

  clear(): void {
    this.entries.clear();
    this.queue.clear();
    this.matches = [];
    this.matchHead = 0;
    this.evictedCount = 0;
  }

  at(index: number): LogEntry | undefined {
    return this.entries.at(index);
  }

  slice(start: number, end: number): LogEntry[] {
    return this.entries.slice(start, end);
  }

  /** Position of an entry, or -1 once it has left the buffer. */
  indexOf(seq: number): number {
    const first = this.entries.at(0);
    if (!first) return -1;
    const index = seq - first.seq;
    return index >= 0 && index < this.entries.length ? index : -1;
  }

  setFormat(format: LogFormat): void {
    if (format === this.currentFormat) return;
    this.currentFormat = format;
    this.searchAgain();
  }

  /** Sets the search. Later lines are matched as they are flushed. */
  search(query: SearchQuery | string): void {
    this.matcher = createMatcher(query);
    this.searchAgain();
  }

  get activeMatcher(): Matcher | null {
    return this.matcher;
  }

  /** Sequence number of a match, where 0 is the oldest one still held. */
  matchAt(index: number): number | undefined {
    return index < 0 ? undefined : this.matches[this.matchHead + index];
  }

  /** Index of the first match at or after a sequence number. */
  matchIndexFrom(seq: number): number {
    let low = this.matchHead;
    let high = this.matches.length;
    while (low < high) {
      const middle = (low + high) >> 1;
      if ((this.matches[middle] as number) < seq) low = middle + 1;
      else high = middle;
    }
    return low - this.matchHead;
  }

  /** The text a reader sees, which is also what search looks at. */
  textOf(entry: LineEntry): string {
    return this.currentFormat === 'raw' ? entry.plain : entry.formatted;
  }

  toText(): string {
    const rows: string[] = [];
    for (const entry of this.entries) {
      rows.push(
        entry.kind === 'gap'
          ? `[${entry.skipped} lines skipped]`
          : entry.ts
            ? `${entry.ts} ${entry.plain}`
            : entry.plain,
      );
    }
    return rows.join('\n');
  }

  private searchAgain(): void {
    this.matches = [];
    this.matchHead = 0;
    if (!this.matcher) return;
    for (const entry of this.entries) {
      if (this.isMatch(entry, this.matcher)) this.matches.push(entry.seq);
    }
  }

  private isMatch(entry: LogEntry, matcher: Matcher): boolean {
    return entry.kind === 'line' && matcher.test(this.textOf(entry));
  }
}

export type { LogLevel };
