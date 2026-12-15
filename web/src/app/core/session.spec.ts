import { HttpClient, provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import { apiInterceptor } from './api.interceptor';
import { ApiError } from './api-error';
import { SessionService } from './session';
import { me, problem } from './testing';

describe('SessionService + apiInterceptor', () => {
  let session: SessionService;
  let http: HttpTestingController;
  let router: Router;

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideHttpClient(withInterceptors([apiInterceptor])),
        provideHttpClientTesting(),
      ],
    });
    session = TestBed.inject(SessionService);
    http = TestBed.inject(HttpTestingController);
    router = TestBed.inject(Router);
  });

  afterEach(() => http.verify());

  async function signIn(role: Parameters<typeof me>[0] = 'user') {
    const p = session.login('e1', 'pw');
    http.expectOne('/api/v1/auth/login').flush(me(role));
    await p;
  }

  it('starts unknown and becomes authenticated after login', async () => {
    expect(session.state()).toBe('unknown');
    const p = session.login('e1', 'pw');
    const req = http.expectOne('/api/v1/auth/login');
    expect(req.request.body).toEqual({ employee_id: 'e1', password: 'pw' });
    req.flush(me('admin'));
    await p;
    expect(session.state()).toBe('authenticated');
    expect(session.hasRole('admin')).toBe(true);
    expect(session.hasRole('user', 'driver')).toBe(false);
    expect(session.csrfToken()).toBe('csrf-1');
  });

  it('a wrong password stays anonymous-or-unknown, shows the server message, and does not redirect', async () => {
    const navigate = vi.spyOn(router, 'navigate');
    const p = session.login('e1', 'bad');
    http.expectOne('/api/v1/auth/login').flush(problem(401, 'UNAUTHENTICATED'), { status: 401, statusText: 'x' });
    await expect(p).rejects.toMatchObject({ code: 'UNAUTHENTICATED', status: 401 });
    expect(session.state()).toBe('unknown');
    expect(navigate).not.toHaveBeenCalled();
  });

  it('restore(): 401 means nobody is signed in, not an error', async () => {
    const p = session.restore();
    http.expectOne('/api/v1/auth/me').flush(problem(401, 'UNAUTHENTICATED'), { status: 401, statusText: 'x' });
    await p;
    expect(session.state()).toBe('anonymous');
    expect(session.user()).toBeNull();
  });

  it('restore(): any other failure is surfaced and does not claim anonymous', async () => {
    const p = session.restore();
    http.expectOne('/api/v1/auth/me').flush(problem(500, 'INTERNAL'), { status: 500, statusText: 'x' });
    await expect(p).rejects.toBeInstanceOf(ApiError);
    expect(session.state()).toBe('unknown');
  });

  it('sends the CSRF token on changes but not on reads', async () => {
    await signIn();

    const read = firstValueFrom(TestBed.inject(HttpClient).get('/api/v1/bookings'));
    const get = http.expectOne('/api/v1/bookings');
    expect(get.request.headers.has('X-CSRF-Token')).toBe(false);
    get.flush({});
    await read;

    const write = firstValueFrom(TestBed.inject(HttpClient).post('/api/v1/bookings', {}));
    const post = http.expectOne('/api/v1/bookings');
    expect(post.request.headers.get('X-CSRF-Token')).toBe('csrf-1');
    post.flush({});
    await write;
  });

  it('never sends the token to anything that is not our API', async () => {
    await signIn();
    const p = firstValueFrom(TestBed.inject(HttpClient).post('https://elsewhere.example/api/v1/x', {}));
    const req = http.expectOne('https://elsewhere.example/api/v1/x');
    expect(req.request.headers.has('X-CSRF-Token')).toBe(false);
    req.flush({});
    await p;
  });

  it('a 401 on a later call clears the user and sends them to /login, remembering where they were', async () => {
    await signIn();
    const navigate = vi.spyOn(router, 'navigate').mockResolvedValue(true);
    const p = firstValueFrom(TestBed.inject(HttpClient).get('/api/v1/bookings'));
    http.expectOne('/api/v1/bookings').flush(problem(401, 'UNAUTHENTICATED'), { status: 401, statusText: 'x' });
    await expect(p).rejects.toMatchObject({ code: 'UNAUTHENTICATED' });
    expect(session.state()).toBe('anonymous');
    expect(navigate).toHaveBeenCalledWith(['/login'], { queryParams: { returnUrl: router.url } });
  });

  it('PASSWORD_CHANGE_REQUIRED sends the user to /change-password and keeps the session', async () => {
    await signIn();
    const navigate = vi.spyOn(router, 'navigate').mockResolvedValue(true);
    const p = firstValueFrom(TestBed.inject(HttpClient).get('/api/v1/bookings'));
    http.expectOne('/api/v1/bookings').flush(problem(403, 'PASSWORD_CHANGE_REQUIRED'), { status: 403, statusText: 'x' });
    await expect(p).rejects.toMatchObject({ code: 'PASSWORD_CHANGE_REQUIRED' });
    expect(navigate).toHaveBeenCalledWith(['/change-password']);
    expect(session.state()).toBe('authenticated');
  });

  it('logout clears locally even when the session was already gone (401), without its own redirect', async () => {
    await signIn();
    const navigate = vi.spyOn(router, 'navigate');
    const p = session.logout();
    http.expectOne('/api/v1/auth/logout').flush(problem(401, 'UNAUTHENTICATED'), { status: 401, statusText: 'x' });
    await p;
    expect(session.state()).toBe('anonymous');
    expect(navigate).not.toHaveBeenCalled();
  });

  it('logout clears locally and then reports a real failure', async () => {
    await signIn();
    const p = session.logout();
    http.expectOne('/api/v1/auth/logout').flush(problem(500, 'INTERNAL'), { status: 500, statusText: 'x' });
    await expect(p).rejects.toMatchObject({ code: 'INTERNAL' });
    expect(session.state()).toBe('anonymous');
  });

  it('changePassword posts the right body then refreshes the user', async () => {
    const p = session.login('e1', 'pw');
    http.expectOne('/api/v1/auth/login').flush(me('user', { must_change_password: true }));
    await p;
    expect(session.mustChangePassword()).toBe(true);

    const c = session.changePassword('old-pass', 'new-password');
    const req = http.expectOne('/api/v1/auth/change-password');
    expect(req.request.body).toEqual({ current_password: 'old-pass', new_password: 'new-password' });
    expect(req.request.headers.get('X-CSRF-Token')).toBe('csrf-1');
    req.flush(null, { status: 204, statusText: 'No Content' });
    await Promise.resolve();
    await Promise.resolve();
    http.expectOne('/api/v1/auth/me').flush(me('user'));
    await c;
    expect(session.mustChangePassword()).toBe(false);
  });
});
