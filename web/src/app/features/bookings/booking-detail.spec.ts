import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { booking, problem } from '../../core/testing';
import { BookingDetailPage } from './booking-detail';

describe('BookingDetailPage', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<BookingDetailPage>;
  let el: HTMLElement;

  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };

  async function start() {
    TestBed.configureTestingModule({
      imports: [BookingDetailPage],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(BookingDetailPage);
    fixture.componentRef.setInput('id', 'b1');
    el = fixture.nativeElement;
    await settle();
  }

  afterEach(() => http.verify());

  it('shows the booking, its history and its status in Thai with Bangkok times', async () => {
    await start();
    http.expectOne('/api/v1/bookings/b1').flush(
      booking({
        status: 'assigned',
        last_note: 'เลื่อนเวลา',
        approval: { approver_name: 'หัวหน้า', approved_at: '2026-12-02T03:00:00Z' },
        assignment: { vehicle_id: 'v', vehicle_plate: 'กข 1234', driver_id: 'd', driver_name: 'สมศักดิ์', driver_mobile: '0811111111', fleet_admin_name: 'แอดมิน', assigned_at: '2026-12-03T00:00:00Z' },
        events: [
          { id: 1, at: '2026-12-01T00:00:00Z', event_type: 'submitted', to_status: 'pending_approval', actor_name: 'สมชาย ใจดี' },
          { id: 2, at: '2026-12-02T03:00:00Z', event_type: 'approved', from_status: 'pending_approval', to_status: 'approved', actor_name: 'หัวหน้า', note: 'โอเค' },
        ],
      }),
    );
    await settle();
    const text = el.textContent!;
    expect(el.querySelector('h1')!.textContent).toContain('2026-7');
    expect(el.querySelector('.badge')!.textContent).toContain('จัดรถแล้ว');
    expect(text).toContain('เลื่อนเวลา');
    expect(text).toContain('09:30'); // 02:30Z
    expect(text).toContain('16:00');
    expect(text).toContain('กข 1234 / สมศักดิ์ โทร 0811111111');
    expect(text).toContain('สมชาย ใจดี, สมหญิง');
    expect([...el.querySelectorAll('.events li')].map((li) => li.textContent)).toEqual([
      expect.stringContaining('ยื่นใบจอง'),
      expect.stringContaining('โอเค'),
    ]);
  });

  it('reads overtime and completion when present', async () => {
    await start();
    http.expectOne('/api/v1/bookings/b1').flush(
      booking({
        status: 'completed',
        overtime_compensation: { requested: true, detail: '2 ชม.' },
        completion: { km_start: 1000, km_end: 1050, total_km: 50, km_start_override_reason: 'มาตรวัดเสีย', completed_at: '2026-12-20T10:00:00Z' },
      }),
    );
    await settle();
    expect(el.textContent).toContain('เบิก: 2 ชม.');
    expect(el.textContent).toContain('1000 → 1050 (รวม 50 กม.)');
    expect(el.textContent).toContain('มาตรวัดเสีย');
  });

  it('shows a not-found message instead of an empty page', async () => {
    await start();
    http.expectOne('/api/v1/bookings/b1').flush(problem(404, 'NOT_FOUND'), { status: 404, statusText: 'x' });
    await settle();
    expect(el.querySelector('[role=alert]')!.textContent).toContain('ไม่พบข้อมูล');
    expect(el.querySelector('h1')).toBeNull();
  });

  it('reloads when the action panel says the booking changed, and shows the fresh version', async () => {
    await start();
    http.expectOne('/api/v1/bookings/b1').flush(booking({ allowed_actions: ['approve'], version: 3 }));
    await settle();
    // Approve through the real child component.
    (el.querySelector('button[data-action=approve]') as HTMLButtonElement).click();
    await settle();
    el.querySelector('form.panel')!.dispatchEvent(new Event('submit'));
    http.expectOne((r) => r.url.endsWith('/approve')).flush(booking());
    await settle();
    http.expectOne('/api/v1/bookings/b1').flush(booking({ status: 'approved', allowed_actions: ['reject'], version: 4 }));
    await settle();
    expect(el.querySelector('.badge')!.textContent).toContain('อนุมัติแล้ว');
    expect([...el.querySelectorAll('.bar button')].map((b) => b.textContent!.trim())).toEqual(['ถอนการอนุมัติ']);
  });
});
