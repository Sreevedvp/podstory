export interface TextStyle {
  /** 0 to 15 for a theme color, or a CSS rgb() value. */
  readonly fg?: number | string;
  readonly bg?: number | string;
  readonly bold?: boolean;
  readonly dim?: boolean;
  readonly italic?: boolean;
  readonly underline?: boolean;
  readonly inverse?: boolean;
}

export interface StyledText {
  readonly text: string;
  readonly style: TextStyle;
}

const PLAIN: TextStyle = Object.freeze({});

// CSI sequences, OSC sequences (ended by BEL or ST), then two-character escapes.
const ESCAPES =
  // eslint-disable-next-line no-control-regex
  /\u001b\[([0-?]*)[ -/]*([@-~])?|\u001b\][^\u0007\u001b]*(?:\u0007|\u001b\\)?|\u001b[ -/]*[0-Z\\^-~]?/g;
// Control characters other than tab would draw as boxes or move the cursor.
// eslint-disable-next-line no-control-regex
const CONTROLS = /[\u0000-\u0008\u000a-\u001f\u007f]/g;

export function stripAnsi(text: string): string {
  return text.replace(ESCAPES, '').replace(CONTROLS, '');
}

/**
 * Splits a line into styled runs. Color sequences become styles, and every other
 * escape sequence is removed. Joining the runs gives the same text as stripAnsi.
 */
export function parseAnsi(text: string): StyledText[] {
  const runs: StyledText[] = [];
  let style = PLAIN;
  let position = 0;
  const add = (end: number) => {
    const chunk = text.slice(position, end).replace(CONTROLS, '');
    if (!chunk) return;
    const last = runs.at(-1);
    if (last && last.style === style) runs[runs.length - 1] = { text: last.text + chunk, style };
    else runs.push({ text: chunk, style });
  };
  for (const match of text.matchAll(ESCAPES)) {
    add(match.index);
    position = match.index + match[0].length;
    if (match[2] === 'm') style = applySgr(style, match[1] ?? '');
  }
  add(text.length);
  return runs;
}

type MutableStyle = { -readonly [K in keyof TextStyle]: TextStyle[K] };

function applySgr(current: TextStyle, params: string): TextStyle {
  const codes = params.split(/[;:]/).map((part) => (part === '' ? 0 : Number(part)));
  let style: MutableStyle = { ...current };
  for (let i = 0; i < codes.length; i++) {
    const code = codes[i] as number;
    if (code === 0) style = {};
    else if (code === 1) style.bold = true;
    else if (code === 2) style.dim = true;
    else if (code === 3) style.italic = true;
    else if (code === 4) style.underline = true;
    else if (code === 7) style.inverse = true;
    else if (code === 22) {
      delete style.bold;
      delete style.dim;
    } else if (code === 23) delete style.italic;
    else if (code === 24) delete style.underline;
    else if (code === 27) delete style.inverse;
    else if (code >= 30 && code <= 37) style.fg = code - 30;
    else if (code === 39) delete style.fg;
    else if (code >= 40 && code <= 47) style.bg = code - 40;
    else if (code === 49) delete style.bg;
    else if (code >= 90 && code <= 97) style.fg = code - 90 + 8;
    else if (code >= 100 && code <= 107) style.bg = code - 100 + 8;
    else if (code === 38 || code === 48) {
      const [color, used] = extendedColor(codes, i + 1);
      i += used;
      if (color !== undefined) {
        if (code === 38) style.fg = color;
        else style.bg = color;
      }
    }
  }
  return Object.keys(style).length === 0 ? PLAIN : style;
}

function extendedColor(codes: number[], at: number): [number | string | undefined, number] {
  if (codes[at] === 5) return [indexedColor(codes[at + 1]), 2];
  if (codes[at] === 2) {
    const [r, g, b] = codes.slice(at + 1, at + 4);
    return isByte(r) && isByte(g) && isByte(b) ? [`rgb(${r}, ${g}, ${b})`, 4] : [undefined, 4];
  }
  return [undefined, 0];
}

function indexedColor(index: number | undefined): number | string | undefined {
  if (!isByte(index)) return undefined;
  if (index < 16) return index;
  if (index >= 232) {
    const gray = 8 + (index - 232) * 10;
    return `rgb(${gray}, ${gray}, ${gray})`;
  }
  const cube = index - 16;
  const level = (n: number) => (n === 0 ? 0 : 55 + n * 40);
  return `rgb(${level(Math.floor(cube / 36))}, ${level(Math.floor(cube / 6) % 6)}, ${level(cube % 6)})`;
}

function isByte(value: number | undefined): value is number {
  return value !== undefined && Number.isInteger(value) && value >= 0 && value <= 255;
}
