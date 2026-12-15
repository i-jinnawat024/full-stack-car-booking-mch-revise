/**
 * Bangkok is UTC+7 all year (no daylight saving), and the whole product runs on Bangkok wall time.
 * `<input type="datetime-local">` has no zone, so these two functions are the only place that
 * converts between its value ("2026-12-20T09:30") and the API's RFC 3339 instants.
 */
const BANGKOK = 'Asia/Bangkok';
const OFFSET = '+07:00';

const parts = new Intl.DateTimeFormat('en-GB', {
  timeZone: BANGKOK,
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
});

/** "2026-12-20T09:30" read as Bangkok time → UTC ISO string. Returns null for empty or invalid input. */
export function bangkokInputToIso(local: string): string | null {
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(local)) return null;
  const d = new Date(`${local}:00${OFFSET}`);
  return Number.isNaN(d.getTime()) ? null : d.toISOString();
}

/** An instant → the Bangkok wall time a datetime-local input expects. */
export function isoToBangkokInput(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const p = Object.fromEntries(parts.formatToParts(d).map((x) => [x.type, x.value]));
  return `${p['year']}-${p['month']}-${p['day']}T${p['hour']}:${p['minute']}`;
}
