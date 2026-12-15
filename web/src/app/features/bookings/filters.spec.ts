import { DEFAULT_FILTERS, fromQuery, isDay, isFiltered, rangeError, toParams, toQuery, type Filters } from './filters';

const ORG = '7edde901-5731-450a-951e-3ac9cf745e68';
const get = (o: Record<string, string>) => (k: string) => o[k] ?? null;

describe('booking list filters', () => {
  describe('isDay', () => {
    it.each(['2026-12-15', '2028-02-29'])('accepts %s', (d) => expect(isDay(d)).toBe(true));
    it.each(['2026-13-01', '2026-02-30', '2027-02-29', '2026-1-5', '', 'abc', '2026-12-15T00:00'])('rejects %s', (d) => expect(isDay(d)).toBe(false));
  });

  describe('fromQuery', () => {
    it('empty URL = defaults', () => expect(fromQuery(get({}))).toEqual(DEFAULT_FILTERS));

    it('reads every field', () => {
      expect(fromQuery(get({ q: 'ประชุม', status: 'assigned', org: ORG, from: '2026-12-01', to: '2026-12-31', sort: 'newest', page: '3' }))).toEqual({
        q: 'ประชุม', status: 'assigned', org: ORG, from: '2026-12-01', to: '2026-12-31', sort: 'newest', page: 3,
      });
    });

    it('drops anything the API would reject, instead of passing it on', () => {
      expect(fromQuery(get({ status: 'bogus', org: 'x', from: '2026-02-31', to: 'tomorrow', sort: 'random', page: '-2' }))).toEqual(DEFAULT_FILTERS);
      expect(fromQuery(get({ page: '1.5' })).page).toBe(1);
      expect(fromQuery(get({ page: '0' })).page).toBe(1);
    });

    it('caps the search text at the 100 characters the API accepts', () => {
      expect(fromQuery(get({ q: 'ก'.repeat(150) })).q).toHaveLength(100);
    });
  });

  describe('toQuery', () => {
    it('the default list has a plain URL', () => expect(toQuery(DEFAULT_FILTERS)).toEqual({}));

    it('round-trips through fromQuery', () => {
      const f: Filters = { q: 'a', status: 'approved', org: ORG, from: '2026-12-01', to: '2026-12-31', sort: 'start_asc', page: 2 };
      expect(fromQuery(get(toQuery(f)))).toEqual(f);
    });
  });

  describe('toParams', () => {
    it('always sends page, page size and sort; nothing else by default', () => {
      const p = toParams(DEFAULT_FILTERS);
      expect(p.keys().sort()).toEqual(['page', 'page_size', 'sort']);
      expect(p.get('sort')).toBe('priority');
    });

    it('trims the search text and omits it when blank', () => {
      expect(toParams({ ...DEFAULT_FILTERS, q: '  สมชาย ' }).get('q')).toBe('สมชาย');
      expect(toParams({ ...DEFAULT_FILTERS, q: '   ' }).has('q')).toBe(false);
    });

    it('maps the organisation to organization_id and the status as given', () => {
      const p = toParams({ ...DEFAULT_FILTERS, org: ORG, status: 'completed' });
      expect(p.get('organization_id')).toBe(ORG);
      expect(p.getAll('status')).toEqual(['completed']);
    });

    it('turns inclusive Bangkok days into a half-open UTC range', () => {
      const p = toParams({ ...DEFAULT_FILTERS, from: '2026-12-15', to: '2026-12-15' });
      expect(p.get('start_from')).toBe('2026-12-14T17:00:00.000Z');
      expect(p.get('start_to')).toBe('2026-12-15T17:00:00.000Z'); // the 15th itself is included
    });

    it('a lone bound sends only that bound', () => {
      expect(toParams({ ...DEFAULT_FILTERS, from: '2026-12-15' }).has('start_to')).toBe(false);
      expect(toParams({ ...DEFAULT_FILTERS, to: '2026-12-15' }).has('start_from')).toBe(false);
    });
  });

  describe('rangeError', () => {
    it('flags an end before the start', () => expect(rangeError({ from: '2026-12-15', to: '2026-12-14' })).toContain('ไม่ก่อน'));
    it('allows the same day and open ranges', () => {
      expect(rangeError({ from: '2026-12-15', to: '2026-12-15' })).toBeNull();
      expect(rangeError({ from: '', to: '2026-12-14' })).toBeNull();
      expect(rangeError({ from: '2026-12-14', to: '' })).toBeNull();
    });
  });

  describe('isFiltered', () => {
    it('is false for status, sort and page alone (they have their own controls)', () => {
      expect(isFiltered({ ...DEFAULT_FILTERS, status: 'approved', sort: 'newest', page: 4 })).toBe(false);
    });
    it.each([{ q: 'x' }, { org: ORG }, { from: '2026-12-01' }, { to: '2026-12-01' }])('is true for %o', (over) => {
      expect(isFiltered({ ...DEFAULT_FILTERS, ...over })).toBe(true);
    });
  });
});
