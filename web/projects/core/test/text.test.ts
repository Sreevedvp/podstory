import { describe, expect, it } from 'vitest';
import { createMatcher, highlight, isValidQuery, parseAnsi, parseLine, RingBuffer, stripAnsi } from '../src/index.js';

const line = (text: string) => parseLine({ ts: '', text });

describe('RingBuffer', () => {
  it('drops the oldest item when full', () => {
    const buffer = new RingBuffer<number>(3);
    expect([1, 2, 3, 4, 5].map((n) => buffer.push(n))).toEqual([undefined, undefined, undefined, 1, 2]);
    expect([...buffer]).toEqual([3, 4, 5]);
    expect(buffer.slice(1, 99)).toEqual([4, 5]);
    expect(buffer.at(-1)).toBeUndefined();
    buffer.clear();
    expect(buffer.length).toBe(0);
  });
  it('refuses a useless capacity', () => {
    expect(() => new RingBuffer(0)).toThrow(RangeError);
  });
});

describe('ANSI', () => {
  it('turns colors into styles', () => {
    expect(parseAnsi('a \u001b[1;31mred\u001b[0m b')).toEqual([
      { text: 'a ', style: {} },
      { text: 'red', style: { bold: true, fg: 1 } },
      { text: ' b', style: {} },
    ]);
  });
  it('reads bright, indexed and true colors', () => {
    const color = (codes: string) => parseAnsi(`\u001b[${codes}mx`)[0]?.style;
    expect(color('92')).toEqual({ fg: 10 });
    expect(color('38;5;196')).toEqual({ fg: 'rgb(255, 0, 0)' });
    expect(color('48;2;1;2;3')).toEqual({ bg: 'rgb(1, 2, 3)' });
    expect(color('38;5;999')).toEqual({});
    expect(color('38;2;1;2')).toEqual({});
  });
  it.each([
    ['cursor moves', 'a\u001b[2Kb\u001b[10;5Hc', 'abc'],
    ['a window title', '\u001b]0;title\u0007text', 'text'],
    ['a hyperlink', '\u001b]8;;http://x\u001b\\link\u001b]8;;\u001b\\', 'link'],
    ['control characters', 'a\rb\u0000c\td', 'abc\td'],
    ['a cut sequence', 'end\u001b[3', 'end'],
  ])('removes %s', (_, input, output) => {
    expect(stripAnsi(input)).toBe(output);
    expect(parseAnsi(input).map((run) => run.text).join('')).toBe(output);
  });
});

describe('parseLine', () => {
  it('formats JSON lines', () => {
    const parsed = line('{"time":"t","level":"warn","msg":"slow query","ms":120,"table":"big orders"}');
    expect(parsed.level).toBe('warn');
    expect(parsed.json).toEqual({ message: 'slow query', fields: { ms: 120, table: 'big orders' } });
    expect(parsed.formatted).toBe('slow query ms=120 table="big orders"');
  });
  it('removes escape sequences hidden inside JSON', () => {
    expect(line('{"msg":"\\u001b[31mred"}').formatted).toBe('red');
  });
  it('leaves broken JSON as text', () => {
    expect(line('{"msg": oops}')).toMatchObject({ json: null, formatted: '{"msg": oops}' });
    expect(line('{}').formatted).toBe('{}');
  });
  it.each([
    ['{"level":50}', 'error'],
    ['\u001b[31mERROR\u001b[0m failed', 'error'],
    ['2026-12-30 [warn] careful', 'warn'],
    ['time=x level=debug msg=y', 'debug'],
    ['E1230 15:30:00.000001 1 main.go:1] no', 'error'],
    ['finished with no error found', null],
    ['level=constructor', null],
  ])('finds the level in %s', (text, level) => {
    expect(line(text).level).toBe(level);
  });
});

describe('search', () => {
  it('treats plain text literally and ignores case', () => {
    expect(createMatcher('A.B')?.ranges('a.b axb A.B')).toEqual([[0, 3], [8, 11]]);
  });
  it('supports regular expressions and reports bad ones', () => {
    expect(createMatcher({ text: '\\d+', regex: true })?.ranges('a12b3')).toEqual([[1, 3], [4, 5]]);
    expect(createMatcher({ text: '(', regex: true })).toBeNull();
    expect(isValidQuery({ text: '(', regex: true })).toBe(false);
    expect(isValidQuery({ text: '(' })).toBe(true);
    expect(createMatcher({ text: 'x*', regex: true })?.ranges('ab')).toEqual([]);
  });
  it('finds every range after a test', () => {
    const matcher = createMatcher('a');
    matcher?.test('aba');
    expect(matcher?.ranges('aba')).toEqual([[0, 1], [2, 3]]);
  });
  it('gives the same answer when tested twice', () => {
    const matcher = createMatcher('a');
    expect([matcher?.test('a'), matcher?.test('a')]).toEqual([true, true]);
  });
  it('splits styled runs at match edges', () => {
    const segments = highlight(parseAnsi('one \u001b[31mtwo\u001b[0m'), [[2, 6]]);
    expect(segments.map((s) => [s.text, s.match, s.style.fg])).toEqual([
      ['on', false, undefined],
      ['e ', true, undefined],
      ['tw', true, 1],
      ['o', false, 1],
    ]);
  });
});
