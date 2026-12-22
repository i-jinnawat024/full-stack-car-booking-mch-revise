import { tripCountdown, tripTime } from './format';

describe('tripTime', () => {
  it('writes the date once for a trip within one Bangkok day', () => {
    // 17:30Z is already the next day in Bangkok, and so is the end.
    const out = tripTime('2026-12-14T17:30:00Z', '2026-12-15T09:00:00Z');
    expect(out).toContain('00:30–16:00');
    expect(out.match(/ธ\.ค\./g)).toHaveLength(1);
    expect(out).toContain('15 ธ.ค.');
  });

  it('writes both dates when the trip runs past midnight in Bangkok', () => {
    const out = tripTime('2026-12-15T10:00:00Z', '2026-12-16T03:00:00Z');
    expect(out).toContain('15 ธ.ค.');
    expect(out).toContain('16 ธ.ค.');
  });
});

describe('tripCountdown', () => {
  const now = new Date('2026-12-14T16:00:00Z'); // 23:00 on the 14th in Bangkok

  it.each([
    ['2026-12-14T16:30:00Z', 'วันนี้'],
    ['2026-12-14T17:30:00Z', 'พรุ่งนี้'], // 90 minutes away, but a new calendar day
    ['2026-12-17T02:00:00Z', 'อีก 3 วัน'],
    ['2026-12-14T15:00:00Z', 'เริ่มเดินทางแล้ว'],
  ])('%s is %s', (start, expected) => expect(tripCountdown(start, now)).toBe(expected));
});
