import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import type { BookingPage, BookingSummary } from '../../api/types';
import { SessionService } from '../../core/session';
import { me, org, problem } from '../../core/testing';
import { Bookings } from './bookings';

const row = (over: Partial<BookingSummary> = {}): BookingSummary => ({
  id: '33333333-3333-3333-3333-333333333333',
  booking_no: '2026-1',
  status: 'pending_approval',
  version: 1,
  requester_name: 'สมชาย ใจดี',
  requester_organization_name: 'กองกลาง',
  purpose: 'ประชุมที่กรมฯ',
  start_at: '2026-12-14T17:30:00Z',
  end_at: '2026-12-15T03:00:00Z',
  passenger_count: 2,
  vehicle_plate: null,
  driver_name: null,
  allowed_actions: [],
  created_at: '2026-12-01T00:00:00Z',
  ...over,
});

const page = (items: BookingSummary[], over: Partial<BookingPage> = {}): BookingPage => ({
  items,
  page: 1,
  page_size: 20,
  total: items.length,
  status_counts: { pending_approval: items.length },
  ...over,
});

describe('Bookings', () => {
  let http: HttpTestingController;
  let fixture: ComponentFixture<Bookings>;
  let el: HTMLElement;

  const list = () => http.match((r) => r.url === '/api/v1/bookings');

  async function start(opts: { role?: Parameters<typeof me>[0]; url?: string } = {}) {
    TestBed.configureTestingModule({ imports: [Bookings], providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()] });
    http = TestBed.inject(HttpTestingController);
    if (opts.role) {
      const p = TestBed.inject(SessionService).login('e1', 'pw');
      http.expectOne('/api/v1/auth/login').flush(me(opts.role));
      await p;
    }
    if (opts.url) await TestBed.inject(Router).navigateByUrl(opts.url);
    fixture = TestBed.createComponent(Bookings);
    el = fixture.nativeElement;
    await settle();
  }

  afterEach(() => http.verify());

  /** The component awaits HttpClient promises; let those continuations run, then render. */
  const settle = async () => {
    await new Promise((r) => setTimeout(r));
    await fixture.whenStable();
  };

  const chip = (text: string) =>
    [...el.querySelectorAll<HTMLButtonElement>('.chips button')].find((b) => b.textContent?.includes(text))!;

  it('loads page 1 with no status filter and shows Bangkok time, Thai status, and a dash for no vehicle', async () => {
    await start();
    const [req] = list();
    expect(req.request.params.get('page')).toBe('1');
    expect(req.request.params.get('page_size')).toBe('20');
    expect(req.request.params.has('status')).toBe(false);
    req.flush(page([row()]));
    await settle();

    expect(el.querySelector('tbody')!.textContent).toContain('2026-1');
    expect(el.querySelector('.badge')!.textContent).toContain('รออนุมัติ');
    expect(el.querySelectorAll('tbody td')[3].textContent).toContain('00:30'); // 17:30Z = 00:30 Bangkok next day
    expect(el.querySelectorAll('tbody td')[5].textContent).toContain('—');
  });

  it('shows an empty message rather than an empty table', async () => {
    await start();
    list()[0].flush(page([], { total: 0, status_counts: {} }));
    await settle();
    expect(el.querySelector('table')).toBeNull();
    expect(el.textContent).toContain('ไม่มีใบจอง');
  });

  it('picking a status asks for it from page 1 and shows each status count', async () => {
    await start();
    list()[0].flush(page([row()], { status_counts: { pending_approval: 3, assigned: 1 } }));
    await settle();
    expect(chip('ทั้งหมด').textContent).toContain('4');
    expect(chip('รออนุมัติ').textContent).toContain('3');
    expect(chip('ยกเลิก').textContent).toContain('0');

    chip('จัดรถแล้ว').click();
    await settle();
    const [req] = list();
    expect(req.request.params.getAll('status')).toEqual(['assigned']);
    expect(req.request.params.get('page')).toBe('1');
    req.flush(page([]));
  });

  it('paging moves between pages and stops at both ends', async () => {
    await start();
    list()[0].flush(page([row()], { total: 45 })); // 3 pages
    await settle();
    const [prev, next] = [...el.querySelectorAll<HTMLButtonElement>('.pager button')];
    expect(prev.disabled).toBe(true);
    expect(el.querySelector('.pager')!.textContent).toContain('หน้า 1 / 3');

    next.click();
    await settle();
    let [req] = list();
    expect(req.request.params.get('page')).toBe('2');
    req.flush(page([row()], { page: 2, total: 45 }));
    await settle();

    next.click();
    await settle();
    [req] = list();
    expect(req.request.params.get('page')).toBe('3');
    req.flush(page([row()], { page: 3, total: 45 }));
    await settle();
    expect(next.disabled).toBe(true);
  });

  it('a slow answer to an older request never overwrites the newer one', async () => {
    await start();
    list()[0].flush(page([row({ booking_no: 'initial' })]));
    await settle();

    chip('รออนุมัติ').click();
    await settle();
    const [slow] = list();
    chip('จัดรถแล้ว').click();
    await settle();
    const [fast] = list();

    fast.flush(page([row({ booking_no: 'newer' })]));
    await settle();
    slow.flush(page([row({ booking_no: 'older' })]));
    await settle();

    expect(el.querySelector('tbody')!.textContent).toContain('newer');
    expect(el.querySelector('tbody')!.textContent).not.toContain('older');
  });

  it('shows the error from the server instead of failing silently', async () => {
    await start();
    list()[0].flush(problem(500, 'INTERNAL'), { status: 500, statusText: 'x' });
    await settle();
    expect(el.querySelector('[role=alert]')!.textContent).toContain('ระบบขัดข้อง');
  });

  describe('filters', () => {
    const ORG = '22222222-2222-2222-2222-222222222222';
    const type = (sel: string, v: string) => {
      const i = el.querySelector<HTMLInputElement | HTMLSelectElement>(sel)!;
      i.value = v;
      i.dispatchEvent(new Event(i instanceof HTMLSelectElement ? 'change' : 'input'));
    };
    const submit = async () => {
      el.querySelector('form.filters')!.dispatchEvent(new Event('submit'));
      await settle();
    };
    const load = async (over: Partial<BookingPage> = {}) => {
      list()[0].flush(page([row()], over));
      await settle();
    };

    it('search text and dates go to the API as q and a half-open UTC range, from page 1', async () => {
      await start();
      await load({ total: 45 });
      el.querySelectorAll<HTMLButtonElement>('.pager button')[1].click(); // go to page 2 first
      await settle();
      list()[0].flush(page([row()], { page: 2, total: 45 }));
      await settle();

      type('input[type=search]', '  สมชาย ');
      type('[formcontrolname=from]', '2026-12-15');
      type('[formcontrolname=to]', '2026-12-16');
      await submit();
      const [req] = list();
      expect(req.request.params.get('q')).toBe('สมชาย');
      expect(req.request.params.get('start_from')).toBe('2026-12-14T17:00:00.000Z');
      expect(req.request.params.get('start_to')).toBe('2026-12-16T17:00:00.000Z');
      expect(req.request.params.get('page')).toBe('1');
      req.flush(page([]));
    });

    it('keeps the chosen status while other filters change, and the filters while the status changes', async () => {
      await start();
      await load();
      chip('จัดรถแล้ว').click();
      await settle();
      list()[0].flush(page([row()]));
      await settle();
      type('input[type=search]', 'x');
      await submit();
      let [req] = list();
      expect(req.request.params.getAll('status')).toEqual(['assigned']);
      expect(req.request.params.get('q')).toBe('x');
      req.flush(page([row()]));
      await settle();
      chip('เสร็จสิ้น').click();
      await settle();
      [req] = list();
      expect(req.request.params.get('q')).toBe('x');
      expect(req.request.params.getAll('status')).toEqual(['completed']);
      req.flush(page([]));
    });

    it('picking a status from a later page goes back to page 1', async () => {
      await start({ url: '/?page=3' });
      list()[0].flush(page([row()], { page: 3, total: 90 }));
      await settle();
      chip('จัดรถแล้ว').click();
      await settle();
      const [req] = list();
      expect(req.request.params.get('page')).toBe('1');
      req.flush(page([]));
    });

    it('an end date before the start date is explained and nothing is requested', async () => {
      await start();
      await load();
      type('[formcontrolname=from]', '2026-12-16');
      type('[formcontrolname=to]', '2026-12-15');
      await submit();
      http.expectNone((r) => r.url === '/api/v1/bookings');
      expect(el.querySelector('[role=alert]')!.textContent).toContain('ไม่ก่อน');
      // fixing it clears the message and searches
      type('[formcontrolname=to]', '2026-12-16');
      await submit();
      expect(el.querySelector('[role=alert]')).toBeNull();
      list()[0].flush(page([]));
    });

    it('sorting applies at once', async () => {
      await start();
      await load();
      type('[formcontrolname=sort]', 'start_asc');
      await settle();
      const [req] = list();
      expect(req.request.params.get('sort')).toBe('start_asc');
      req.flush(page([]));
    });

    it('"clear" drops the filters but keeps the status and the sort, and only shows when something is filtered', async () => {
      await start();
      await load();
      expect(el.querySelector('.filter-actions .link')).toBeNull();
      chip('จัดรถแล้ว').click();
      await settle();
      list()[0].flush(page([row()]));
      await settle();
      expect(el.querySelector('.filter-actions .link')).toBeNull(); // a status alone is not a "filter" here
      type('input[type=search]', 'x');
      type('[formcontrolname=sort]', 'newest');
      await settle();
      list()[0].flush(page([row()]));
      await submit();
      list()[0].flush(page([row()]));
      await settle();

      el.querySelector<HTMLButtonElement>('.filter-actions .link')!.click();
      await settle();
      const [req] = list();
      expect(req.request.params.has('q')).toBe(false);
      expect(req.request.params.getAll('status')).toEqual(['assigned']);
      expect(req.request.params.get('sort')).toBe('newest');
      expect(el.querySelector<HTMLInputElement>('input[type=search]')!.value).toBe('');
      req.flush(page([]));
    });

    it('an empty result under a filter says so, differently from having no bookings at all', async () => {
      await start();
      await load();
      type('input[type=search]', 'zzz');
      await submit();
      list()[0].flush(page([], { total: 0, status_counts: {} }));
      await settle();
      expect(el.textContent).toContain('ไม่พบใบจองตามตัวกรองนี้');
    });

    describe('organisation filter', () => {
      it('is offered to an admin with the list of organisations, and sent as organization_id', async () => {
        await start({ role: 'admin' });
        http.expectOne('/api/v1/organizations').flush([org(), org({ id: 'o2', name: 'ฝ่ายบริหาร' })]);
        await settle();
        await load();
        const sel = el.querySelector<HTMLSelectElement>('[formcontrolname=org]')!;
        expect([...sel.options].map((o) => o.textContent!.trim())).toEqual(['ทั้งหมด', 'กองกลาง', 'ฝ่ายบริหาร']);
        type('[formcontrolname=org]', ORG);
        await settle();
        const [req] = list();
        expect(req.request.params.get('organization_id')).toBe(ORG);
        req.flush(page([]));
      });

      it('is offered to an approver', async () => {
        await start({ role: 'approver' });
        http.expectOne('/api/v1/organizations').flush([org()]);
        await settle();
        await load();
        expect(el.querySelector('[formcontrolname=org]')).not.toBeNull();
      });

      it('is not offered to a plain user (and the organisations are not even fetched)', async () => {
        await start({ role: 'user' });
        http.expectNone('/api/v1/organizations');
        await load();
        expect(el.querySelector('[formcontrolname=org]')).toBeNull();
      });

      it('the list still works when the organisations cannot be loaded', async () => {
        await start({ role: 'admin' });
        http.expectOne('/api/v1/organizations').flush(problem(500, 'INTERNAL'), { status: 500, statusText: 'x' });
        await settle();
        await load();
        expect(el.querySelector('tbody')).not.toBeNull();
        expect(el.querySelector('[role=alert]')).toBeNull();
      });
    });

    describe('the URL', () => {
      it('starts from the query string: filters are applied and the form shows them', async () => {
        await start({ url: `/?q=%E0%B8%AA%E0%B8%A1&status=approved&from=2026-12-01&sort=newest&page=2` });
        const [req] = list();
        expect(req.request.params.get('q')).toBe('สม');
        expect(req.request.params.getAll('status')).toEqual(['approved']);
        expect(req.request.params.get('start_from')).toBe('2026-11-30T17:00:00.000Z');
        expect(req.request.params.get('sort')).toBe('newest');
        expect(req.request.params.get('page')).toBe('2');
        req.flush(page([row()], { page: 2, total: 45 }));
        await settle();
        expect(el.querySelector<HTMLInputElement>('input[type=search]')!.value).toBe('สม');
        expect(el.querySelector<HTMLInputElement>('[formcontrolname=from]')!.value).toBe('2026-12-01');
        expect(chip('อนุมัติแล้ว').classList.contains('on')).toBe(true);
      });

      it('ignores a mangled query string instead of sending it to the API', async () => {
        await start({ url: '/?status=bogus&organization_id=x&from=nope&page=-3&sort=random' });
        const [req] = list();
        expect(req.request.params.has('status')).toBe(false);
        expect(req.request.params.has('organization_id')).toBe(false);
        expect(req.request.params.has('start_from')).toBe(false);
        expect(req.request.params.get('page')).toBe('1');
        expect(req.request.params.get('sort')).toBe('priority');
        req.flush(page([]));
      });

      it('follows the filters, and goes back to a plain URL when they are cleared', async () => {
        await start();
        await load();
        const router = TestBed.inject(Router);
        expect(router.url).toBe('/');
        type('input[type=search]', 'สม');
        await submit();
        list()[0].flush(page([row()]));
        await settle();
        expect(router.url).toContain('q=');
        chip('จัดรถแล้ว').click();
        await settle();
        list()[0].flush(page([row()]));
        await settle();
        expect(router.url).toContain('status=assigned');

        el.querySelector<HTMLButtonElement>('.filter-actions .link')!.click();
        await settle();
        list()[0].flush(page([row()]));
        await settle();
        expect(router.url).toBe('/?status=assigned');
        chip('ทั้งหมด').click();
        await settle();
        list()[0].flush(page([row()]));
        await settle();
        expect(router.url).toBe('/');
      });
    });
  });
});
