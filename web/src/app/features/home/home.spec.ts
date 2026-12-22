import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import type { BookingSummary, Role } from '../../api/types';
import { SessionService } from '../../core/session';
import { booking, me, problem } from '../../core/testing';
import { Home } from './home';

const HOUR = 3_600_000;
const at = (hours: number) => new Date(Date.now() + hours * HOUR).toISOString();

const row = (id: string, over: Partial<BookingSummary> = {}): BookingSummary => ({
  id,
  booking_no: `2026-${id}`,
  status: 'assigned',
  version: 1,
  requester_name: 'สมชาย ใจดี',
  requester_organization_name: 'กองกลาง',
  purpose: `งาน ${id}`,
  start_at: at(48),
  end_at: at(52),
  passenger_count: 2,
  allowed_actions: [],
  created_at: at(-48),
  ...over,
});

const nextTrip = (id: string) =>
  booking({
    id,
    status: 'assigned',
    start_at: at(-1),
    end_at: at(3),
    assignment: { vehicle_id: 'v', vehicle_plate: 'กข 1234', driver_id: 'd', driver_name: 'สมศักดิ์', driver_mobile: '0811111111', fleet_admin_name: 'แอดมิน', assigned_at: at(-20) },
  });

describe('Home', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<Home>;
  let el: HTMLElement;

  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };
  const page = (items: BookingSummary[], total = items.length) => ({ items, page: 1, page_size: 100, total, status_counts: {} });
  /** Answers every open list request, by its status filter; a request the test did not name gets an empty page. */
  function reply(byStatus: Record<string, BookingSummary[]> = {}) {
    const requests = http.match((r) => r.url === '/api/v1/bookings');
    const params = Object.fromEntries(requests.map((r) => [r.request.params.getAll('status')!.join(), r.request.params]));
    for (const status of Object.keys(byStatus)) expect(Object.keys(params)).toContain(status);
    for (const r of requests) r.flush(page(byStatus[r.request.params.getAll('status')!.join()] ?? []));
    return params;
  }
  const TRIPS = 'pending_approval,approved,assigned';
  const queueLinks = () => [...el.querySelectorAll('.queue a')].map((a) => [a.textContent!.trim(), a.getAttribute('href')]);

  async function start(role: Role) {
    TestBed.configureTestingModule({ imports: [Home], providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()] });
    http = TestBed.inject(HttpTestingController);
    const p = TestBed.inject(SessionService).login('e1', 'pw');
    http.expectOne('/api/v1/auth/login').flush(me(role));
    await p;
    fixture = TestBed.createComponent(Home);
    el = fixture.nativeElement;
    await settle();
  }

  afterEach(() => http.verify());

  it('approver: lists what they may approve, and leaves out their own booking', async () => {
    await start('approver');
    reply({
      pending_approval: [
        row('1', { status: 'pending_approval', allowed_actions: ['approve', 'reject'] }),
        row('2', { status: 'pending_approval', allowed_actions: ['edit', 'cancel'] }),
      ],
    });
    await settle();
    expect(queueLinks()).toEqual([['ตรวจและอนุมัติ', '/bookings/1']]);
    expect(el.querySelector('.count')!.textContent).toBe('1');
  });

  it('approver: says so when nothing is waiting', async () => {
    await start('approver');
    reply();
    await settle();
    expect(el.querySelector('.queue')).toBeNull();
    expect(el.textContent).toContain('ไม่มีใบจองรออนุมัติ');
  });

  it.each(['approver', 'admin'] as const)('%s: sees their own returned booking, not somebody else’s', async (role) => {
    await start(role);
    reply({
      fleet_rejected: [
        row('mine', { status: 'fleet_rejected', allowed_actions: ['edit', 'resubmit', 'cancel'] }),
        row('theirs', { status: 'fleet_rejected' }),
      ],
    });
    await settle();
    expect(queueLinks()).toEqual([['แก้ไขและยื่นใหม่', '/bookings/mine']]);
    http.match(() => true); // the dashboard's own requests
  });

  it('admin: cars to assign, trips already over, and the approver bookings only an admin may approve', async () => {
    await start('admin');
    const params = reply({
      approved: [row('1', { status: 'approved', allowed_actions: ['assign', 'fleet_reject'] }), row('x', { status: 'approved' })],
      assigned: [
        row('2', { start_at: at(-5), end_at: at(-1), allowed_actions: ['assign', 'complete'] }),
        row('3', { start_at: at(-1), end_at: at(3), allowed_actions: ['assign', 'complete'] }), // still out
      ],
      pending_approval: [row('4', { status: 'pending_approval', allowed_actions: ['approve', 'reject'] }), row('5', { status: 'pending_approval' })],
    });
    await settle();
    expect(queueLinks()).toEqual([
      ['จัดรถ', '/bookings/1'],
      ['บันทึกเลขไมล์', '/bookings/2'],
      ['ตรวจและอนุมัติ', '/bookings/4'],
    ]);
    expect(Math.abs(Date.parse(params['assigned'].get('start_to')!) - Date.now())).toBeLessThan(60_000);
    expect(el.querySelectorAll('h1')).toHaveLength(1); // the calendar below must not add a second one
    http.match(() => true); // the dashboard's own requests
  });

  it('driver: the running trip comes first, with the route, the plate and the requester to call', async () => {
    await start('driver');
    const params = reply({ [TRIPS]: [row('old', { start_at: at(-30), end_at: at(-26) }), row('now', { start_at: at(-1), end_at: at(3) }), row('later')] });
    await settle();
    http.expectOne('/api/v1/bookings/now').flush(nextTrip('now'));
    await settle();
    expect(el.querySelector('.route')!.textContent).toMatch(/สำนักงาน.*กรมฯ/s);
    expect(el.querySelector('.plate')!.textContent).toBe('กข 1234');
    expect(el.querySelector('a[href^="tel:"]')!.getAttribute('href')).toBe('tel:0812345678'); // the requester, not themselves
    expect([...el.querySelectorAll('.later a')].map((a) => a.getAttribute('href'))).toEqual(['/bookings/later']);
    // A trip still running may have started days ago, and the first row is taken as the next trip.
    expect(Date.parse(params[TRIPS].get('start_from')!)).toBeLessThan(Date.now() - 13 * 24 * HOUR);
    expect(params[TRIPS].get('sort')).toBe('start_asc');
  });

  it('user: gets the driver’s number, not their own', async () => {
    await start('user');
    reply({ [TRIPS]: [row('1')] });
    await settle();
    http.expectOne('/api/v1/bookings/1').flush(nextTrip('1'));
    await settle();
    expect(el.querySelector('a[href^="tel:"]')!.getAttribute('href')).toBe('tel:0811111111');
  });

  it('user: a booking nobody approved in time does not hide the trip that has a car', async () => {
    await start('user');
    reply({
      [TRIPS]: [
        row('late', { status: 'pending_approval', start_at: at(-1), end_at: at(3) }),
        row('late2', { status: 'approved', start_at: at(-1), end_at: at(3) }),
        row('real'),
        row('waiting', { status: 'pending_approval', start_at: at(72), end_at: at(75) }),
      ],
    });
    await settle();
    http.expectOne('/api/v1/bookings/real').flush(nextTrip('real'));
    await settle();
    expect([...el.querySelectorAll('.later a')].map((a) => a.getAttribute('href'))).toEqual(['/bookings/waiting']);
    // They still wait for an answer, so they must not disappear either.
    expect(queueLinks()).toEqual([
      ['ดูใบจอง', '/bookings/late'],
      ['ดูใบจอง', '/bookings/late2'],
    ]);
  });

  it('reads every page, and keeps a row once when it moved between pages', async () => {
    await start('approver');
    const pending = (id: string) => row(id, { status: 'pending_approval', allowed_actions: ['approve'] });
    const open = http.match((r) => r.url === '/api/v1/bookings');
    const [first, returned] = ['pending_approval', 'fleet_rejected'].map((s) => open.find((r) => r.request.params.get('status') === s)!);
    returned.flush(page([]));
    expect([first.request.params.get('page'), first.request.params.get('page_size')]).toEqual(['1', '100']);
    first.flush(page([pending('1'), pending('2')], 101));
    await settle();
    const second = http.expectOne((r) => r.url === '/api/v1/bookings');
    expect([second.request.params.get('page'), second.request.params.get('status')]).toEqual(['2', 'pending_approval']);
    second.flush(page([pending('2'), pending('3')], 101)); // fewer rows than the total: it must still stop here
    await settle();
    expect(queueLinks().map(([, href]) => href)).toEqual(['/bookings/1', '/bookings/2', '/bookings/3']);
  });

  it('approver: one list that fails does not hide the other', async () => {
    await start('approver');
    for (const r of http.match((r) => r.url === '/api/v1/bookings')) {
      if (r.request.params.get('status') === 'fleet_rejected') r.flush(problem(500, 'INTERNAL'), { status: 500, statusText: 'x' });
      else r.flush(page([row('1', { status: 'pending_approval', allowed_actions: ['approve'] })]));
    }
    await settle();
    expect(queueLinks()).toEqual([['ตรวจและอนุมัติ', '/bookings/1']]);
    expect(el.querySelector('[role=alert]')!.textContent).toContain('ไม่ครบ');
  });

  it('user: the next trip shows even if the returned bookings did not load', async () => {
    await start('user');
    for (const r of http.match((r) => r.url === '/api/v1/bookings')) {
      if (r.request.params.get('status') === 'fleet_rejected') r.flush(problem(500, 'INTERNAL'), { status: 500, statusText: 'x' });
      else r.flush(page([row('1')]));
    }
    await settle();
    http.expectOne('/api/v1/bookings/1').flush(nextTrip('1'));
    await settle();
    expect(el.querySelector('.plate')!.textContent).toBe('กข 1234');
    expect(el.querySelector('[role=alert]')).not.toBeNull();
  });

  it('user: a returned booking is waiting for them, and is not shown as a coming trip', async () => {
    await start('user');
    const params = reply({ fleet_rejected: [row('1', { status: 'fleet_rejected', allowed_actions: ['edit', 'resubmit', 'cancel'] })] });
    await settle();
    const daysBack = (Date.now() - Date.parse(params['fleet_rejected'].get('start_from')!)) / (24 * HOUR);
    expect(Math.floor(daysBack)).toBe(14); // older ones cannot be cancelled, so they must drop off
    expect(queueLinks()).toEqual([['แก้ไขและยื่นใหม่', '/bookings/1']]);
    expect(el.textContent).toContain('ยังไม่มีเที่ยวเดินทาง');
  });

  it('shows the failure instead of claiming there is nothing to do', async () => {
    await start('user');
    for (const r of http.match((r) => r.url === '/api/v1/bookings')) r.flush(problem(500, 'INTERNAL'), { status: 500, statusText: 'x' });
    await settle();
    expect(el.querySelector('[role=alert]')).not.toBeNull();
    expect(el.textContent).not.toContain('ยังไม่มีเที่ยวเดินทาง');
  });
});
