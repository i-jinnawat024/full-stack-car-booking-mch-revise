import { inject } from '@angular/core';
import { Router, type CanActivateFn, type UrlTree } from '@angular/router';
import type { Role } from '../api/types';
import { SessionService } from './session';

async function ensureKnown(session: SessionService): Promise<void> {
  if (session.state() === 'unknown') await session.restore();
}

// Guards run in an injection context only until their first `await`: inject everything up front.

/** Signed in, and not stuck on a forced password change. */
export const authGuard: CanActivateFn = async (_route, state): Promise<boolean | UrlTree> => {
  const session = inject(SessionService);
  const router = inject(Router);
  await ensureKnown(session);
  if (session.state() !== 'authenticated') {
    return router.createUrlTree(['/login'], { queryParams: { returnUrl: state.url } });
  }
  return session.mustChangePassword() ? router.createUrlTree(['/change-password']) : true;
};

/** Signed in; used for the one page a user with a forced password change may reach. */
export const signedInGuard: CanActivateFn = async (): Promise<boolean | UrlTree> => {
  const session = inject(SessionService);
  const router = inject(Router); // inject() only works before the first `await`
  await ensureKnown(session);
  return session.state() === 'authenticated' ? true : router.createUrlTree(['/login']);
};

/** Login page: someone already signed in has nothing to do there. */
export const guestGuard: CanActivateFn = async (): Promise<boolean | UrlTree> => {
  const session = inject(SessionService);
  const router = inject(Router);
  await ensureKnown(session);
  return session.state() === 'authenticated' ? router.createUrlTree(['/']) : true;
};

/** Convenience for the menu and routes only. The server enforces roles; this just avoids dead links. */
export function roleGuard(...roles: Role[]): CanActivateFn {
  return () => (inject(SessionService).hasRole(...roles) ? true : inject(Router).createUrlTree(['/']));
}
