import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { SessionService } from '../../core/session';
import { me, problem } from '../../core/testing';
import { ChangePassword } from './change-password';

describe('ChangePassword', () => {
  let http: HttpTestingController;
  let router: Router;

  async function setup() {
    TestBed.configureTestingModule({
      imports: [ChangePassword],
      providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()],
    });
    http = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
    const p = TestBed.inject(SessionService).login('e1', 'old');
    http.expectOne('/api/v1/auth/login').flush(me('user', { must_change_password: true }));
    await p;
    const fixture = TestBed.createComponent(ChangePassword);
    await fixture.whenStable();
    return fixture;
  }

  const type = (el: HTMLElement, values: string[]) =>
    el.querySelectorAll('input').forEach((input, i) => {
      input.value = values[i];
      input.dispatchEvent(new Event('input'));
    });
  const submit = (el: HTMLElement) => el.querySelector('form')!.dispatchEvent(new Event('submit'));

  afterEach(() => http.verify());

  it('explains a forced change', async () => {
    const f = await setup();
    expect((f.nativeElement as HTMLElement).textContent).toContain('ต้องเปลี่ยนรหัสผ่านก่อนเริ่มใช้งาน');
  });

  it('refuses a too-short or mismatched new password without calling the server', async () => {
    const f = await setup();
    const el = f.nativeElement as HTMLElement;
    type(el, ['old-pass', 'short', 'short']);
    submit(el);
    await f.whenStable();
    expect(el.textContent).toContain('ยาว 8–128');

    type(el, ['old-pass', 'long-enough-1', 'long-enough-2']);
    submit(el);
    await f.whenStable();
    expect(el.textContent).toContain('ไม่ตรงกัน');
    http.expectNone('/api/v1/auth/change-password');
  });

  it('changes the password, refreshes the user and goes home', async () => {
    const f = await setup();
    const nav = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
    const el = f.nativeElement as HTMLElement;
    type(el, ['old-pass', 'long-enough-1', 'long-enough-1']);
    submit(el);
    http.expectOne('/api/v1/auth/change-password').flush(null, { status: 204, statusText: 'No Content' });
    await new Promise((r) => setTimeout(r)); // let the component's await continue to the /auth/me refresh
    http.expectOne('/api/v1/auth/me').flush(me('user'));
    await new Promise((r) => setTimeout(r));
    await f.whenStable();
    expect(nav).toHaveBeenCalledWith('/');
    expect(TestBed.inject(SessionService).mustChangePassword()).toBe(false);
  });

  it('shows the server\'s message for the field it rejected', async () => {
    const f = await setup();
    const el = f.nativeElement as HTMLElement;
    type(el, ['wrong-old', 'long-enough-1', 'long-enough-1']);
    submit(el);
    http
      .expectOne('/api/v1/auth/change-password')
      .flush(
        problem(400, 'VALIDATION_FAILED', { errors: [{ field: 'current_password', message: 'รหัสผ่านเดิมไม่ถูกต้อง' }] }),
        { status: 400, statusText: 'x' },
      );
    await f.whenStable();
    expect(el.querySelector('[role=alert]')!.textContent).toContain('รหัสผ่านเดิมไม่ถูกต้อง');
  });

  it('a wrong current password (plain 403) is explained, not shown as "no permission"', async () => {
    const f = await setup();
    const el = f.nativeElement as HTMLElement;
    type(el, ['wrong-old', 'long-enough-1', 'long-enough-1']);
    submit(el);
    http
      .expectOne('/api/v1/auth/change-password')
      .flush(problem(403, 'FORBIDDEN'), { status: 403, statusText: 'x' });
    await f.whenStable();
    expect(el.querySelector('[role=alert]')!.textContent!.trim()).toBe('รหัสผ่านเดิมไม่ถูกต้อง');
  });
});
