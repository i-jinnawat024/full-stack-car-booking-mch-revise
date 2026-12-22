import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter, Router } from '@angular/router';
import { me, problem } from '../../core/testing';
import { Login } from './login';

describe('Login', () => {
  let http: HttpTestingController;
  let router: Router;

  function setup(returnUrl?: string) {
    TestBed.configureTestingModule({
      imports: [Login],
      providers: [
        provideRouter([]),
        provideHttpClient(),
        provideHttpClientTesting(),
        {
          provide: ActivatedRoute,
          useValue: { snapshot: { queryParamMap: convertToParamMap(returnUrl ? { returnUrl } : {}) } },
        },
      ],
    });
    http = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
    return TestBed.createComponent(Login);
  }

  const fill = (el: HTMLElement, id: string, pw: string) => {
    const inputs = el.querySelectorAll('input');
    inputs[0].value = id;
    inputs[0].dispatchEvent(new Event('input'));
    inputs[1].value = pw;
    inputs[1].dispatchEvent(new Event('input'));
  };

  afterEach(() => http.verify());

  it('does not call the API with an empty form and shows what is missing', async () => {
    const f = setup();
    await f.whenStable();
    const el = f.nativeElement as HTMLElement;
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    await f.whenStable();
    http.expectNone('/api/v1/auth/login');
    expect(el.textContent).toContain('กรุณากรอกรหัสพนักงาน');
    expect(el.textContent).toContain('กรุณากรอกรหัสผ่าน');
  });

  it('signs in, trims the employee id, and goes home', async () => {
    const f = setup();
    const nav = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
    await f.whenStable();
    const el = f.nativeElement as HTMLElement;
    fill(el, '  e1  ', 'secret123');
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    const req = http.expectOne('/api/v1/auth/login');
    expect(req.request.body).toEqual({ employee_id: 'e1', password: 'secret123' });
    req.flush(me('user'));
    await f.whenStable();
    expect(nav).toHaveBeenCalledWith('/');
  });

  it('sends a user who must change their password to /change-password', async () => {
    const f = setup();
    const nav = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
    await f.whenStable();
    const el = f.nativeElement as HTMLElement;
    fill(el, 'e1', 'secret123');
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    http.expectOne('/api/v1/auth/login').flush(me('user', { must_change_password: true }));
    await f.whenStable();
    expect(nav).toHaveBeenCalledWith('/change-password');
  });

  it('shows the failure, clears the password and re-enables the button', async () => {
    const f = setup();
    await f.whenStable();
    const el = f.nativeElement as HTMLElement;
    fill(el, 'e1', 'wrong-pass');
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    http.expectOne('/api/v1/auth/login').flush(problem(401, 'UNAUTHENTICATED'), { status: 401, statusText: 'x' });
    await f.whenStable();
    expect(el.querySelector('[role=alert]')?.textContent?.trim()).toBe('รหัสพนักงานหรือรหัสผ่านไม่ถูกต้อง');
    expect((el.querySelectorAll('input')[1] as HTMLInputElement).value).toBe('');
    expect((el.querySelector('button[type=submit]') as HTMLButtonElement).disabled).toBe(false);
  });

  it('shows and hides the password without submitting the form', async () => {
    const f = setup();
    await f.whenStable();
    const el = f.nativeElement as HTMLElement;
    fill(el, 'e1', 'secret123');
    const input = el.querySelector<HTMLInputElement>('#password')!;
    const toggle = el.querySelector<HTMLButtonElement>('.reveal')!;
    expect(input.type).toBe('password');
    toggle.click();
    await f.whenStable();
    expect([input.type, input.value]).toEqual(['text', 'secret123']);
    toggle.click();
    await f.whenStable();
    expect(input.type).toBe('password');
    http.expectNone('/api/v1/auth/login');
  });

  it.each([
    ['/bookings?page=2', '/bookings?page=2'],
    ['//evil.example/phish', '/'],
    ['https://evil.example', '/'],
    ['javascript:alert(1)', '/'],
  ])('returnUrl %s goes to %s', async (returnUrl, expected) => {
    const f = setup(returnUrl);
    const nav = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
    await f.whenStable();
    const el = f.nativeElement as HTMLElement;
    fill(el, 'e1', 'secret123');
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    http.expectOne('/api/v1/auth/login').flush(me('user'));
    await f.whenStable();
    expect(nav).toHaveBeenCalledWith(expected);
  });
});
