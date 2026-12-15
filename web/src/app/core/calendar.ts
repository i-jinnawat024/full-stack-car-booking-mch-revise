import type { CalendarEvent } from '../api/types';
import { bangkokInputToIso } from './time';

/**
 * Calendar days are Bangkok dates written "YYYY-MM-DD". Everything here is string/UTC arithmetic on those
 * dates (no local-timezone `Date` getters), so the result is the same on any machine.
 */
const DAY_MS = 86_400_000;

const toUtc = (day: string): number => {
  const [y, m, d] = day.split('-').map(Number);
  return Date.UTC(y, m - 1, d);
};
const fromUtc = (ms: number): string => new Date(ms).toISOString().slice(0, 10);

export const addDays = (day: string, n: number): string => fromUtc(toUtc(day) + n * DAY_MS);

/** 0 = Sunday. */
export const weekday = (day: string): number => new Date(toUtc(day)).getUTCDay();

const todayFmt = new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Bangkok', year: 'numeric', month: '2-digit', day: '2-digit' });
export const bangkokToday = (now: Date = new Date()): string => todayFmt.format(now);

/** The weeks (Sunday first) that cover `month` (1–12): whole weeks, 4 to 6 of them. */
export function monthGrid(year: number, month: number): string[][] {
  const first = `${year}-${String(month).padStart(2, '0')}-01`;
  const start = addDays(first, -weekday(first));
  const last = addDays(`${month === 12 ? year + 1 : year}-${String(month === 12 ? 1 : month + 1).padStart(2, '0')}-01`, -1);
  const end = addDays(last, 6 - weekday(last));
  const weeks: string[][] = [];
  for (let d = start; d <= end; d = addDays(d, 7)) weeks.push(Array.from({ length: 7 }, (_, i) => addDays(d, i)));
  return weeks;
}

/** [start, end) of a Bangkok day as UTC instants. */
export function dayRange(day: string): { from: string; to: string } {
  return { from: bangkokInputToIso(`${day}T00:00`)!, to: bangkokInputToIso(`${addDays(day, 1)}T00:00`)! };
}

/** Events that overlap the Bangkok day (half-open, like the server's overlap rule), in start order. */
export function eventsOnDay(events: readonly CalendarEvent[], day: string): CalendarEvent[] {
  const { from, to } = dayRange(day);
  const a = Date.parse(from);
  const b = Date.parse(to);
  return events.filter((e) => Date.parse(e.start_at) < b && Date.parse(e.end_at) > a).sort((x, y) => Date.parse(x.start_at) - Date.parse(y.start_at));
}

export function shiftMonth(year: number, month: number, delta: number): { year: number; month: number } {
  const index = year * 12 + (month - 1) + delta;
  return { year: Math.floor(index / 12), month: (index % 12) + 1 };
}
