import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { problem, vehicle } from '../../core/testing';
import { Vehicles } from './vehicles';

describe('Vehicles', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<Vehicles>;
  let el: HTMLElement;

  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };
  const list = () => http.match((r) => r.url === '/api/v1/vehicles' && r.method === 'GET');

  async function start(items = [vehicle()]) {
    TestBed.configureTestingModule({ imports: [Vehicles], providers: [provideHttpClient(), provideHttpClientTesting()] });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(Vehicles);
    el = fixture.nativeElement;
    await settle();
    list()[0].flush(items);
    await settle();
  }

  const q = <T extends Element>(s: string) => el.querySelector(s) as T;
  const type = (sel: string, v: string) => {
    const i = q<HTMLInputElement | HTMLSelectElement>(sel);
    i.value = v;
    i.dispatchEvent(new Event(i instanceof HTMLSelectElement ? 'change' : 'input'));
  };
  const click = async (sel: string) => {
    q<HTMLButtonElement>(sel).click();
    await settle();
  };
  const submit = async () => {
    q('form.card').dispatchEvent(new Event('submit'));
    await settle();
  };
  const button = (text: string) => [...el.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent!.includes(text))!;

  afterEach(() => http.verify());

  it('lists vehicles with Thai status', async () => {
    await start([vehicle(), vehicle({ id: 'v2', plate: 'ขค 5555', status: 'unavailable' })]);
    const rows = [...el.querySelectorAll('tbody tr')].map((r) => r.textContent!.replace(/\s+/g, ' '));
    expect(rows[0]).toContain('กข 1234');
    expect(rows[1]).toContain('ไม่พร้อมใช้งาน');
  });

  it('searches with the typed text and status', async () => {
    await start();
    type('input[type=search]', '  กข ');
    type('select', 'unavailable');
    await settle();
    const reqs = list();
    const last = reqs.at(-1)!;
    expect(last.request.params.get('q')).toBe('กข');
    expect(last.request.params.get('status')).toBe('unavailable');
    reqs.forEach((r) => r.flush([]));
  });

  it('creates a vehicle with trimmed text and reloads the list', async () => {
    await start();
    await click('header button');
    type('[formcontrolname=plate]', ' ขค 5555 ');
    type('[formcontrolname=vehicleType]', 'รถเก๋ง');
    type('[formcontrolname=seats]', '4');
    type('[formcontrolname=lastOdometer]', '500');
    await submit();
    const req = http.expectOne((r) => r.url === '/api/v1/vehicles' && r.method === 'POST');
    expect(req.request.body).toEqual({ plate: 'ขค 5555', vehicle_type: 'รถเก๋ง', seats: 4, status: 'available', last_odometer: 500 });
    req.flush(vehicle());
    await settle();
    list()[0].flush([vehicle()]);
    await settle();
    expect(el.querySelector('.ok')!.textContent).toContain('เพิ่มรถแล้ว');
    expect(el.querySelector('form.card')).toBeNull();
  });

  it('does not call the API for an incomplete form', async () => {
    await start();
    await click('header button');
    await submit();
    http.expectNone((r) => r.method === 'POST');
    expect(el.textContent).toContain('กรุณากรอกทะเบียน');
  });

  it('a duplicate plate is explained and the form stays open', async () => {
    await start();
    await click('header button');
    type('[formcontrolname=plate]', 'กข 1234');
    type('[formcontrolname=vehicleType]', 'รถตู้');
    type('[formcontrolname=seats]', '9');
    await submit();
    http.expectOne((r) => r.method === 'POST').flush(
      problem(409, 'DUPLICATE', { errors: [{ field: 'plate', message: 'already exists' }] }),
      { status: 409, statusText: 'x' },
    );
    await settle();
    expect(el.querySelector('[role=alert]')!.textContent).toContain('ทะเบียนนี้มีอยู่แล้ว');
    expect(el.querySelector('form.card')).not.toBeNull();
  });

  it('edits by sending only what changed', async () => {
    await start();
    await click('.row-actions button');
    expect(q<HTMLInputElement>('[formcontrolname=plate]').value).toBe('กข 1234');
    expect(el.querySelector('[formcontrolname=lastOdometer]')).toBeNull(); // the API cannot change it
    await submit();
    expect(el.querySelector('[role=alert]')!.textContent).toContain('ไม่มีการเปลี่ยนแปลง');
    http.expectNone((r) => r.method === 'PATCH');

    type('[formcontrolname=status]', 'unavailable');
    await submit();
    const req = http.expectOne((r) => r.method === 'PATCH');
    expect(req.request.url).toBe('/api/v1/vehicles/55555555-5555-5555-5555-555555555555');
    expect(req.request.body).toEqual({ status: 'unavailable' });
    req.flush(vehicle({ status: 'unavailable' }));
    await settle();
    list()[0].flush([]);
  });

  describe('delete', () => {
    it('does nothing when the user declines', async () => {
      await start();
      vi.spyOn(window, 'confirm').mockReturnValue(false);
      (el.querySelectorAll('.row-actions button')[1] as HTMLButtonElement).click();
      await settle();
      http.expectNone((r) => r.method === 'DELETE');
    });

    it('deletes after confirmation and reloads', async () => {
      await start();
      vi.spyOn(window, 'confirm').mockReturnValue(true);
      (el.querySelectorAll('.row-actions button')[1] as HTMLButtonElement).click();
      await settle();
      http.expectOne((r) => r.method === 'DELETE').flush(null, { status: 204, statusText: 'No Content' });
      await settle();
      list()[0].flush([]);
      await settle();
      expect(el.querySelector('.ok')!.textContent).toContain('ลบรถ กข 1234 แล้ว');
    });

    it('a vehicle that bookings still reference says to mark it unavailable instead', async () => {
      await start();
      vi.spyOn(window, 'confirm').mockReturnValue(true);
      (el.querySelectorAll('.row-actions button')[1] as HTMLButtonElement).click();
      await settle();
      http.expectOne((r) => r.method === 'DELETE').flush(problem(409, 'IN_USE'), { status: 409, statusText: 'x' });
      await settle();
      expect(el.querySelector('[role=alert]')!.textContent).toContain('ไม่พร้อมใช้งาน');
    });
  });

  it('button exists to open the create form', async () => {
    await start();
    expect(button('เพิ่มรถ')).toBeTruthy();
  });
});
