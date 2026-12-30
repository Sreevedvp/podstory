import { parseAnsi, type LineEntry, type LogFormat, type ParsedLine, type StyledText, type TextStyle } from '@podstory/core';

/** Splits a line into styled runs, with the fields of a JSON line dimmed. */
export function runsOf(line: ParsedLine | LineEntry, format: LogFormat): StyledText[] {
  if (format === 'raw' || !line.json) return parseAnsi(line.raw);
  const { message } = line.json;
  const rest = line.formatted.slice(message.length);
  const runs: StyledText[] = [];
  if (message) runs.push({ text: message, style: {} });
  if (rest) runs.push({ text: rest, style: { dim: true } });
  return runs;
}

/** A CSS color for a style, or null for the default. */
export function cssColor(value: TextStyle['fg']): string | null {
  if (value === undefined) return null;
  return typeof value === 'number' ? `var(--ps-ansi-${value})` : value;
}
