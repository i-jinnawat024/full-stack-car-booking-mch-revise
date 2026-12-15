import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { provideHttpClient } from '@angular/common/http';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router, type ActivatedRouteSnapshot, type CanActivateFn, type RouterStateSnapshot, UrlTree } from '@angular/router';
import { authGuard, guestGuard, roleGuard, signedInGuard } from './guards';
import { SessionService } from './session';
import { me, problem } from './testing';

describe('guards', () => {
  let http: HttpTestingController;
  let router: Router;

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideRouter([]), provideHttpClient(), provideHttpClientTesting()] });
    http = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
  });
  afterEach(() => http.verify());

  const run = (guard: CanActivateFn, url = '/bookings') =>
    TestBed.runInInjectionContext(() =>
      guard({} as ActivatedRouteSnapshot, { url } as RouterStateSnapshot),
    ) as Promise<boolean | UrlTree> | boolean | UrlTree;

  const asText = (r: boolean | UrlTree) => (r instanceof UrlTree ? router.serializeUrl(r) : r);

  /** Waits for the guard's /auth/me call (made after at least one microtask) and answers it. */
  async function answerMe(result: Promise<unknown> | unknown, respond: (r: ReturnType<HttpTestingController['expectOne']>) => void) {
    await Promise.resolve();
    respond(http.expectOne('/api/v1/auth/me'));
    return result;
  }

  it('authGuard asks the server once, and an anonymous visitor goes to /login with returnUrl', async () => {
    const out = await answerMe(run(authGuard, '/bookings?page=2'), (r) =>
      r.flush(problem(401, 'UNAUTHENTICATED'), { status: 401, statusText: 'x' }),
    );
    expect(asText(out as UrlTree)).toBe('/login?returnUrl=%2Fbookings%3Fpage%3D2');
  });

  it('authGuard lets a signed-in user through without another request', async () => {
    const s = TestBed.inject(SessionService);
    const p = s.login('e1', 'pw');
    http.expectOne('/api/v1/auth/login').flush(me('user'));
    await p;
    expect(await run(authGuard)).toBe(true);
  });

  it('authGuard sends a user who must change their password to /change-password', async () => {
    const s = TestBed.inject(SessionService);
    const p = s.login('e1', 'pw');
    http.expectOne('/api/v1/auth/login').flush(me('user', { must_change_password: true }));
    await p;
    expect(asText((await run(authGuard)) as UrlTree)).toBe('/change-password');
  });

  it('signedInGuard admits a user who must change their password, but not an anonymous one', async () => {
    const out = await answerMe(run(signedInGuard), (r) => r.flush(problem(401, 'UNAUTHENTICATED'), { status: 401, statusText: 'x' }));
    expect(asText(out as UrlTree)).toBe('/login');

    const s = TestBed.inject(SessionService);
    const p = s.login('e1', 'pw');
    http.expectOne('/api/v1/auth/login').flush(me('user', { must_change_password: true }));
    await p;
    expect(await run(signedInGuard)).toBe(true);
  });

  it('guestGuard admits an anonymous visitor and bounces a signed-in user home', async () => {
    const anon = await answerMe(run(guestGuard), (r) => r.flush(problem(401, 'UNAUTHENTICATED'), { status: 401, statusText: 'x' }));
    expect(anon).toBe(true);

    const s = TestBed.inject(SessionService);
    const p = s.login('e1', 'pw');
    http.expectOne('/api/v1/auth/login').flush(me('user'));
    await p;
    expect(asText((await run(guestGuard)) as UrlTree)).toBe('/');
  });

  it('a failing /auth/me is not treated as "signed out": the error surfaces', async () => {
    const result = run(authGuard);
    await Promise.resolve();
    http.expectOne('/api/v1/auth/me').flush(problem(500, 'INTERNAL'), { status: 500, statusText: 'x' });
    await expect(result).rejects.toMatchObject({ code: 'INTERNAL' });
  });

  it('roleGuard allows listed roles only', async () => {
    const s = TestBed.inject(SessionService);
    const p = s.login('e1', 'pw');
    http.expectOne('/api/v1/auth/login').flush(me('approver'));
    await p;
    expect(await run(roleGuard('approver', 'admin'))).toBe(true);
    expect(asText((await run(roleGuard('admin'))) as UrlTree)).toBe('/');
  });
});
