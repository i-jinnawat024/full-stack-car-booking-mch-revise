import type { CalendarEvent } from '../api/types';
import { addDays, bangkokToday, dayRange, eventsOnDay, monthGrid, shiftMonth, weekday } from './calendar';

const ev = (start: string, end: string): CalendarEvent => ({ booking_id: start, start_at: start, end_at: end, status: 'assigned', masked: true });

describe('calendar helpers', () => {
  it('adds days across month and year ends', () => {
    expect(addDays('2026-12-31', 1)).toBe('2027-01-01');
    expect(addDays('2026-03-01', -1)).toBe('2026-02-28');
    expect(addDays('2028-02-28', 1)).toBe('2028-02-29');
  });

  it('knows the weekday (0 = Sunday)', () => {
    expect(weekday('2026-12-13')).toBe(0);
    expect(weekday('2026-12-15')).toBe(2);
  });

  it('builds whole Sunday-first weeks that cover the month', () => {
    const weeks = monthGrid(2026, 12);
    expect(weeks.length).toBe(5);
    expect(weeks[0][0]).toBe('2026-11-29'); // Dec 1, 2026 is a Tuesday
    expect(weeks[0][2]).toBe('2026-12-01');
    expect(weeks.at(-1)![6]).toBe('2027-01-02');
    for (const w of weeks) {
      expect(w.length).toBe(7);
      expect(weekday(w[0])).toBe(0);
    }
  });

  it('uses 4 weeks for a February that starts on Sunday and 6 when needed', () => {
    expect(monthGrid(2026, 2).length).toBe(4); // Feb 2026: Sun 1 … Sat 28
    expect(monthGrid(2026, 8).length).toBe(6); // Aug 2026: Sat 1 … Mon 31
  });

  it('every grid stays inside the server\'s 100-day limit', () => {
    for (let m = 1; m <= 12; m++) {
      const w = monthGrid(2027, m);
      expect(w.length * 7).toBeLessThanOrEqual(42);
    }
  });

  it('shifts months across a year boundary both ways', () => {
    expect(shiftMonth(2026, 12, 1)).toEqual({ year: 2027, month: 1 });
    expect(shiftMonth(2026, 1, -1)).toEqual({ year: 2025, month: 12 });
    expect(shiftMonth(2026, 6, 0)).toEqual({ year: 2026, month: 6 });
  });

  it('a Bangkok day starts at 17:00Z the day before', () => {
    expect(dayRange('2026-12-15')).toEqual({ from: '2026-12-14T17:00:00.000Z', to: '2026-12-15T17:00:00.000Z' });
  });

  it('today is the Bangkok date, not the UTC one', () => {
    expect(bangkokToday(new Date('2026-12-14T18:30:00Z'))).toBe('2026-12-15');
    expect(bangkokToday(new Date('2026-12-14T16:59:59Z'))).toBe('2026-12-14');
  });

  describe('eventsOnDay', () => {
    const day = '2026-12-15'; // [2026-12-14T17:00Z, 2026-12-15T17:00Z)

    it('keeps events inside the day, orders them by start', () => {
      const a = ev('2026-12-15T05:00:00Z', '2026-12-15T06:00:00Z');
      const b = ev('2026-12-15T01:00:00Z', '2026-12-15T02:00:00Z');
      expect(eventsOnDay([a, b], day)).toEqual([b, a]);
    });

    it('treats the day as half-open: ending at its start or starting at its end is not on it', () => {
      expect(eventsOnDay([ev('2026-12-14T10:00:00Z', '2026-12-14T17:00:00Z')], day)).toEqual([]);
      expect(eventsOnDay([ev('2026-12-15T17:00:00Z', '2026-12-15T18:00:00Z')], day)).toEqual([]);
      expect(eventsOnDay([ev('2026-12-14T16:59:59Z', '2026-12-14T17:00:01Z')], day)).toHaveLength(1);
    });

    it('puts a multi-day booking on every day it touches', () => {
      const trip = ev('2026-12-14T20:00:00Z', '2026-12-16T20:00:00Z');
      for (const d of ['2026-12-15', '2026-12-16', '2026-12-17']) expect(eventsOnDay([trip], d)).toHaveLength(1);
      expect(eventsOnDay([trip], '2026-12-14')).toHaveLength(0);
      expect(eventsOnDay([trip], '2026-12-18')).toHaveLength(0);
    });

    it('a late-night booking belongs to the Bangkok day, not the UTC day', () => {
      const late = ev('2026-12-15T15:00:00Z', '2026-12-15T16:00:00Z'); // 22:00–23:00 Bangkok on the 15th
      expect(eventsOnDay([late], '2026-12-15')).toHaveLength(1);
      expect(eventsOnDay([late], '2026-12-16')).toHaveLength(0);
    });
  });
});
