import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import type { Role } from '../../api/types';
import { routes } from '../../app.routes';
import { SessionService } from '../../core/session';
import { me } from '../../core/testing';

describe('Shell', () => {
  let el: HTMLElement;
  let harness: RouterTestingHarness;

  /** Signs in and opens the bare address through the app's real routes. */
  async function openApp(role: Role) {
    TestBed.configureTestingModule({ providers: [provideRouter(routes), provideHttpClient(), provideHttpClientTesting()] });
    const http = TestBed.inject(HttpTestingController);
    const signedIn = TestBed.inject(SessionService).login('e1', 'pw');
    http.expectOne('/api/v1/auth/login').flush(me(role));
    await signedIn;
    harness = await RouterTestingHarness.create('/');
    el = harness.routeNativeElement!;
  }

  const links = (within: string) => [...el.querySelectorAll(`${within} a`)].map((a) => a.getAttribute('href'));

  it.each(['user', 'approver', 'driver'] as const)('%s starts on the home page, without admin links', async (role) => {
    await openApp(role);
    expect(TestBed.inject(Router).url).toBe('/home');
    expect(links('#menu nav')).toEqual(['/home', '/bookings', '/calendar']);
    expect(links('.tabs')).toEqual(['/home', '/bookings', '/calendar']);
  });

  it('an admin also gets the settings pages, but only the daily ones in the phone tabs', async () => {
    await openApp('admin');
    expect(TestBed.inject(Router).url).toBe('/home');
    expect(links('#menu nav')).toEqual(['/home', '/bookings', '/vehicles', '/users', '/organizations', '/settings']);
    expect(links('.tabs')).toEqual(['/home', '/bookings']);
    expect(el.querySelector('#menu a.active')?.getAttribute('href')).toBe('/home');
  });

  it('the phone menu opens from its tab, and closes on choosing a page or pressing Escape', async () => {
    await openApp('user');
    const toggle = el.querySelector<HTMLButtonElement>('.tabs button')!;
    const isOpen = () => [el.querySelector('#menu')!.classList.contains('open'), toggle.getAttribute('aria-expanded')];
    expect(isOpen()).toEqual([false, 'false']);

    toggle.click();
    await harness.fixture.whenStable();
    expect(isOpen()).toEqual([true, 'true']);
    el.querySelector<HTMLElement>('#menu a[href="/calendar"]')!.click();
    await harness.fixture.whenStable();
    expect(isOpen()).toEqual([false, 'false']);

    toggle.click();
    await harness.fixture.whenStable();
    toggle.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await harness.fixture.whenStable();
    expect(isOpen()).toEqual([false, 'false']);
  });
});
