import { HttpErrorResponse } from '@angular/common/http';
import { ApiError, toApiError } from './api-error';

const http = (status: number, error: unknown) => new HttpErrorResponse({ status, error });

describe('toApiError', () => {
  it('reads an RFC 9457 problem and keeps field errors', () => {
    const err = toApiError(
      http(400, {
        title: 'Bad request',
        status: 400,
        code: 'VALIDATION_FAILED',
        errors: [{ field: 'new_password', message: 'too short' }],
      }),
    );
    expect(err).toBeInstanceOf(ApiError);
    expect(err.status).toBe(400);
    expect(err.code).toBe('VALIDATION_FAILED');
    expect(err.fieldMessage('new_password')).toBe('too short');
    expect(err.fieldMessage('other')).toBeUndefined();
  });

  it('prefers the fixed Thai text for known business rules over the server\'s English title', () => {
    const err = toApiError(http(422, { title: 'Booked too close to the start time', status: 422, code: 'BOOKING_TOO_SOON' }));
    expect(err.message).toBe('จองล่วงหน้าไม่ถึงขั้นต่ำที่กำหนด');
  });

  it('keeps the conflicts the server lists for a double booking', () => {
    const conflict = {
      resource: 'vehicle',
      booking_id: 'x',
      booking_no: '2026-1',
      start_at: '2026-12-20T02:00:00Z',
      end_at: '2026-12-20T09:00:00Z',
    };
    const err = toApiError(http(409, { title: 't', status: 409, code: 'RESOURCE_CONFLICT', conflicts: [conflict] }));
    expect(err.conflicts).toEqual([conflict]);
  });

  it('for a code it has no text for, uses the server detail, then the title', () => {
    expect(toApiError(http(418, { title: 'Teapot', status: 418, code: 'FUTURE_CODE', detail: 'ชงชาไม่ได้' })).message).toBe('ชงชาไม่ได้');
    expect(toApiError(http(418, { title: 'Teapot', status: 418, code: 'FUTURE_CODE' })).message).toBe('Teapot');
  });

  it('treats status 0 as a network failure', () => {
    const err = toApiError(new HttpErrorResponse({ status: 0, error: new ProgressEvent('error') }));
    expect(err.code).toBe('NETWORK');
  });

  it('does not trust a body that is not a problem document', () => {
    expect(toApiError(http(502, '<html>bad gateway</html>')).code).toBe('UNKNOWN');
    expect(toApiError(http(500, { code: 42, status: 'x' })).code).toBe('UNKNOWN');
    expect(toApiError(http(500, null)).code).toBe('UNKNOWN');
  });

  it('passes an ApiError through unchanged and wraps anything else', () => {
    const e = new ApiError(403, 'FORBIDDEN', 'x');
    expect(toApiError(e)).toBe(e);
    expect(toApiError(new Error('boom')).code).toBe('UNKNOWN');
  });
});
