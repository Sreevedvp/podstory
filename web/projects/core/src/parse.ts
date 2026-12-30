import { stripAnsi } from './ansi.js';
import type { WireLine } from './protocol.js';

export type LogLevel = 'trace' | 'debug' | 'info' | 'warn' | 'error' | 'fatal';

export interface JsonLine {
  readonly message: string;
  /** Fields other than the message, level and time. */
  readonly fields: Readonly<Record<string, unknown>>;
}

export interface ParsedLine {
  readonly ts: string;
  /** The text as it arrived, which may hold escape sequences. */
  readonly raw: string;
  /** The text without escape sequences. */
  readonly plain: string;
  /** What JSON lines look like in the formatted view. Equals plain for other lines. */
  readonly formatted: string;
  readonly level: LogLevel | null;
  readonly json: JsonLine | null;
  readonly truncated: boolean;
}

const MESSAGE_KEYS = ['msg', 'message', 'event'];
const LEVEL_KEYS = ['level', 'lvl', 'severity', 'log.level'];
const TIME_KEYS = ['time', 'ts', 'timestamp', '@timestamp'];

const LEVELS: Readonly<Record<string, LogLevel>> = {
  trace: 'trace', trc: 'trace', verbose: 'trace',
  debug: 'debug', dbg: 'debug',
  info: 'info', inf: 'info', information: 'info', notice: 'info',
  warn: 'warn', wrn: 'warn', warning: 'warn',
  error: 'error', err: 'error', eror: 'error',
  fatal: 'fatal', ftl: 'fatal', critical: 'fatal', crit: 'fatal', panic: 'fatal',
  alert: 'fatal', emergency: 'fatal',
};

const KEYED_LEVEL = /\b(?:level|lvl|severity)=["']?([a-z]+)/i;
// Upper case or bracketed words only, so "no error found" is not marked as an error.
const WORD_LEVEL =
  /(?:^|[\s[(|:])(TRACE|DEBUG|INFO|NOTICE|WARN|WARNING|ERROR|FATAL|CRITICAL|PANIC)(?=$|[\s\])|:])|\[(trace|debug|info|notice|warn|warning|error|fatal|critical|panic)\]/;
const KLOG_LEVEL = /^([IWEF])\d{4} \d{2}:\d{2}:\d{2}/;
const KLOG: Readonly<Record<string, LogLevel>> = { I: 'info', W: 'warn', E: 'error', F: 'fatal' };
/** The level is near the start of a line, so long lines need no full scan. */
const LEVEL_SCAN = 200;

export function parseLine(line: WireLine): ParsedLine {
  const plain = stripAnsi(line.text);
  const base = { ts: line.ts, raw: line.text, plain, truncated: line.truncated === true };
  const object = parseObject(plain);
  if (!object) return { ...base, formatted: plain, level: textLevel(plain), json: null };

  const levelKey = LEVEL_KEYS.find((key) => jsonLevel(object[key]) !== null);
  const messageKey = MESSAGE_KEYS.find((key) => typeof object[key] === 'string');
  const timeKey = TIME_KEYS.find((key) => key in object);
  const fields = Object.fromEntries(
    Object.entries(object).filter(([key]) => key !== levelKey && key !== messageKey && key !== timeKey),
  );
  const message = messageKey ? stripAnsi(String(object[messageKey])) : '';
  const parts = Object.entries(fields).map(([key, value]) => stripAnsi(`${key}=${fieldText(value)}`));
  if (message) parts.unshift(message);
  return {
    ...base,
    formatted: parts.join(' ') || plain,
    level: levelKey ? jsonLevel(object[levelKey]) : null,
    json: { message, fields },
  };
}

function parseObject(text: string): Record<string, unknown> | null {
  const trimmed = text.trim();
  if (!trimmed.startsWith('{') || !trimmed.endsWith('}')) return null;
  try {
    return JSON.parse(trimmed) as Record<string, unknown>;
  } catch {
    return null;
  }
}

function fieldText(value: unknown): string {
  if (typeof value !== 'string') return JSON.stringify(value);
  return value === '' || /[\s"=]/.test(value) ? JSON.stringify(value) : value;
}

function jsonLevel(value: unknown): LogLevel | null {
  if (typeof value === 'string') return named(value);
  if (typeof value !== 'number') return null;
  // pino and bunyan: 10 trace, 20 debug, 30 info, 40 warn, 50 error, 60 fatal.
  if (value >= 60) return 'fatal';
  if (value >= 50) return 'error';
  if (value >= 40) return 'warn';
  if (value >= 30) return 'info';
  if (value >= 20) return 'debug';
  return value >= 10 ? 'trace' : null;
}

function textLevel(text: string): LogLevel | null {
  const start = text.slice(0, LEVEL_SCAN);
  const klog = KLOG_LEVEL.exec(start);
  if (klog?.[1]) return KLOG[klog[1]] ?? null;
  const keyed = KEYED_LEVEL.exec(start);
  if (keyed?.[1]) {
    const level = named(keyed[1]);
    if (level) return level;
  }
  const word = WORD_LEVEL.exec(start);
  return named(word?.[1] ?? word?.[2] ?? '');
}

function named(value: string): LogLevel | null {
  const key = value.toLowerCase();
  return Object.hasOwn(LEVELS, key) ? (LEVELS[key] as LogLevel) : null;
}
