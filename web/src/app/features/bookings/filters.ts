import { HttpParams } from '@angular/common/http';
import type { BookingStatus } from '../../api/types';
import { dayRange } from '../../core/calendar';
import { STATUS_ORDER } from '../../core/format';

export type Sort = 'priority' | 'newest' | 'start_asc';
export const SORTS: readonly Sort[] = ['priority', 'newest', 'start_asc'];
export const SORT_LABEL: Record<Sort, string> = {
  priority: 'เรียงตามความเร่งด่วน',
  newest: 'ใหม่สุดก่อน',
  start_asc: 'วันเดินทางใกล้สุดก่อน',
};

export const PAGE_SIZE = 20;

/** What the list is currently showing. Dates are Bangkok calendar days ("YYYY-MM-DD", inclusive); '' = no bound. */
export interface Filters {
  q: string;
  status: BookingStatus | null;
  org: string;
  from: string;
  to: string;
  sort: Sort;
  page: number;
}

export const DEFAULT_FILTERS: Filters = { q: '', status: null, org: '', from: '', to: '', sort: 'priority', page: 1 };

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const DAY = /^(\d{4})-(\d{2})-(\d{2})$/;

export function isDay(v: string): boolean {
  const m = DAY.exec(v);
  if (!m) return false;
  const d = new Date(Date.UTC(+m[1], +m[2] - 1, +m[3]));
  return d.getUTCFullYear() === +m[1] && d.getUTCMonth() === +m[2] - 1 && d.getUTCDate() === +m[3];
}

/** The URL is user-editable: anything unusable falls back to the default instead of becoming a 400 from the API. */
export function fromQuery(get: (key: string) => string | null): Filters {
  const status = get('status');
  const sort = get('sort');
  const org = get('org') ?? '';
  const from = get('from') ?? '';
  const to = get('to') ?? '';
  const page = Number(get('page'));
  return {
    q: (get('q') ?? '').slice(0, 100),
    status: STATUS_ORDER.includes(status as BookingStatus) ? (status as BookingStatus) : null,
    org: UUID.test(org) ? org : '',
    from: isDay(from) ? from : '',
    to: isDay(to) ? to : '',
    sort: SORTS.includes(sort as Sort) ? (sort as Sort) : 'priority',
    page: Number.isInteger(page) && page >= 1 ? page : 1,
  };
}

/** Only non-default values, so the plain list keeps a plain URL. */
export function toQuery(f: Filters): Record<string, string> {
  const out: Record<string, string> = {};
  if (f.q) out['q'] = f.q;
  if (f.status) out['status'] = f.status;
  if (f.org) out['org'] = f.org;
  if (f.from) out['from'] = f.from;
  if (f.to) out['to'] = f.to;
  if (f.sort !== 'priority') out['sort'] = f.sort;
  if (f.page > 1) out['page'] = String(f.page);
  return out;
}

export function toParams(f: Filters): HttpParams {
  let p = new HttpParams().set('page', f.page).set('page_size', PAGE_SIZE).set('sort', f.sort);
  if (f.q.trim()) p = p.set('q', f.q.trim());
  if (f.status) p = p.set('status', f.status);
  if (f.org) p = p.set('organization_id', f.org);
  // Bangkok day [from 00:00, to+1 00:00): the end date is included.
  if (f.from) p = p.set('start_from', dayRange(f.from).from);
  if (f.to) p = p.set('start_to', dayRange(f.to).to);
  return p;
}

/** A message when the range is empty by construction, so the user is not shown a silent "no bookings". */
export function rangeError(f: Pick<Filters, 'from' | 'to'>): string | null {
  return f.from && f.to && f.to < f.from ? 'วันที่สิ้นสุดต้องไม่ก่อนวันที่เริ่ม' : null;
}

export function isFiltered(f: Filters): boolean {
  return Object.keys(toQuery({ ...f, page: 1, status: null, sort: 'priority' })).length > 0;
}
