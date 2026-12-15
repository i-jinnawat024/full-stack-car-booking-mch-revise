import { BangkokTimePipe, STATUS_LABEL, STATUS_ORDER } from './format';

describe('BangkokTimePipe', () => {
  const pipe = new BangkokTimePipe();

  it('shows Bangkok wall time (UTC+7) and rolls the date over', () => {
    // 17:30 UTC on the 14th is 00:30 on the 15th in Bangkok.
    const out = pipe.transform('2026-12-14T17:30:00Z');
    expect(out).toContain('00:30');
    expect(out).toMatch(/^15 /);
  });

  it('gives the same answer for the same instant written with an offset', () => {
    expect(pipe.transform('2026-12-15T00:30:00+07:00')).toBe(pipe.transform('2026-12-14T17:30:00Z'));
  });

  it('shows nothing for empty or unparseable input', () => {
    expect(pipe.transform(null)).toBe('');
    expect(pipe.transform(undefined)).toBe('');
    expect(pipe.transform('')).toBe('');
    expect(pipe.transform('not a date')).toBe('');
  });
});

describe('status labels', () => {
  it('has a label for every status in the filter order, once each', () => {
    expect(new Set(STATUS_ORDER).size).toBe(STATUS_ORDER.length);
    for (const s of STATUS_ORDER) expect(STATUS_LABEL[s]).toBeTruthy();
    expect(Object.keys(STATUS_LABEL).sort()).toEqual([...STATUS_ORDER].sort());
  });
});
