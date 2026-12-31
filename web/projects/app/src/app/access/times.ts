import type { Grant } from '../shared/api';

const HOUR = 3_600_000;

/** Value of a datetime-local field, in the time zone of the browser. */
export function toField(date: Date): string {
  const two = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${two(date.getMonth() + 1)}-${two(date.getDate())}T${two(date.getHours())}:${two(date.getMinutes())}`;
}

export interface Range {
  readonly from: string;
  /** Empty for access without an end. */
  readonly to: string;
  readonly daily: boolean;
}

export function lasting(hours: number, now = new Date()): Range {
  return { from: toField(now), to: toField(new Date(now.getTime() + hours * HOUR)), daily: false };
}

/** 9:00 to 17:00 for some days, starting tomorrow if today's hours are over. */
export function officeHours(days: number, now = new Date()): Range {
  const day = (offset: number, hour: number) =>
    new Date(now.getFullYear(), now.getMonth(), now.getDate() + offset, hour);
  const first = now < day(0, 17) ? 0 : 1;
  return { from: toField(day(first, 9)), to: toField(day(first + days - 1, 17)), daily: days > 1 };
}

const dayText = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short' });
const timeText = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' });

export function momentText(value: string | Date): string {
  const date = new Date(value);
  return `${dayText.format(date)}, ${timeText.format(date)}`;
}

/** The time range in words, such as "Every day 09:00 to 17:00, 31 Dec to 4 Jan". */
export function rangeText(grant: Pick<Grant, 'startsAt' | 'expiresAt' | 'daily'>): string {
  const start = new Date(grant.startsAt);
  const end = grant.expiresAt ? new Date(grant.expiresAt) : null;
  if (grant.daily) {
    const own = Intl.DateTimeFormat().resolvedOptions().timeZone === grant.daily.timeZone;
    const zone = own ? '' : ` (${grant.daily.timeZone})`;
    const days = end ? `, ${dayText.format(start)} to ${dayText.format(end)}` : `, from ${dayText.format(start)}`;
    return `Every day ${grant.daily.from} to ${grant.daily.to}${zone}${days}`;
  }
  if (!end) return `From ${momentText(start)}, no end`;
  return start.toDateString() === end.toDateString()
    ? `${momentText(start)} to ${timeText.format(end)}`
    : `${momentText(start)} to ${momentText(end)}`;
}
