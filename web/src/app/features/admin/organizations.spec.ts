import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { org, problem } from '../../core/testing';
import { Organizations } from './organizations';

describe('Organizations', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<Organizations>;
  let el: HTMLElement;
  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };

  async function start() {
    TestBed.configureTestingModule({ imports: [Organizations], providers: [provideHttpClient(), provideHttpClientTesting()] });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(Organizations);
    el = fixture.nativeElement;
    await settle();
    http.expectOne('/api/v1/organizations').flush([org()]);
    await settle();
  }
  const type = (sel: string, v: string) => {
    const i = el.querySelector<HTMLInputElement>(sel)!;
    i.value = v;
    i.dispatchEvent(new Event('input'));
  };
  const submit = async () => {
    el.querySelector('form.card')!.dispatchEvent(new Event('submit'));
    await settle();
  };

  afterEach(() => http.verify());

  it('creates an organization with trimmed names', async () => {
    await start();
    el.querySelector<HTMLButtonElement>('header button')!.click();
    await settle();
    type('[formcontrolname=name]', '  ฝ่ายบริหาร ');
    type('[formcontrolname=shortName]', ' ฝบ. ');
    await submit();
    const req = http.expectOne((r) => r.method === 'POST');
    expect(req.request.body).toEqual({ name: 'ฝ่ายบริหาร', short_name: 'ฝบ.' });
    req.flush(org());
    await settle();
    http.expectOne('/api/v1/organizations').flush([org()]);
    await settle();
    expect(el.querySelector('.ok')!.textContent).toContain('เพิ่มหน่วยงานแล้ว');
  });

  it('refuses blank names without calling the API', async () => {
    await start();
    el.querySelector<HTMLButtonElement>('header button')!.click();
    await settle();
    type('[formcontrolname=name]', '   ');
    type('[formcontrolname=shortName]', 'x');
    await submit();
    http.expectNone((r) => r.method === 'POST');
    expect(el.querySelector('[role=alert]')!.textContent).toContain('กรุณากรอก');
  });

  it('edits through PATCH on the right id and warns that old bookings keep their snapshot', async () => {
    await start();
    el.querySelector<HTMLButtonElement>('.row-actions button')!.click();
    await settle();
    expect(el.textContent).toContain('ใบจองเก่าเก็บชื่อหน่วยงาน');
    expect(el.querySelector<HTMLInputElement>('[formcontrolname=name]')!.value).toBe('กองกลาง');
    type('[formcontrolname=name]', 'กองกลางใหม่');
    await submit();
    const req = http.expectOne((r) => r.method === 'PATCH');
    expect(req.request.url).toBe('/api/v1/organizations/22222222-2222-2222-2222-222222222222');
    expect(req.request.body).toEqual({ name: 'กองกลางใหม่', short_name: 'กก.' });
    req.flush(org());
    await settle();
    http.expectOne('/api/v1/organizations').flush([]);
  });

  it('explains a duplicate name', async () => {
    await start();
    el.querySelector<HTMLButtonElement>('header button')!.click();
    await settle();
    type('[formcontrolname=name]', 'กองกลาง');
    type('[formcontrolname=shortName]', 'กก.');
    await submit();
    http.expectOne((r) => r.method === 'POST').flush(problem(409, 'DUPLICATE'), { status: 409, statusText: 'x' });
    await settle();
    expect(el.querySelector('[role=alert]')!.textContent).toContain('ชื่อหน่วยงานนี้มีอยู่แล้ว');
  });
});
