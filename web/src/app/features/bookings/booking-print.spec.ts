import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { Title } from '@angular/platform-browser';
import { provideRouter } from '@angular/router';
import type { BookingDetail } from '../../api/types';
import { booking, org, problem } from '../../core/testing';
import { BookingPrint } from './booking-print';

const approval = { approver_name: 'หัวหน้า หนึ่ง', approved_at: '2026-12-02T03:00:00Z' };
const assignment = {
  vehicle_id: 'v',
  vehicle_plate: 'กข 1234',
  driver_id: 'd',
  driver_name: 'สมศักดิ์ ขับดี',
  driver_mobile: '0811111111',
  fleet_admin_name: 'แอดมิน จัดรถ',
  assigned_at: '2026-12-03T00:00:00Z',
};

describe('BookingPrint', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<BookingPrint>;
  let el: HTMLElement;

  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };

  async function start() {
    TestBed.configureTestingModule({
      imports: [BookingPrint],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(BookingPrint);
    fixture.componentRef.setInput('id', 'b1');
    el = fixture.nativeElement;
    await settle();
  }

  async function show(over: Partial<BookingDetail>) {
    await start();
    http.expectOne('/api/v1/bookings/b1').flush(booking(over));
    await settle();
    http.expectOne('/api/v1/organizations').flush([org({ id: 'other', short_name: 'อื่น' }), org()]);
    await settle();
  }

  afterEach(() => {
    http.verify();
    vi.restoreAllMocks();
  });

  it('prints an assigned booking with names under the signature lines and blanks for the odometer', async () => {
    await show({ status: 'assigned', approval, assignment });
    const text = el.textContent!;
    expect(text).toContain('2026-7');
    expect(text).toContain('กองกลาง (กก.)');
    expect(text).toContain('2569'); // Buddhist year
    expect(text).toContain('09:30'); // 02:30Z
    expect(text).toContain('กข 1234');
    expect(text).toContain('สมศักดิ์ ขับดี โทร 0811111111');
    expect([...el.querySelectorAll('.passengers li')].map((li) => li.textContent)).toEqual(['สมชาย ใจดี', 'สมหญิง']);
    const signatures = [...el.querySelectorAll('.signature')].map((s) => s.textContent);
    expect(signatures).toEqual([
      expect.stringContaining('(สมชาย ใจดี)'),
      expect.stringContaining('(หัวหน้า หนึ่ง)'),
      expect.stringContaining('(แอดมิน จัดรถ)'),
      expect.stringContaining('(สมศักดิ์ ขับดี)'),
    ]);
    expect(el.querySelectorAll('.blanks .blank').length).toBe(2);
    expect(el.querySelector('.warning')).toBeNull();
    expect(TestBed.inject(Title).getTitle()).toBe('ใบขอใช้รถ 2026-7');
  });

  it('prints the recorded odometer once the trip is completed', async () => {
    await show({
      status: 'completed',
      approval,
      assignment,
      completion: { km_start: 1000, km_end: 1050, total_km: 50, km_start_override_reason: 'มาตรวัดเสีย', completed_at: '2026-12-20T10:00:00Z' },
    });
    expect(el.textContent).toContain('รวม 50 กม.');
    expect(el.textContent).toContain('มาตรวัดเสีย');
    expect(el.querySelector('.blanks')).toBeNull();
    expect(el.querySelector('.warning')).toBeNull();
  });

  it.each(['pending_approval', 'approved', 'fleet_rejected', 'rejected', 'cancelled'] as const)(
    'warns on paper that a %s booking does not authorise a trip',
    async (status) => {
      await show({ status });
      expect(el.querySelector('.warning')!.textContent).toContain('ใช้เป็นหลักฐานการใช้รถไม่ได้');
    },
  );

  it('still prints when the organisation list cannot be loaded', async () => {
    await start();
    http.expectOne('/api/v1/bookings/b1').flush(booking());
    await settle();
    http.expectOne('/api/v1/organizations').flush(problem(500, 'INTERNAL'), { status: 500, statusText: 'x' });
    await settle();
    expect(el.querySelector('.sheet')!.textContent).toContain('กองกลาง');
    expect(el.querySelector('[role=alert]')).toBeNull();
  });

  it('opens the print dialog from the button', async () => {
    const print = vi.fn();
    vi.stubGlobal('print', print);
    await show({});
    (el.querySelector('.controls button') as HTMLButtonElement).click();
    expect(print).toHaveBeenCalledOnce();
    vi.unstubAllGlobals();
  });

  it('shows an error and no print button when the booking is not visible', async () => {
    await start();
    http.expectOne('/api/v1/bookings/b1').flush(problem(404, 'NOT_FOUND'), { status: 404, statusText: 'x' });
    await settle();
    expect(el.querySelector('[role=alert]')!.textContent).toContain('ไม่พบข้อมูล');
    expect(el.querySelector('.controls button')).toBeNull();
    expect(el.querySelector('.sheet')).toBeNull();
  });
});
