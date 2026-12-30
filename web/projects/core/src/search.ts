import type { StyledText, TextStyle } from './ansi.js';

export interface SearchQuery {
  readonly text: string;
  readonly regex?: boolean;
  readonly caseSensitive?: boolean;
}

/** Start (inclusive) and end (exclusive) of one match. */
export type MatchRange = readonly [start: number, end: number];

export interface Matcher {
  test(text: string): boolean;
  ranges(text: string): MatchRange[];
}

export interface Segment {
  readonly text: string;
  readonly style: TextStyle;
  readonly match: boolean;
}

/** Highlights beyond this many per line add nothing but DOM nodes. */
const MAX_RANGES = 200;

/**
 * Builds a matcher. An empty query gives null, and so does an invalid regular
 * expression, which isValidQuery reports.
 */
export function createMatcher(query: SearchQuery | string): Matcher | null {
  const pattern = toRegExp(typeof query === 'string' ? { text: query } : query);
  if (!pattern) return null;
  return {
    test: (text) => {
      pattern.lastIndex = 0;
      return pattern.test(text);
    },
    ranges: (text) => {
      // matchAll starts at lastIndex, which test() moves.
      pattern.lastIndex = 0;
      const ranges: MatchRange[] = [];
      for (const match of text.matchAll(pattern)) {
        if (match[0].length > 0) ranges.push([match.index, match.index + match[0].length]);
        if (ranges.length >= MAX_RANGES) break;
      }
      return ranges;
    },
  };
}

export function isValidQuery(query: SearchQuery): boolean {
  return query.text === '' || toRegExp(query) !== null;
}

function toRegExp(query: SearchQuery): RegExp | null {
  if (!query.text) return null;
  const source = query.regex ? query.text : query.text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  try {
    return new RegExp(source, query.caseSensitive ? 'gu' : 'giu');
  } catch {
    return null;
  }
}

/** Cuts styled runs at match edges, so one element is needed per segment. */
export function highlight(runs: readonly StyledText[], ranges: readonly MatchRange[]): Segment[] {
  const segments: Segment[] = [];
  let offset = 0;
  let next = 0;
  for (const run of runs) {
    const end = offset + run.text.length;
    let position = offset;
    while (position < end) {
      while (next < ranges.length && (ranges[next] as MatchRange)[1] <= position) next++;
      const range = ranges[next];
      const inside = range !== undefined && range[0] <= position;
      const stop = Math.min(end, range === undefined ? end : inside ? range[1] : range[0]);
      segments.push({
        text: run.text.slice(position - offset, stop - offset),
        style: run.style,
        match: inside,
      });
      position = stop;
    }
    offset = end;
  }
  return segments;
}
