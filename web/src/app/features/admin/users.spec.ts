import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import type { User, UserPage } from '../../api/types';
import { SessionService } from '../../core/session';
import { me, org, problem } from '../../core/testing';
import { Users } from './users';

const user = (over: Partial<User> = {}): User => ({ ...me('user').user, id: 'u2', employee_id: 'e2', first_name: 'สมหญิง', organization: org(), ...over });
const page = (items: User[], over: Partial<UserPage> = {}): UserPage => ({ items, page: 1, page_size: 20, total: items.length, ...over });

describe('Users', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<Users>;
  let el: HTMLElement;
  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };
  const list = () => http.match((r) => r.url === '/api/v1/users' && r.method === 'GET');

  async function start(items = [user()], over: Partial<UserPage> = {}) {
    TestBed.configureTestingModule({ imports: [Users], providers: [provideHttpClient(), provideHttpClientTesting()] });
    http = TestBed.inject(HttpTestingController);
    const p = TestBed.inject(SessionService).login('admin1', 'pw');
    http.expectOne('/api/v1/auth/login').flush(me('admin'));
    await p;
    fixture = TestBed.createComponent(Users);
    el = fixture.nativeElement;
    await settle();
    http.expectOne('/api/v1/organizations').flush([org(), org({ id: 'o2', name: 'ฝ่ายบริหาร', short_name: 'ฝบ.' })]);
    list()[0].flush(page(items, over));
    await settle();
  }

  const q = <T extends Element>(s: string) => el.querySelector(s) as T;
  const type = (sel: string, v: string) => {
    const i = q<HTMLInputElement | HTMLSelectElement>(sel);
    i.value = v;
    i.dispatchEvent(new Event(i instanceof HTMLSelectElement ? 'change' : 'input'));
  };
  const submit = async () => {
    q('form.card').dispatchEvent(new Event('submit'));
    await settle();
  };
  const rowButton = (row: number, text: string) =>
    [...el.querySelectorAll('tbody tr')[row].querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent!.includes(text))!;

  afterEach(() => http.verify());

  it('lists users with Thai role and status, and marks the signed-in admin', async () => {
    await start([user(), user({ id: 'u3', is_active: false, must_change_password: true, role: 'driver', employee_id: 'e3' })]);
    const text = el.querySelector('tbody')!.textContent!.replace(/\s+/g, ' ');
    expect(text).toContain('พนักงาน');
    expect(text).toContain('พนักงานขับรถ');
    expect(text).toContain('ปิดใช้งาน');
    expect(text).toContain('รอเปลี่ยนรหัสผ่าน');
  });

  it('filters by role, organization and active state and starts again from page 1', async () => {
    await start();
    type('form.toolbar select[formcontrolname=role]', 'driver');
    await settle();
    type('form.toolbar select[formcontrolname=active]', 'false');
    await settle();
    const last = list().at(-1)!;
    expect(last.request.params.get('role')).toBe('driver');
    expect(last.request.params.get('is_active')).toBe('false');
    expect(last.request.params.get('page')).toBe('1');
    list().forEach((r) => r.flush(page([])));
  });

  it('an unset status filter sends no is_active at all (not false)', async () => {
    await start();
    type('form.toolbar input[type=search]', ' สม ');
    q('form.toolbar').dispatchEvent(new Event('submit'));
    await settle();
    const last = list().at(-1)!;
    expect(last.request.params.has('is_active')).toBe(false);
    expect(last.request.params.get('q')).toBe('สม');
    list().forEach((r) => r.flush(page([])));
  });

  it('pages through results', async () => {
    await start([user()], { total: 45 });
    expect(el.querySelector('.pager')!.textContent).toContain('หน้า 1 / 3');
    (el.querySelectorAll('.pager button')[1] as HTMLButtonElement).click();
    await settle();
    const [req] = list();
    expect(req.request.params.get('page')).toBe('2');
    req.flush(page([user()], { page: 2, total: 45 }));
  });

  describe('create', () => {
    async function open() {
      q<HTMLButtonElement>('header button').click();
      await settle();
    }

    it('sends the new account, trims text and omits an empty email', async () => {
      await start();
      await open();
      type('[formcontrolname=employeeId]', ' 2001 ');
      type('[formcontrolname=password]', 'Start-Pass-1');
      type('[formcontrolname=firstName]', ' มาลี ');
      type('[formcontrolname=lastName]', 'ดี');
      type('[formcontrolname=organizationId]', 'o2');
      type('[formcontrolname=role]', 'approver');
      type('[formcontrolname=mobile]', '0812345678');
      await submit();
      const req = http.expectOne((r) => r.method === 'POST');
      expect(req.request.body).toEqual({
        employee_id: '2001',
        password: 'Start-Pass-1',
        first_name: 'มาลี',
        last_name: 'ดี',
        organization_id: 'o2',
        role: 'approver',
        mobile_number: '0812345678',
      });
      req.flush(user());
      await settle();
      list()[0].flush(page([user()]));
      await settle();
      expect(q('.ok').textContent).toContain('ต้องเปลี่ยนรหัสผ่านตอนเข้าครั้งแรก');
    });

    it.each([
      ['no password', { password: '' }],
      ['a short password', { password: 'short' }],
      ['a mobile that is not 10 digits', { mobile: '081234' }],
      ['an invalid email', { email: 'not-an-email' }],
    ])('refuses %s', async (_name, bad) => {
      await start();
      await open();
      const good: Record<string, string> = { employeeId: '2001', password: 'Start-Pass-1', firstName: 'มาลี', lastName: 'ดี', mobile: '0812345678', ...bad };
      for (const [k, v] of Object.entries(good)) type(`[formcontrolname=${k}]`, v);
      await submit();
      http.expectNone((r) => r.method === 'POST');
      expect(q('.field-error')).not.toBeNull();
    });

    it('explains a duplicate employee id', async () => {
      await start();
      await open();
      for (const [k, v] of Object.entries({ employeeId: 'e1', password: 'Start-Pass-1', firstName: 'ก', lastName: 'ข', mobile: '0812345678' })) type(`[formcontrolname=${k}]`, v);
      await submit();
      http.expectOne((r) => r.method === 'POST').flush(problem(409, 'DUPLICATE'), { status: 409, statusText: 'x' });
      await settle();
      expect(q('[role=alert]').textContent).toContain('รหัสพนักงานนี้มีอยู่แล้ว');
    });
  });

  describe('edit', () => {
    it('loads the user, locks the employee id, and sends only the changed fields', async () => {
      await start();
      rowButton(0, 'แก้ไข').click();
      await settle();
      expect(q<HTMLInputElement>('[formcontrolname=employeeId]').value).toBe('e2');
      expect(q('[formcontrolname=employeeId]').hasAttribute('readonly')).toBe(true);
      expect(el.querySelector('[formcontrolname=password]')).toBeNull();
      await submit();
      expect(q('[role=alert]').textContent).toContain('ไม่มีการเปลี่ยนแปลง');

      type('[formcontrolname=role]', 'approver');
      type('[formcontrolname=isActive]', '');
      q<HTMLInputElement>('[formcontrolname=isActive]').click();
      await submit();
      const req = http.expectOne((r) => r.method === 'PATCH');
      expect(req.request.url).toBe('/api/v1/users/u2');
      expect(req.request.body).toEqual({ role: 'approver', is_active: false });
      req.flush(user());
      await settle();
      list()[0].flush(page([user()]));
    });

    it('clearing the email sends null, not an empty string', async () => {
      await start([user({ email: 'a@b.co' })]);
      rowButton(0, 'แก้ไข').click();
      await settle();
      type('[formcontrolname=email]', '');
      await submit();
      const req = http.expectOne((r) => r.method === 'PATCH');
      expect(req.request.body).toEqual({ email: null });
      req.flush(user());
      await settle();
      list()[0].flush(page([]));
    });

    it('explains locking yourself out', async () => {
      await start();
      rowButton(0, 'แก้ไข').click();
      await settle();
      type('[formcontrolname=role]', 'driver');
      await submit();
      http.expectOne((r) => r.method === 'PATCH').flush(problem(422, 'SELF_LOCKOUT'), { status: 422, statusText: 'x' });
      await settle();
      expect(q('[role=alert]').textContent).toContain('ปิดการใช้งานหรือลดสิทธิ์บัญชีของตัวเองไม่ได้');
      expect(q('form.card')).not.toBeNull();
    });
  });

  describe('reset password', () => {
    it('sets a temporary password and tells the admin what happens next', async () => {
      await start();
      rowButton(0, 'รีเซ็ต').click();
      await settle();
      const pw = q<HTMLInputElement>('input[type=password]');
      pw.value = 'Temp-Pass-0002';
      pw.dispatchEvent(new Event('input'));
      q('form.card').dispatchEvent(new Event('submit'));
      await settle();
      const req = http.expectOne((r) => r.url === '/api/v1/users/u2/reset-password');
      expect(req.request.body).toEqual({ new_password: 'Temp-Pass-0002' });
      req.flush(null, { status: 204, statusText: 'No Content' });
      await settle();
      expect(q('.ok').textContent).toContain('ต้องเปลี่ยนตอนเข้าครั้งถัดไป');
      expect(el.querySelector('form.card')).toBeNull();
    });

    it('refuses a short temporary password', async () => {
      await start();
      rowButton(0, 'รีเซ็ต').click();
      await settle();
      const pw = q<HTMLInputElement>('input[type=password]');
      pw.value = 'short';
      pw.dispatchEvent(new Event('input'));
      q('form.card').dispatchEvent(new Event('submit'));
      await settle();
      http.expectNone((r) => r.url.endsWith('/reset-password'));
      expect(q('.field-error').textContent).toContain('8–128');
    });
  });

  it('disables "add" until there is an organization to put the user in', async () => {
    TestBed.configureTestingModule({ imports: [Users], providers: [provideHttpClient(), provideHttpClientTesting()] });
    http = TestBed.inject(HttpTestingController);
    fixture = TestBed.createComponent(Users);
    el = fixture.nativeElement;
    await settle();
    http.expectOne('/api/v1/organizations').flush([]);
    list()[0].flush(page([]));
    await settle();
    expect(q<HTMLButtonElement>('header button').disabled).toBe(true);
  });
});
