import { HttpErrorResponse, type HttpInterceptorFn } from '@angular/common/http';
import { inject } from '@angular/core';
import { Router } from '@angular/router';
import { catchError, throwError } from 'rxjs';
import { API_BASE } from '../api/types';
import { toApiError } from './api-error';
import { SessionService } from './session';

const SAFE_METHODS = new Set(['GET', 'HEAD', 'OPTIONS']);

/**
 * For calls to our own API only:
 *  - adds `X-CSRF-Token` to every request that changes something,
 *  - turns failures into `ApiError`,
 *  - sends the user to /login when the session is gone and to /change-password when the server demands it.
 * The session cookie is same-origin, so the browser attaches it without `withCredentials`.
 */
export const apiInterceptor: HttpInterceptorFn = (req, next) => {
  if (!req.url.startsWith(`${API_BASE}/`)) return next(req);

  const session = inject(SessionService);
  const router = inject(Router);

  const token = session.csrfToken();
  const outgoing =
    token !== null && !SAFE_METHODS.has(req.method) ? req.clone({ setHeaders: { 'X-CSRF-Token': token } }) : req;

  return next(outgoing).pipe(
    catchError((e: unknown) => {
      if (!(e instanceof HttpErrorResponse)) return throwError(() => toApiError(e));
      const err = toApiError(e);
      // A failed login is also a 401 and the form shows that itself; a 401 on logout just means the
      // session was already gone and the caller navigates. Everything else means "signed out".
      const ownsItsRedirect = req.url === `${API_BASE}/auth/login` || req.url === `${API_BASE}/auth/logout`;
      if (err.code === 'UNAUTHENTICATED' && !ownsItsRedirect && session.state() === 'authenticated') {
        session.clear();
        void router.navigate(['/login'], { queryParams: { returnUrl: router.url } });
      } else if (err.code === 'PASSWORD_CHANGE_REQUIRED') {
        void router.navigate(['/change-password']);
      }
      return throwError(() => err);
    }),
  );
};
