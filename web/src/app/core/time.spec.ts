import { bangkokInputToIso, isoToBangkokInput } from './time';

describe('Bangkok wall time <-> ISO', () => {
  it('reads a datetime-local value as UTC+7', () => {
    expect(bangkokInputToIso('2026-12-20T09:30')).toBe('2026-12-20T02:30:00.000Z');
  });

  it('crosses midnight correctly in both directions', () => {
    expect(bangkokInputToIso('2026-12-20T00:30')).toBe('2026-12-19T17:30:00.000Z');
    expect(isoToBangkokInput('2026-12-19T17:30:00Z')).toBe('2026-12-20T00:30');
    // Midnight must be "00:00", never "24:00".
    expect(isoToBangkokInput('2026-12-19T17:00:00Z')).toBe('2026-12-20T00:00');
  });

  it('round-trips', () => {
    for (const v of ['2026-01-01T00:00', '2026-12-31T23:59', '2027-03-08T12:05']) {
      expect(isoToBangkokInput(bangkokInputToIso(v)!)).toBe(v);
    }
  });

  it('accepts an instant written with an offset', () => {
    expect(isoToBangkokInput('2026-12-20T09:30:00+07:00')).toBe('2026-12-20T09:30');
  });

  it('rejects anything that is not a datetime-local value', () => {
    for (const bad of ['', '2026-12-20', '2026-12-20 09:30', '2026-13-40T99:99', 'x']) {
      expect(bangkokInputToIso(bad)).toBeNull();
    }
    expect(isoToBangkokInput('nope')).toBe('');
  });
});
