import { HttpErrorResponse } from '@angular/common/http';
import type { ErrorCode, FieldError, Problem, ResourceConflict } from '../api/types';

/** Codes the browser can produce that the API never sends. */
export type ClientErrorCode = 'NETWORK' | 'UNKNOWN';

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: ErrorCode | ClientErrorCode,
    message: string,
    readonly fieldErrors: readonly FieldError[] = [],
    readonly conflicts: readonly ResourceConflict[] = [],
  ) {
    super(message);
    this.name = 'ApiError';
  }

  /** Message for the first error on `field`, if the server named one. */
  fieldMessage(field: string): string | undefined {
    return this.fieldErrors.find((e) => e.field === field)?.message;
  }
}

/** Thai text for the codes a user can actually act on. Anything else falls back to the server's title. */
const MESSAGES: Partial<Record<ErrorCode | ClientErrorCode, string>> = {
  UNAUTHENTICATED: 'รหัสพนักงานหรือรหัสผ่านไม่ถูกต้อง หรือเซสชันหมดอายุ',
  FORBIDDEN: 'คุณไม่มีสิทธิ์ทำรายการนี้',
  CSRF_INVALID: 'เซสชันไม่ตรงกัน กรุณารีเฟรชหน้าแล้วลองใหม่',
  PASSWORD_CHANGE_REQUIRED: 'ต้องเปลี่ยนรหัสผ่านก่อนใช้งาน',
  NOT_FOUND: 'ไม่พบข้อมูลที่ต้องการ',
  VALIDATION_FAILED: 'ข้อมูลไม่ถูกต้อง กรุณาตรวจสอบอีกครั้ง',
  VERSION_CONFLICT: 'ใบจองถูกแก้ไขโดยผู้อื่นไปแล้ว โหลดข้อมูลล่าสุดให้แล้ว กรุณาตรวจสอบและลองใหม่',
  ILLEGAL_TRANSITION: 'ทำรายการนี้ไม่ได้ในสถานะปัจจุบันของใบจอง',
  BOOKING_TOO_SOON: 'จองล่วงหน้าไม่ถึงขั้นต่ำที่กำหนด',
  START_IN_PAST: 'เวลาเริ่มต้องไม่อยู่ในอดีต',
  SEATS_EXCEEDED: 'จำนวนผู้โดยสารมากกว่าที่นั่งของรถ',
  VEHICLE_UNAVAILABLE: 'รถคันนี้ไม่พร้อมใช้งาน',
  SELF_APPROVAL: 'ไม่สามารถอนุมัติหรือไม่อนุมัติใบจองของตัวเองได้',
  SELF_LOCKOUT: 'ปิดการใช้งานหรือลดสิทธิ์บัญชีของตัวเองไม่ได้',
  KM_START_REASON_REQUIRED: 'เลขไมล์เริ่มต่างจากเลขไมล์ล่าสุดของรถ ต้องระบุเหตุผล',
  RESOURCE_CONFLICT: 'รถหรือคนขับถูกจองในช่วงเวลานี้แล้ว',
  DUPLICATE: 'ค่านี้ถูกใช้แล้ว',
  IN_USE: 'ยังมีการใช้งานอยู่ ลบไม่ได้',
  RATE_LIMITED: 'พยายามบ่อยเกินไป กรุณารอสักครู่แล้วลองใหม่',
  INTERNAL: 'ระบบขัดข้อง กรุณาลองใหม่ภายหลัง',
  NETWORK: 'เชื่อมต่อเซิร์ฟเวอร์ไม่ได้ กรุณาตรวจสอบการเชื่อมต่อ',
  UNKNOWN: 'เกิดข้อผิดพลาดที่ไม่คาดคิด',
};

function isProblem(body: unknown): body is Problem {
  if (typeof body !== 'object' || body === null) return false;
  const b = body as Record<string, unknown>;
  return typeof b['code'] === 'string' && typeof b['status'] === 'number';
}

/** Turns anything HttpClient can throw into an ApiError. */
export function toApiError(err: unknown): ApiError {
  if (err instanceof ApiError) return err;
  if (err instanceof HttpErrorResponse) {
    if (err.status === 0) return new ApiError(0, 'NETWORK', MESSAGES['NETWORK']!);
    if (isProblem(err.error)) {
      const p = err.error;
      // The server's `detail` is written for people (business-rule violations); prefer it when the
      // code has no fixed message here.
      const text = MESSAGES[p.code] ?? p.detail ?? p.title;
      return new ApiError(err.status, p.code, text, p.errors ?? [], p.conflicts ?? []);
    }
    return new ApiError(err.status, 'UNKNOWN', MESSAGES['UNKNOWN']!);
  }
  return new ApiError(0, 'UNKNOWN', MESSAGES['UNKNOWN']!);
}
