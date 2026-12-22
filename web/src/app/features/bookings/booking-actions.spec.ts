import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import type { AssignmentOptions, Booking } from '../../api/types';
import { booking, problem } from '../../core/testing';
import { BookingActions } from './booking-actions';

const vehicle = (id: string, plate: string, seats = 4) => ({ id, plate, vehicle_type: 'รถตู้', seats, status: 'available' as const, last_odometer: 1000 });

const OPTIONS: AssignmentOptions = {
  vehicles: [
    { vehicle: vehicle('v1', 'กข 1234'), selectable: true, reasons: [] },
    { vehicle: vehicle('v2', 'กข 9999', 2), selectable: false, reasons: ['SEATS_TOO_FEW', 'TIME_CONFLICT'] },
  ],
  drivers: [
    { driver: { id: 'd1', name: 'สมศักดิ์' }, selectable: true, reasons: [] },
    { driver: { id: 'd2', name: 'สมปอง' }, selectable: false, reasons: ['TIME_CONFLICT'] },
  ],
};

describe('BookingActions', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<BookingActions>;
  let el: HTMLElement;
  let refreshed: number;

  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };

  async function start(b: Booking) {
    TestBed.configureTestingModule({
      imports: [BookingActions],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(BookingActions);
    fixture.componentRef.setInput('booking', b);
    refreshed = 0;
    fixture.componentInstance.refresh.subscribe(() => refreshed++);
    el = fixture.nativeElement;
    await settle();
  }

  const button = (action: string) => el.querySelector<HTMLButtonElement>(`.bar button[data-action=${action}]`);
  const labels = () => [...el.querySelectorAll('.bar button, .bar a')].map((x) => x.textContent!.trim());
  const open = async (action: string) => {
    button(action)!.click();
    await settle();
  };
  const submit = () => el.querySelector('form.panel')!.dispatchEvent(new Event('submit'));
  const type = (sel: string, v: string) => {
    const i = el.querySelector<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>(sel)!;
    i.value = v;
    i.dispatchEvent(new Event(i instanceof HTMLSelectElement ? 'change' : 'input'));
  };
  const alert = () => el.querySelector('[role=alert]')?.textContent ?? '';

  afterEach(() => http.verify());

  it('shows exactly the actions the server allows, and nothing else', async () => {
    await start(booking({ status: 'pending_approval', allowed_actions: ['approve', 'reject', 'edit'] }));
    expect(labels()).toEqual(['แก้ไข', 'อนุมัติ', 'ไม่อนุมัติ']);
    expect(el.querySelector('a')!.getAttribute('href')).toBe('/bookings/44444444-4444-4444-4444-444444444444/edit');
  });

  it('shows no buttons for a booking nobody may act on', async () => {
    await start(booking({ allowed_actions: [] }));
    expect(labels()).toEqual([]);
  });

  it('words "reject" and "assign" by the status they act on', async () => {
    await start(booking({ status: 'approved', allowed_actions: ['reject', 'assign', 'fleet_reject'] }));
    expect(labels()).toEqual(['จัดรถ', 'ถอนการอนุมัติ', 'ส่งกลับให้แก้ไข']); // the way forward comes first
  });

  it('approve needs no note and sends only the version', async () => {
    await start(booking({ allowed_actions: ['approve'], version: 7 }));
    await open('approve');
    submit();
    const req = http.expectOne('/api/v1/bookings/44444444-4444-4444-4444-444444444444/approve');
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({ version: 7 });
    req.flush(booking());
    await settle();
    expect(refreshed).toBe(1);
    expect(el.querySelector('form.panel')).toBeNull();
  });

  it('approve passes an optional note along, trimmed', async () => {
    await start(booking({ allowed_actions: ['approve'] }));
    await open('approve');
    type('textarea', '  เรียบร้อย ');
    submit();
    const req = http.expectOne((r) => r.url.endsWith('/approve'));
    expect(req.request.body).toEqual({ note: 'เรียบร้อย', version: 3 });
    req.flush(booking());
  });

  it.each([
    ['reject', '/reject'],
    ['fleet_reject', '/fleet-reject'],
  ] as const)('%s refuses an empty note without calling the server', async (action, path) => {
    await start(booking({ status: 'approved', allowed_actions: [action] }));
    await open(action);
    type('textarea', '   ');
    submit();
    await settle();
    http.expectNone((r) => r.url.endsWith(path));
    expect(el.textContent).toContain('กรุณากรอกหมายเหตุ');

    type('textarea', 'เหตุผล');
    submit();
    const req = http.expectOne((r) => r.url.endsWith(path));
    expect(req.request.body).toEqual({ note: 'เหตุผล', version: 3 });
    req.flush(booking());
  });

  it('cancel and resubmit post to their own endpoints', async () => {
    await start(booking({ status: 'fleet_rejected', allowed_actions: ['cancel', 'resubmit'] }));
    await open('resubmit');
    submit();
    http.expectOne((r) => r.url.endsWith('/resubmit')).flush(booking());
    await settle();
    await open('cancel');
    submit();
    http.expectOne((r) => r.url.endsWith('/cancel')).flush(booking());
  });

  it('clicking the open action again closes its panel', async () => {
    await start(booking({ allowed_actions: ['approve'] }));
    await open('approve');
    expect(el.querySelector('form.panel')).not.toBeNull();
    await open('approve');
    expect(el.querySelector('form.panel')).toBeNull();
  });

  describe('assign', () => {
    it('lists options, disables the ones that cannot be chosen and says why, then assigns', async () => {
      await start(booking({ status: 'approved', allowed_actions: ['assign'] }));
      await open('assign');
      http.expectOne('/api/v1/bookings/44444444-4444-4444-4444-444444444444/assignment-options').flush(OPTIONS);
      await settle();

      const opts = [...el.querySelectorAll<HTMLOptionElement>('select')[0].querySelectorAll('option')];
      const bad = opts.find((o) => o.textContent!.includes('กข 9999'))!;
      expect(bad.disabled).toBe(true);
      expect(bad.textContent).toContain('ที่นั่งไม่พอ');
      expect(bad.textContent).toContain('ชนเวลากับใบอื่น');
      expect(opts.find((o) => o.textContent!.includes('กข 1234'))!.disabled).toBe(false);

      submit();
      await settle();
      expect(el.textContent).toContain('กรุณาเลือกรถและคนขับ');

      const selects = el.querySelectorAll('select');
      type('select:nth-of-type(1)', 'v1');
      (selects[1] as HTMLSelectElement).value = 'd1';
      selects[1].dispatchEvent(new Event('change'));
      submit();
      const req = http.expectOne((r) => r.url.endsWith('/assign'));
      expect(req.request.body).toEqual({ vehicle_id: 'v1', driver_id: 'd1', version: 3 });
      req.flush(booking());
    });

    it('starts with the current vehicle and driver when changing an assignment', async () => {
      await start(
        booking({
          status: 'assigned',
          allowed_actions: ['assign'],
          assignment: { vehicle_id: 'v1', vehicle_plate: 'กข 1234', driver_id: 'd1', driver_name: 'สมศักดิ์', driver_mobile: '0811111111', fleet_admin_name: 'แอดมิน', assigned_at: '2026-12-01T00:00:00Z' },
        }),
      );
      await open('assign');
      http.expectOne((r) => r.url.endsWith('/assignment-options')).flush(OPTIONS);
      await settle();
      submit();
      const req = http.expectOne((r) => r.url.endsWith('/assign'));
      expect(req.request.body).toEqual({ vehicle_id: 'v1', driver_id: 'd1', version: 3 });
      req.flush(booking());
    });

    it('lists the bookings in the way when the server reports a double booking', async () => {
      await start(booking({ status: 'approved', allowed_actions: ['assign'] }));
      await open('assign');
      http.expectOne((r) => r.url.endsWith('/assignment-options')).flush(OPTIONS);
      await settle();
      type('select:nth-of-type(1)', 'v1');
      const d = el.querySelectorAll('select')[1] as HTMLSelectElement;
      d.value = 'd1';
      d.dispatchEvent(new Event('change'));
      submit();
      http.expectOne((r) => r.url.endsWith('/assign')).flush(
        problem(409, 'RESOURCE_CONFLICT', {
          conflicts: [{ resource: 'vehicle', booking_id: 'x', booking_no: '2026-3', start_at: '2026-12-20T02:00:00Z', end_at: '2026-12-20T05:00:00Z' }],
        }),
        { status: 409, statusText: 'x' },
      );
      await settle();
      expect(alert()).toContain('รถหรือคนขับถูกจองในช่วงเวลานี้แล้ว');
      expect(el.querySelector('[role=alert] li')!.textContent).toContain('รถชนกับใบ 2026-3');
      expect(refreshed).toBe(0); // a conflict is not staleness: the user stays on the panel to pick again
    });
  });

  describe('complete', () => {
    const assigned = () => booking({ status: 'assigned', allowed_actions: ['complete'], km_start_suggested: 1000 });
    const km = (start: string, end: string) => {
      type('input[type=number]:nth-of-type(1)', start);
      const inputs = el.querySelectorAll<HTMLInputElement>('input[type=number]');
      inputs[0].value = start;
      inputs[0].dispatchEvent(new Event('input'));
      inputs[1].value = end;
      inputs[1].dispatchEvent(new Event('input'));
    };

    it('suggests the car\'s last odometer reading as the start', async () => {
      await start(assigned());
      await open('complete');
      expect(el.querySelectorAll<HTMLInputElement>('input[type=number]')[0].value).toBe('1000');
    });

    it('sends the readings as numbers', async () => {
      await start(assigned());
      await open('complete');
      km('1000', '1050.5');
      submit();
      const req = http.expectOne((r) => r.url.endsWith('/complete'));
      expect(req.request.body).toEqual({ km_start: 1000, km_end: 1050.5, version: 3 });
      req.flush(booking());
    });

    it('refuses an end that is not above the start', async () => {
      await start(assigned());
      await open('complete');
      km('1000', '1000');
      submit();
      await settle();
      http.expectNone((r) => r.url.endsWith('/complete'));
      expect(alert()).toContain('ต้องมากกว่า');
    });

    it('asks for a reason when the start differs from the suggestion, and sends it', async () => {
      await start(assigned());
      await open('complete');
      km('990', '1050');
      await settle();
      submit();
      await settle();
      http.expectNone((r) => r.url.endsWith('/complete'));
      expect(alert()).toContain('ต้องระบุเหตุผล');

      type('input[type=text]', 'มาตรวัดเสีย');
      submit();
      const req = http.expectOne((r) => r.url.endsWith('/complete'));
      expect(req.request.body).toEqual({ km_start: 990, km_end: 1050, km_start_override_reason: 'มาตรวัดเสีย', version: 3 });
      req.flush(booking());
    });
  });

  describe('someone else got there first', () => {
    it.each(['VERSION_CONFLICT', 'ILLEGAL_TRANSITION'])('%s: tells the user, closes the panel and asks the page to reload', async (code) => {
      await start(booking({ allowed_actions: ['approve'] }));
      await open('approve');
      submit();
      http.expectOne((r) => r.url.endsWith('/approve')).flush(problem(409, code), { status: 409, statusText: 'x' });
      await settle();
      expect(refreshed).toBe(1);
      expect(el.querySelector('form.panel')).toBeNull();
      expect(alert()).not.toBe('');
    });

    it('closes an open panel when a reload takes its action away', async () => {
      await start(booking({ allowed_actions: ['approve', 'reject'] }));
      await open('approve');
      expect(el.querySelector('form.panel')).not.toBeNull();
      fixture.componentRef.setInput('booking', booking({ status: 'approved', allowed_actions: ['reject'], version: 4 }));
      await settle();
      expect(el.querySelector('form.panel')).toBeNull();
      expect(labels()).toEqual(['ถอนการอนุมัติ']);
    });

    it('uses the new version after a reload', async () => {
      await start(booking({ allowed_actions: ['approve'], version: 3 }));
      fixture.componentRef.setInput('booking', booking({ allowed_actions: ['approve'], version: 4 }));
      await settle();
      await open('approve');
      submit();
      const req = http.expectOne((r) => r.url.endsWith('/approve'));
      expect(req.request.body).toEqual({ version: 4 });
      req.flush(booking());
    });
  });

  it('keeps the panel and shows the message for any other failure', async () => {
    await start(booking({ allowed_actions: ['approve'] }));
    await open('approve');
    submit();
    http.expectOne((r) => r.url.endsWith('/approve')).flush(problem(422, 'SELF_APPROVAL'), { status: 422, statusText: 'x' });
    await settle();
    expect(alert()).toContain('ไม่สามารถอนุมัติหรือไม่อนุมัติใบจองของตัวเองได้');
    expect(el.querySelector('form.panel')).not.toBeNull();
    expect(refreshed).toBe(0);
  });
});
