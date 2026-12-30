import { describe, expect, it } from 'vitest';
import { LogStore } from '../src/index.js';

const lines = (from: number, to: number) =>
  Array.from({ length: to - from }, (_, i) => ({ ts: '', text: `line ${from + i}` }));

describe('LogStore', () => {
  it('shows new lines only after a flush', () => {
    const store = new LogStore();
    store.enqueueLines(lines(0, 3));
    expect([store.length, store.pending]).toEqual([0, 3]);
    expect(store.flush()).toBe(true);
    expect([store.length, store.pending]).toEqual([3, 0]);
    expect(store.flush()).toBe(false);
  });

  it('keeps both the buffer and the queue bounded', () => {
    const store = new LogStore({ capacity: 10 });
    store.enqueueLines(lines(0, 25));
    expect(store.pending).toBe(10);
    store.flush();
    store.enqueueLines(lines(25, 30));
    store.flush();
    expect(store.length).toBe(10);
    expect(store.evicted).toBe(20);
    expect(store.at(0)).toMatchObject({ plain: 'line 20' });
    expect(store.at(9)).toMatchObject({ plain: 'line 29' });
  });

  it('finds entries by sequence number after eviction', () => {
    const store = new LogStore({ capacity: 5 });
    for (let i = 0; i < 8; i++) {
      store.enqueueLines(lines(i, i + 1));
      store.flush();
    }
    expect(store.indexOf(2)).toBe(-1);
    expect(store.indexOf(3)).toBe(0);
    expect(store.indexOf(7)).toBe(4);
    expect(store.indexOf(8)).toBe(-1);
  });

  it('keeps matches right as lines arrive and leave', () => {
    const store = new LogStore({ capacity: 100 });
    store.search('7');
    for (let i = 0; i < 5000; i += 10) {
      store.enqueueLines(lines(i, i + 10));
      store.flush();
    }
    const expected = store.slice(0, 100).filter((e) => e.kind === 'line' && e.plain.includes('7'));
    expect(store.matchCount).toBe(expected.length);
    expect(store.matchAt(0)).toBe(expected[0]?.seq);
    expect(store.matchAt(store.matchCount - 1)).toBe(expected.at(-1)?.seq);
    expect(store.matchAt(-1)).toBeUndefined();
    expect(store.matchIndexFrom((expected[3]?.seq ?? 0) - 1)).toBe(3);
    store.search('');
    expect(store.matchCount).toBe(0);
  });

  it('searches the text that is on screen', () => {
    const store = new LogStore();
    store.enqueueLines([{ ts: '', text: '{"msg":"hi","id":4}' }]);
    store.flush();
    store.search('id=4');
    expect(store.matchCount).toBe(1);
    store.setFormat('raw');
    expect(store.matchCount).toBe(0);
    store.search('"id":4');
    expect(store.matchCount).toBe(1);
  });

  it('keeps gaps in their place', () => {
    const store = new LogStore();
    store.enqueueLines(lines(0, 1));
    store.enqueueGap(120);
    store.enqueueLines(lines(1, 2));
    store.flush();
    expect(store.toText()).toBe('line 0\n[120 lines skipped]\nline 1');
  });
});
