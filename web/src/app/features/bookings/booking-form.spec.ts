import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { booking, problem } from '../../core/testing';
import { BookingForm } from './booking-form';

describe('BookingForm', () => {
  let http: HttpTestingController;
  let router: Router;
  let fixture: ComponentFixture<BookingForm>;
  let el: HTMLElement;

  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };

  async function start(id?: string) {
    TestBed.configureTestingModule({
      imports: [BookingForm],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
    fixture = TestBed.createComponent(BookingForm);
    if (id) fixture.componentRef.setInput('id', id);
    el = fixture.nativeElement;
    await settle();
  }

  const q = (sel: string) => el.querySelector(sel) as HTMLInputElement;
  const set = (sel: string, v: string) => {
    const i = q(sel);
    i.value = v;
    i.dispatchEvent(new Event('input'));
  };
  const submit = () => el.querySelector('form')!.dispatchEvent(new Event('submit'));
  const passengers = () => [...el.querySelectorAll<HTMLInputElement>('fieldset input')];

  function fillValid() {
    set('[formcontrolname=purpose]', '  ประชุมที่กรมฯ ');
    set('[formcontrolname=origin]', 'สำนักงาน');
    set('[formcontrolname=destination]', 'กรมฯ');
    set('[formcontrolname=startAt]', '2026-12-20T09:30');
    set('[formcontrolname=endAt]', '2026-12-20T16:00');
    set('fieldset input', ' สมชาย ใจดี ');
  }

  afterEach(() => http.verify());

  it('shows the minimum lead time as a hint, and survives its failure', async () => {
    await start();
    http.expectOne('/api/v1/settings/booking').flush({ min_lead: { working_days: 2 } });
    await settle();
    expect(el.querySelector('.hint')!.textContent).toContain('2 วันทำการ');
  });

  it('still works when the hint cannot be loaded', async () => {
    await start();
    http.expectOne('/api/v1/settings/booking').flush(problem(500, 'INTERNAL'), { status: 500, statusText: 'x' });
    await settle();
    expect(el.querySelector('.hint')).toBeNull();
    expect(el.querySelector('form')).not.toBeNull();
  });

  it('sends Bangkok times as UTC, trims text, and opens the new booking', async () => {
    await start();
    http.expectOne('/api/v1/settings/booking').flush({ min_lead: { working_days: 0 } });
    const nav = vi.spyOn(router, 'navigate').mockResolvedValue(true);
    fillValid();
    submit();
    const req = http.expectOne('/api/v1/bookings');
    expect(req.request.method).toBe('POST');
    expect(req.request.body).toEqual({
      purpose: 'ประชุมที่กรมฯ',
      origin: 'สำนักงาน',
      destination: 'กรมฯ',
      start_at: '2026-12-20T02:30:00.000Z',
      end_at: '2026-12-20T09:00:00.000Z',
      passengers: ['สมชาย ใจดี'],
      overtime_compensation: { requested: false, detail: null },
    });
    req.flush(booking({ id: 'new-id' }), { status: 201, statusText: 'Created' });
    await settle();
    expect(nav).toHaveBeenCalledWith(['/bookings', 'new-id']);
  });

  it('includes the contact number only when typed', async () => {
    await start();
    http.expectOne('/api/v1/settings/booking').flush({ min_lead: { working_days: 0 } });
    vi.spyOn(router, 'navigate').mockResolvedValue(true);
    fillValid();
    set('[formcontrolname=contactMobile]', '0899999999');
    submit();
    const req = http.expectOne('/api/v1/bookings');
    expect(req.request.body.contact_mobile).toBe('0899999999');
    req.flush(booking(), { status: 201, statusText: 'Created' });
  });

  it('does not call the API for an invalid form and says what is wrong', async () => {
    await start();
    http.expectOne('/api/v1/settings/booking').flush({ min_lead: { working_days: 0 } });
    submit();
    await settle();
    http.expectNone('/api/v1/bookings');
    for (const text of ['กรุณากรอกวัตถุประสงค์', 'กรุณากรอกต้นทางและปลายทาง', 'กรุณาระบุเวลาเริ่มและสิ้นสุด', 'กรุณากรอกชื่อผู้โดยสารคนที่ 1']) {
      expect(el.textContent).toContain(text);
    }
  });

  it('refuses an end that is not after the start', async () => {
    await start();
    http.expectOne('/api/v1/settings/booking').flush({ min_lead: { working_days: 0 } });
    fillValid();
    set('[formcontrolname=endAt]', '2026-12-20T09:30');
    submit();
    await settle();
    http.expectNone('/api/v1/bookings');
    expect(el.textContent).toContain('เวลาสิ้นสุดต้องหลังเวลาเริ่ม');
  });

  it('requires a detail when overtime is claimed, and sends it', async () => {
    await start();
    http.expectOne('/api/v1/settings/booking').flush({ min_lead: { working_days: 0 } });
    vi.spyOn(router, 'navigate').mockResolvedValue(true);
    fillValid();
    q('[formcontrolname=overtime]').click();
    await settle();
    submit();
    await settle();
    http.expectNone('/api/v1/bookings');
    expect(el.textContent).toContain('กรุณาระบุรายละเอียดการเบิกค่าตอบแทน');

    set('[formcontrolname=overtimeDetail]', ' 2 ชั่วโมง ');
    submit();
    const req = http.expectOne('/api/v1/bookings');
    expect(req.request.body.overtime_compensation).toEqual({ requested: true, detail: '2 ชั่วโมง' });
    req.flush(booking(), { status: 201, statusText: 'Created' });
  });

  it('adds and removes passengers but never drops the last one', async () => {
    await start();
    http.expectOne('/api/v1/settings/booking').flush({ min_lead: { working_days: 0 } });
    expect(passengers().length).toBe(1);
    expect((el.querySelector('fieldset .link') as HTMLButtonElement).disabled).toBe(true);
    (el.querySelector('fieldset .secondary') as HTMLButtonElement).click();
    await settle();
    expect(passengers().length).toBe(2);
    (el.querySelector('fieldset .link') as HTMLButtonElement).click();
    await settle();
    expect(passengers().length).toBe(1);
  });

  it('shows a business-rule failure from the server in Thai and keeps the form', async () => {
    await start();
    http.expectOne('/api/v1/settings/booking').flush({ min_lead: { working_days: 1 } });
    fillValid();
    submit();
    http.expectOne('/api/v1/bookings').flush(problem(422, 'BOOKING_TOO_SOON'), { status: 422, statusText: 'x' });
    await settle();
    expect(el.querySelector('[role=alert]')!.textContent).toContain('จองล่วงหน้าไม่ถึงขั้นต่ำ');
    expect(q('[formcontrolname=purpose]').value).toBe('  ประชุมที่กรมฯ ');
    expect((el.querySelector('button[type=submit]') as HTMLButtonElement).disabled).toBe(false);
  });

  it('lists the server\'s field errors', async () => {
    await start();
    http.expectOne('/api/v1/settings/booking').flush({ min_lead: { working_days: 0 } });
    fillValid();
    submit();
    http
      .expectOne('/api/v1/bookings')
      .flush(problem(400, 'VALIDATION_FAILED', { errors: [{ field: 'passengers[0]', message: 'too long' }] }), {
        status: 400,
        statusText: 'x',
      });
    await settle();
    expect(el.querySelector('[role=alert] li')!.textContent).toContain('passengers[0]');
  });

  describe('editing', () => {
    it('loads the booking into the form in Bangkok time', async () => {
      await start('b1');
      http.expectOne('/api/v1/bookings/b1').flush(booking({ allowed_actions: ['edit'] }));
      await settle();
      expect(q('[formcontrolname=purpose]').value).toBe('ประชุมที่กรมฯ');
      expect(q('[formcontrolname=startAt]').value).toBe('2026-12-20T09:30');
      expect(q('[formcontrolname=endAt]').value).toBe('2026-12-20T16:00');
      expect(passengers().map((i) => i.value)).toEqual(['สมชาย ใจดี', 'สมหญิง']);
      expect(el.querySelector('h1')!.textContent).toContain('แก้ไข');
    });

    it('does not call the API when nothing changed', async () => {
      await start('b1');
      http.expectOne('/api/v1/bookings/b1').flush(booking({ allowed_actions: ['edit'] }));
      await settle();
      submit();
      await settle();
      expect(el.querySelector('[role=alert]')!.textContent).toContain('ไม่มีการเปลี่ยนแปลง');
    });

    it('PATCHes only the changed fields, with the version it loaded', async () => {
      await start('b1');
      http.expectOne('/api/v1/bookings/b1').flush(booking({ allowed_actions: ['edit'], version: 5 }));
      await settle();
      const nav = vi.spyOn(router, 'navigate').mockResolvedValue(true);
      set('[formcontrolname=purpose]', 'ประชุมใหม่');
      submit();
      const req = http.expectOne('/api/v1/bookings/b1');
      expect(req.request.method).toBe('PATCH');
      expect(req.request.body).toEqual({ version: 5, changes: { purpose: 'ประชุมใหม่' } });
      req.flush(booking());
      await settle();
      expect(nav).toHaveBeenCalledWith(['/bookings', 'b1']);
    });

    it('refuses to edit a booking whose "edit" action is gone', async () => {
      await start('b1');
      http.expectOne('/api/v1/bookings/b1').flush(booking({ allowed_actions: [] }));
      await settle();
      expect(el.querySelector('[role=alert]')!.textContent).toContain('แก้ไขไม่ได้');
    });
  });
});
