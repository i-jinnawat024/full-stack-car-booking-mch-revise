import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import type { CalendarEvent } from '../../api/types';
import { bangkokToday, shiftMonth } from '../../core/calendar';
import { SessionService } from '../../core/session';
import { me, problem } from '../../core/testing';
import { Calendar } from './calendar';

describe('Calendar', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<Calendar>;
  let el: HTMLElement;

  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };
  const list = () => http.match((r) => r.url === '/api/v1/calendar/events');

  async function start(role: Parameters<typeof me>[0] = 'user') {
    TestBed.configureTestingModule({ imports: [Calendar], providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()] });
    http = TestBed.inject(HttpTestingController);
    const p = TestBed.inject(SessionService).login('e1', 'pw');
    http.expectOne('/api/v1/auth/login').flush(me(role));
    await p;
    fixture = TestBed.createComponent(Calendar);
    el = fixture.nativeElement;
    await settle();
  }

  afterEach(() => http.verify());

  const first = (): string => {
    const t = bangkokToday();
    return t.slice(0, 7) + '-15';
  };
  const event = (over: Partial<CalendarEvent> = {}): CalendarEvent => ({
    booking_id: 'b1',
    start_at: `${first()}T02:00:00Z`, // 09:00 Bangkok
    end_at: `${first()}T09:00:00Z`, // 16:00 Bangkok
    status: 'assigned',
    masked: true,
    ...over,
  });

  it('asks for the whole visible grid, from a Bangkok midnight to a Bangkok midnight, under the 100-day limit', async () => {
    await start();
    const [req] = list();
    const from = req.request.params.get('from')!;
    const to = req.request.params.get('to')!;
    expect(from).toMatch(/T17:00:00\.000Z$/);
    expect(to).toMatch(/T17:00:00\.000Z$/);
    expect((Date.parse(to) - Date.parse(from)) / 86_400_000).toBeLessThanOrEqual(42);
    expect(Date.parse(to) - Date.parse(from)).toBeGreaterThan(27 * 86_400_000);
    req.flush([]);
  });

  it('shows today highlighted and the month title in Thai', async () => {
    await start();
    list()[0].flush([]);
    await settle();
    expect(el.querySelectorAll('.cell.today').length).toBe(1);
    expect(el.querySelector('.cell.today')!.getAttribute('data-day')).toBe(bangkokToday());
    expect(el.querySelector('.title')!.textContent).toMatch(/25\d\d/); // Buddhist year
  });

  it('a masked event shows only a time range ("จองแล้ว"), never names', async () => {
    await start('user');
    list()[0].flush([event()]);
    await settle();
    const chip = el.querySelector(`[data-day="${first()}"] .chip`)!;
    expect(chip.textContent).toContain('09:00–16:00');
    expect(chip.textContent).toContain('จองแล้ว');
    expect(chip.tagName).toBe('SPAN'); // no link for someone who may get a 404 on the booking
  });

  it('an approver sees purpose and requester, an admin also gets a link to the booking', async () => {
    await start('admin');
    list()[0].flush([
      event({ masked: false, detail: { booking_no: '2026-3', purpose: 'ประชุม', requester_name: 'สมชาย', organization_name: 'กก.' } }),
    ]);
    await settle();
    const chip = el.querySelector(`[data-day="${first()}"] .chip`)!;
    expect(chip.textContent).toContain('ประชุม · สมชาย (กก.)');
    expect(chip.tagName).toBe('A');
    expect(chip.getAttribute('href')).toBe('/bookings/b1');
  });

  it('a booking over several days appears on each, with clipped times', async () => {
    await start();
    const day = first();
    list()[0].flush([
      event({ start_at: `${day}T10:00:00Z`, end_at: `${day.slice(0, 8)}17T03:00:00Z` }), // 17:00 on the 15th → 10:00 on the 17th Bangkok
    ]);
    await settle();
    const text = (d: string) => el.querySelector(`[data-day="${day.slice(0, 8)}${d}"] .chip`)?.textContent;
    expect(text('15')).toContain('17:00–24:00');
    expect(text('16')).toContain('00:00–24:00');
    expect(text('17')).toContain('00:00–10:00');
    expect(text('18')).toBeUndefined();
  });

  it('moving to the next month asks for that month', async () => {
    await start();
    const [initial] = list();
    initial.flush([]);
    await settle();
    (el.querySelector('[aria-label="เดือนถัดไป"]') as HTMLButtonElement).click();
    await settle();
    const [next] = list();
    expect(Date.parse(next.request.params.get('from')!)).toBeGreaterThan(Date.parse(initial.request.params.get('from')!));
    next.flush([]);
  });

  it('a slow answer for an older month never overwrites the newer month', async () => {
    await start();
    const [slow] = list();
    (el.querySelector('[aria-label="เดือนถัดไป"]') as HTMLButtonElement).click();
    await settle();
    const [fast] = list();
    fast.flush([]);
    await settle();
    // The stale answer carries an event that falls inside the month now on screen, so it would show if it were applied.
    const t = bangkokToday();
    const n = shiftMonth(Number(t.slice(0, 4)), Number(t.slice(5, 7)), 1);
    const day = `${n.year}-${String(n.month).padStart(2, '0')}-10`;
    slow.flush([event({ start_at: `${day}T02:00:00Z`, end_at: `${day}T05:00:00Z` })]);
    await settle();
    expect(el.querySelectorAll('.chip').length).toBe(0);
  });

  it('shows the error instead of an empty calendar', async () => {
    await start();
    list()[0].flush(problem(400, 'VALIDATION_FAILED'), { status: 400, statusText: 'x' });
    await settle();
    expect(el.querySelector('[role=alert]')!.textContent).toContain('ข้อมูลไม่ถูกต้อง');
  });
});
