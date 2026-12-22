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

describe('Home', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<Home>;
  let el: HTMLElement;

  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };
  const lists = () => http.match((r) => r.url === '/api/v1/bookings');
  const page = (items: BookingSummary[]) => ({ items, page: 1, page_size: 50, total: items.length, status_counts: {} });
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
    const [req] = lists();
    expect(req.request.params.get('status')).toBe('pending_approval');
    req.flush(page([row('1', { status: 'pending_approval', allowed_actions: ['approve', 'reject'] }), row('2', { status: 'pending_approval', allowed_actions: ['edit', 'cancel'] })]));
    await settle();
    expect(queueLinks()).toEqual([['ตรวจและอนุมัติ', '/bookings/1']]);
    expect(el.querySelector('.count')!.textContent).toBe('1');
  });

  it('approver: says so when nothing is waiting', async () => {
    await start('approver');
    lists()[0].flush(page([]));
    await settle();
    expect(el.querySelector('.queue')).toBeNull();
    expect(el.textContent).toContain('ไม่มีใบจองรออนุมัติ');
  });

  it('admin: cars to assign, and only trips already over are waiting for the odometer', async () => {
    await start('admin');
    http.match((r) => r.url !== '/api/v1/bookings'); // the dashboard's own requests
    const requests = lists();
    const byStatus = (s: string) => requests.find((r) => r.request.params.get('status') === s)!;
    byStatus('approved').flush(page([row('1', { status: 'approved', allowed_actions: ['assign', 'fleet_reject'] })]));
    byStatus('assigned').flush(
      page([
        row('2', { start_at: at(-5), end_at: at(-1), allowed_actions: ['assign', 'complete'] }),
        row('3', { start_at: at(-1), end_at: at(3), allowed_actions: ['assign', 'complete'] }), // still out
      ]),
    );
    await settle();
    expect(queueLinks()).toEqual([
      ['จัดรถ', '/bookings/1'],
      ['บันทึกเลขไมล์', '/bookings/2'],
    ]);
    expect(el.querySelectorAll('h1')).toHaveLength(1); // the calendar below must not add a second one
    http.match(() => true);
  });

  it('driver: the running trip comes first, with the route, the plate and the requester to call', async () => {
    await start('driver');
    lists()[0].flush(page([row('old', { start_at: at(-30), end_at: at(-26) }), row('now', { start_at: at(-1), end_at: at(3) }), row('later')]));
    await settle();
    http.expectOne('/api/v1/bookings/now').flush(
      booking({
        id: 'now',
        status: 'assigned',
        start_at: at(-1),
        end_at: at(3),
        assignment: { vehicle_id: 'v', vehicle_plate: 'กข 1234', driver_id: 'd', driver_name: 'สมศักดิ์', driver_mobile: '0811111111', fleet_admin_name: 'แอดมิน', assigned_at: at(-20) },
      }),
    );
    await settle();
    expect(el.querySelector('.route')!.textContent).toMatch(/สำนักงาน.*กรมฯ/s);
    expect(el.querySelector('.plate')!.textContent).toBe('กข 1234');
    expect(el.querySelector('a[href^="tel:"]')!.getAttribute('href')).toBe('tel:0812345678'); // the requester, not themselves
    expect([...el.querySelectorAll('.later a')].map((a) => a.getAttribute('href'))).toEqual(['/bookings/later']);
  });

  it('user: a returned booking is waiting for them, and is not shown as a coming trip', async () => {
    await start('user');
    lists()[0].flush(page([row('1', { status: 'fleet_rejected', allowed_actions: ['edit', 'resubmit', 'cancel'] })]));
    await settle();
    expect(queueLinks()).toEqual([['แก้ไขและยื่นใหม่', '/bookings/1']]);
    expect(el.textContent).toContain('ยังไม่มีเที่ยวเดินทาง');
  });

  it('shows the failure instead of claiming there is nothing to do', async () => {
    await start('user');
    lists()[0].flush(problem(500, 'INTERNAL'), { status: 500, statusText: 'x' });
    await settle();
    expect(el.querySelector('[role=alert]')).not.toBeNull();
    expect(el.textContent).not.toContain('ยังไม่มีเที่ยวเดินทาง');
  });
});
