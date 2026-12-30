import { DatePipe, DecimalPipe } from '@angular/common';
import {
  afterNextRender,
  afterRenderEffect,
  Component,
  computed,
  DestroyRef,
  effect,
  ElementRef,
  inject,
  input,
  model,
  output,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import {
  highlight,
  isValidQuery,
  parseAnsi,
  type LineEntry,
  type LogFormat,
  type LogLevel,
  type Segment,
  type StyledText,
  type Target,
  type TextStyle,
} from '@podstory/core';
import { LogStream, sourceOf, type StreamStatus } from './log-stream';

interface Source {
  readonly key: string;
  /** The shortest name that tells it apart from the others. */
  readonly label: string;
  readonly title: string;
  readonly color: string;
  readonly stopped: string;
}

interface LineRow {
  readonly kind: 'line';
  readonly source: string;
  readonly seq: number;
  readonly index: number;
  readonly time: Date | null;
  readonly ts: string;
  readonly level: LogLevel | null;
  readonly truncated: boolean;
  readonly segments: readonly Segment[];
}

interface GapRow {
  readonly kind: 'gap';
  readonly source: string;
  readonly seq: number;
  readonly index: number;
  readonly skipped: number;
}

/** Rows drawn above and below the visible part. */
const OVERSCAN = 10;
const SOURCE_COLORS = 8;
let nextViewerId = 0;

@Component({
  selector: 'ps-log-viewer',
  imports: [DatePipe, DecimalPipe],
  templateUrl: './log-viewer.html',
  styleUrl: './log-viewer.css',
  host: {
    '[style.--ps-row-height.px]': 'rowHeight()',
    '[style.--_source-width.ch]': 'sourceWidth()',
  },
})
export class LogViewer {
  /**
   * What to read. Several targets are merged into one log in order of time, and
   * each line says where it came from. Changing this clears the view.
   */
  readonly target = input.required<Target | readonly Target[] | null>();
  /** Existing lines to load first. */
  readonly tail = input(200);
  /** Reads the previous run of the container instead of the current one. */
  readonly previous = input(false);
  /** Starts at this time instead of at `tail` lines before the end. */
  readonly since = input<string>();
  readonly toolbar = input(true);
  readonly rowHeight = input(20);

  /** Search text. Matches are highlighted. */
  readonly query = model('');
  /** Keeps the newest line in view. Scrolling up turns it off. */
  readonly follow = model(true);
  /** Freezes the view while the stream stays open. */
  readonly paused = model(false);
  /** Whether JSON lines are shown formatted or as they arrived. */
  readonly format = model<LogFormat>('formatted');

  /** A line was clicked, or chosen with Enter. */
  readonly lineSelected = output<LineEntry>();
  readonly statusChange = output<StreamStatus>();

  protected readonly stream = new LogStream();
  protected readonly id = `ps-log-${nextViewerId++}`;
  protected readonly regex = signal(false);
  protected readonly caseSensitive = signal(false);
  protected readonly activeSeq = signal<number | null>(null);

  private readonly viewport = viewChild.required<ElementRef<HTMLElement>>('viewport');
  private readonly searchBox = viewChild<ElementRef<HTMLInputElement>>('searchBox');
  private readonly viewportHeight = signal(600);
  private readonly scrollTop = signal(0);
  private firstSeq = 0;
  /** The scroll position this component set last, as the browser stored it. */
  private ownScrollTop = 0;

  private readonly targets = computed<readonly Target[]>(() => {
    const target = this.target();
    if (!target) return [];
    return 'pod' in target ? [target] : target;
  });
  private readonly requests = computed(
    () => {
      const since = this.since();
      return this.targets().map((target) => ({
        target,
        previous: this.previous(),
        ...(since ? { since } : { tail: this.tail() }),
      }));
    },
    // Hosts often rebuild the target object. Only a real change opens a stream.
    { equal: (a, b) => JSON.stringify(a) === JSON.stringify(b) },
  );
  private readonly search = computed(() => ({
    text: this.query(),
    regex: this.regex(),
    caseSensitive: this.caseSensitive(),
  }));

  /** Empty for a single target, which needs no labels. */
  protected readonly sources = computed<ReadonlyMap<string, Source>>(() => {
    const targets = this.targets();
    if (targets.length < 2) return new Map();
    const labels = shortLabels(targets);
    const outcomes = this.stream.outcomes();
    return new Map(
      targets.map((target, i) => {
        const key = sourceOf(target);
        const outcome = outcomes.get(key);
        return [
          key,
          {
            key,
            label: labels[i] ?? target.pod,
            title: [target.pod, target.container].filter(Boolean).join(' / '),
            color: `var(--ps-source-${i % SOURCE_COLORS})`,
            stopped: outcome ? describe(outcome) : '',
          },
        ];
      }),
    );
  });

  protected readonly sourceWidth = computed(() =>
    Math.min(24, Math.max(0, ...[...this.sources().values()].map((source) => source.label.length))),
  );

  protected readonly validQuery = computed(() => isValidQuery(this.search()));
  protected readonly total = computed(() => {
    this.stream.version();
    return this.stream.store.length;
  });
  protected readonly matchCount = computed(() => {
    this.stream.version();
    return this.stream.store.matchCount;
  });
  /** Position of the active line among the matches, or -1. */
  protected readonly matchPosition = computed(() => {
    this.stream.version();
    const seq = this.activeSeq();
    if (seq === null) return -1;
    const index = this.stream.store.matchIndexFrom(seq);
    return this.stream.store.matchAt(index) === seq ? index : -1;
  });

  private readonly maxScroll = computed(() =>
    Math.max(0, this.total() * this.rowHeight() - this.viewportHeight()),
  );
  /** Where the view should be. Following always means the very end. */
  private readonly position = computed(() =>
    this.follow() ? this.maxScroll() : Math.min(this.scrollTop(), this.maxScroll()),
  );
  private readonly firstRow = computed(() =>
    Math.max(0, Math.floor(this.position() / this.rowHeight()) - OVERSCAN),
  );
  private readonly rowCount = computed(
    () => Math.ceil(this.viewportHeight() / this.rowHeight()) + 2 * OVERSCAN,
  );
  protected readonly offset = computed(() => this.firstRow() * this.rowHeight());
  protected readonly rows = computed<(LineRow | GapRow)[]>(() => {
    this.stream.version();
    const { store } = this.stream;
    const first = this.firstRow();
    const matcher = store.activeMatcher;
    return store.slice(first, first + this.rowCount()).map((entry, i) => {
      const index = first + i;
      if (entry.kind === 'gap') {
        return { kind: 'gap', source: entry.source, seq: entry.seq, index, skipped: entry.skipped };
      }
      const time = entry.ts ? new Date(entry.ts) : null;
      return {
        kind: 'line',
        source: entry.source,
        seq: entry.seq,
        index,
        ts: entry.ts,
        time: time && !Number.isNaN(time.getTime()) ? time : null,
        level: entry.level,
        truncated: entry.truncated,
        segments: highlight(runsOf(entry, store.format), matcher?.ranges(store.textOf(entry)) ?? []),
      };
    });
  });
  protected readonly activeRowId = computed(() => {
    const seq = this.activeSeq();
    return this.rows().some((row) => row.seq === seq) ? `${this.id}-${seq}` : null;
  });

  protected readonly statusText = computed(() => describe(this.stream.status()));
  protected readonly canRetry = computed(() => {
    const status = this.stream.status();
    return status.kind === 'ended' || status.kind === 'refused';
  });

  constructor() {
    effect(() => {
      const requests = this.requests();
      untracked(() => {
        this.activeSeq.set(null);
        this.firstSeq = 0;
        if (requests.length > 0) {
          this.stream.open(...requests);
        } else {
          this.stream.stop();
          this.stream.update((store) => store.clear());
        }
      });
    });
    effect(() => {
      const search = this.search();
      untracked(() => this.stream.update((store) => store.search(search)));
    });
    effect(() => {
      const format = this.format();
      untracked(() => this.stream.update((store) => store.setFormat(format)));
    });
    effect(() => {
      const paused = this.paused();
      untracked(() => this.stream.setPaused(paused));
    });
    effect(() => {
      const status = this.stream.status();
      untracked(() => this.statusChange.emit(status));
    });
    // A full buffer drops lines at the top. Moving the view up by the same
    // amount keeps the line someone is reading in place.
    effect(() => {
      this.stream.version();
      const first = this.stream.store.at(0)?.seq ?? this.firstSeq;
      const dropped = first - this.firstSeq;
      this.firstSeq = first;
      if (dropped > 0 && !untracked(this.follow)) {
        this.scrollTop.update((top) => Math.max(0, top - dropped * untracked(this.rowHeight)));
      }
    });
    afterRenderEffect({
      write: () => {
        const element = this.viewport().nativeElement;
        const position = this.position();
        if (Math.abs(element.scrollTop - position) < 1) return;
        element.scrollTop = position;
        this.ownScrollTop = element.scrollTop;
      },
    });

    const destroyRef = inject(DestroyRef);
    afterNextRender(() => {
      const element = this.viewport().nativeElement;
      const observer = new ResizeObserver(() => this.viewportHeight.set(element.clientHeight || 600));
      observer.observe(element);
      destroyRef.onDestroy(() => observer.disconnect());
    });
  }

  protected onScroll(): void {
    const { scrollTop, scrollHeight, clientHeight } = this.viewport().nativeElement;
    // The event for a scroll made by this component arrives a frame later, when
    // the user may already have stopped following. Only the user's scrolls count.
    if (scrollTop === this.ownScrollTop) return;
    this.ownScrollTop = -1;
    const atEnd = scrollHeight - scrollTop - clientHeight < this.rowHeight() / 2;
    if (this.follow()) {
      if (atEnd || scrollTop >= this.position() - 1) return;
      this.scrollTop.set(scrollTop);
      this.follow.set(false);
    } else {
      this.scrollTop.set(scrollTop);
      if (atEnd && scrollTop > 0) this.follow.set(true);
    }
  }

  protected toggleFollow(): void {
    if (this.follow()) this.stopFollowing();
    else this.jumpToEnd();
  }

  protected jumpToEnd(): void {
    this.paused.set(false);
    this.follow.set(true);
  }

  protected toggleFormat(): void {
    this.format.update((format) => (format === 'formatted' ? 'raw' : 'formatted'));
  }

  protected select(seq: number): void {
    this.activeSeq.set(seq);
    const { store } = this.stream;
    const entry = store.at(store.indexOf(seq));
    if (entry?.kind === 'line') this.lineSelected.emit(entry);
  }

  /** Moves to the next match, or the previous one, and wraps around. */
  protected goToMatch(step: 1 | -1): void {
    const { store } = this.stream;
    const count = store.matchCount;
    if (count === 0) return;
    const position = this.matchPosition();
    let next: number;
    if (position >= 0) next = position + step;
    else {
      const visible = store.at(Math.floor(this.position() / this.rowHeight()))?.seq ?? 0;
      next = store.matchIndexFrom(this.activeSeq() ?? visible) + (step === 1 ? 0 : -1);
    }
    const seq = store.matchAt(((next % count) + count) % count);
    if (seq !== undefined) this.activate(store.indexOf(seq), 'center');
  }

  protected onSearchKey(event: KeyboardEvent): void {
    if (event.key === 'Enter') this.goToMatch(event.shiftKey ? -1 : 1);
    else if (event.key === 'Escape') {
      this.query.set('');
      this.viewport().nativeElement.focus();
    } else return;
    event.preventDefault();
  }

  protected onKey(event: KeyboardEvent): void {
    if (event.ctrlKey || event.metaKey || event.altKey) return;
    const { store } = this.stream;
    const seq = this.activeSeq();
    const held = seq === null ? -1 : store.indexOf(seq);
    const top = Math.ceil(this.position() / this.rowHeight());
    const page = Math.max(1, Math.floor(this.viewportHeight() / this.rowHeight()) - 1);
    const last = store.length - 1;
    // With no active line yet, start from what is on screen.
    const move = (by: number) =>
      this.activate(held >= 0 ? held + by : by > 0 ? top : Math.min(last, top + page));

    switch (event.key) {
      case 'ArrowDown': move(1); break;
      case 'ArrowUp': move(-1); break;
      case 'PageDown': move(page); break;
      case 'PageUp': move(-page); break;
      case 'Home': this.activate(0); break;
      case 'End': this.activate(last); this.jumpToEnd(); break;
      case 'Enter': if (held >= 0 && seq !== null) this.select(seq); break;
      case ' ': this.paused.update((paused) => !paused); break;
      case 'f': this.toggleFollow(); break;
      case 'n': this.goToMatch(1); break;
      case 'N': this.goToMatch(-1); break;
      case '/': this.searchBox()?.nativeElement.focus(); break;
      default: return;
    }
    event.preventDefault();
  }

  protected color(value: TextStyle['fg']): string | null {
    if (value === undefined) return null;
    return typeof value === 'number' ? `var(--ps-ansi-${value})` : value;
  }

  private stopFollowing(): void {
    this.scrollTop.set(this.position());
    this.follow.set(false);
  }

  /**
   * Makes a line active and scrolls just far enough to show it. Following stops,
   * because new lines would push the active one out of view.
   */
  private activate(index: number, align: 'nearest' | 'center' = 'nearest'): void {
    const { store } = this.stream;
    const target = Math.min(store.length - 1, Math.max(0, index));
    const entry = store.at(target);
    if (!entry) return;
    this.activeSeq.set(entry.seq);
    const height = this.rowHeight();
    const view = this.viewportHeight();
    this.stopFollowing();
    const top = this.position();
    const rowTop = target * height;
    if (rowTop >= top && rowTop + height <= top + view) return;
    const wanted =
      align === 'center' ? rowTop - (view - height) / 2 : rowTop < top ? rowTop : rowTop + height - view;
    this.scrollTop.set(Math.min(this.maxScroll(), Math.max(0, wanted)));
  }
}

/** Drops what all pod names share, so api-7d9-abcde and api-7d9-fghij differ at a glance. */
function shortLabels(targets: readonly Target[]): string[] {
  const pods = [...new Set(targets.map((target) => target.pod))];
  const containers = new Set(targets.map((target) => target.container ?? ''));
  let shared = 0;
  if (pods.length > 1) {
    const words = pods.map((pod) => pod.split('-'));
    const fewest = Math.min(...words.map((list) => list.length));
    let same = 0;
    while (same < fewest - 1 && words.every((list) => list[same] === words[0]?.[same])) same++;
    shared = (words[0] ?? []).slice(0, same).join('-').length + (same > 0 ? 1 : 0);
  }
  return targets.map((target) => {
    if (pods.length === 1) return target.container ?? target.pod;
    const pod = target.pod.slice(shared);
    return containers.size > 1 && target.container ? `${pod}/${target.container}` : pod;
  });
}

function runsOf(entry: LineEntry, format: LogFormat): StyledText[] {
  if (format === 'raw' || !entry.json) return parseAnsi(entry.raw);
  const { message } = entry.json;
  const rest = entry.formatted.slice(message.length);
  const runs: StyledText[] = [];
  if (message) runs.push({ text: message, style: {} });
  if (rest) runs.push({ text: rest, style: { dim: true } });
  return runs;
}

function describe(status: StreamStatus): string {
  switch (status.kind) {
    case 'idle': return 'No container selected';
    case 'connecting': return 'Connecting';
    case 'live': return 'Live';
    case 'reconnecting': return 'Connection lost. Reconnecting';
    case 'refused': return status.message;
    case 'ended':
      switch (status.reason) {
        case 'completed': return 'End of log';
        case 'grant_expired': return 'Your access has expired';
        case 'grant_revoked': return 'Your access was removed';
        case 'session_ended': return 'You were signed out';
        case 'access_check_failed': return 'Stopped, because your access could not be checked';
        case 'source_error': return 'Kubernetes stopped the stream';
        default: return 'The stream ended';
      }
  }
}
