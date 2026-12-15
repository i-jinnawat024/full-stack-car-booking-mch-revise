import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { problem } from '../../core/testing';
import { Settings } from './settings';

describe('Settings', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<Settings>;
  let el: HTMLElement;
  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };

  async function start(days = 1) {
    TestBed.configureTestingModule({ imports: [Settings], providers: [provideHttpClient(), provideHttpClientTesting()] });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(Settings);
    el = fixture.nativeElement;
    await settle();
    http.expectOne('/api/v1/settings/booking').flush({ min_lead: { working_days: days } });
    await settle();
  }
  const input = () => el.querySelector<HTMLInputElement>('input')!;
  const set = (v: string) => {
    input().value = v;
    input().dispatchEvent(new Event('input'));
  };
  const submit = async () => {
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    await settle();
  };

  afterEach(() => http.verify());

  it('shows the current value', async () => {
    await start(3);
    expect(input().value).toBe('3');
  });

  it('saves the new value in the shape the API expects, including an explicit 0', async () => {
    await start(2);
    set('0');
    await submit();
    const req = http.expectOne((r) => r.method === 'PUT');
    expect(req.request.body).toEqual({ min_lead: { working_days: 0 } });
    req.flush({ min_lead: { working_days: 0 } });
    await settle();
    expect(el.querySelector('.ok')!.textContent).toContain('บันทึกแล้ว');
    expect(input().value).toBe('0');
  });

  it.each(['-1', '366', '1.5', ''])('refuses %s without calling the API', async (v) => {
    await start(2);
    set(v);
    await submit();
    http.expectNone((r) => r.method === 'PUT');
    expect(el.textContent).toContain('0–365');
  });

  it('shows the server error', async () => {
    await start(2);
    set('5');
    await submit();
    http.expectOne((r) => r.method === 'PUT').flush(problem(403, 'FORBIDDEN'), { status: 403, statusText: 'x' });
    await settle();
    expect(el.querySelector('[role=alert]')!.textContent).toContain('ไม่มีสิทธิ์');
  });

  it('shows the error and no form when the settings cannot be loaded', async () => {
    TestBed.configureTestingModule({ imports: [Settings], providers: [provideHttpClient(), provideHttpClientTesting()] });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(Settings);
    el = fixture.nativeElement;
    await settle();
    http.expectOne('/api/v1/settings/booking').flush(problem(500, 'INTERNAL'), { status: 500, statusText: 'x' });
    await settle();
    expect(el.querySelector('form')).toBeNull();
    expect(el.querySelector('[role=alert]')).not.toBeNull();
  });
});
