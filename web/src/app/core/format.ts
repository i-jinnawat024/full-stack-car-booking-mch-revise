import { Pipe, type PipeTransform } from '@angular/core';
import type { BookingStatus, Role } from '../api/types';
import { bangkokToday } from './calendar';

const BANGKOK = 'Asia/Bangkok';

const dateTime = new Intl.DateTimeFormat('th-TH', {
  timeZone: BANGKOK,
  day: 'numeric',
  month: 'short',
  year: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
  hour12: false,
});

/** The API speaks UTC; people read Bangkok time (ADR-0003). `DatePipe` cannot take an IANA zone, so use Intl. */
@Pipe({ name: 'bangkokTime' })
export class BangkokTimePipe implements PipeTransform {
  transform(value: string | null | undefined): string {
    if (!value) return '';
    const d = new Date(value);
    return Number.isNaN(d.getTime()) ? '' : dateTime.format(d);
  }
}

export const STATUS_LABEL: Record<BookingStatus, string> = {
  pending_approval: 'รออนุมัติ',
  approved: 'อนุมัติแล้ว รอจัดรถ',
  fleet_rejected: 'ผู้จัดรถส่งกลับ',
  assigned: 'จัดรถแล้ว',
  completed: 'เสร็จสิ้น',
  rejected: 'ไม่อนุมัติ',
  cancelled: 'ยกเลิก',
};

export const STATUS_ORDER: readonly BookingStatus[] = [
  'pending_approval',
  'approved',
  'fleet_rejected',
  'assigned',
  'completed',
  'rejected',
  'cancelled',
];

export const ROLE_LABEL: Record<Role, string> = {
  user: 'พนักงาน',
  approver: 'ผู้อนุมัติ',
  admin: 'ผู้จัดรถ',
  driver: 'พนักงานขับรถ',
};

export const ACTION_LABEL = {
  edit: 'แก้ไข',
  approve: 'อนุมัติ',
  reject: 'ไม่อนุมัติ',
  fleet_reject: 'ส่งกลับให้แก้ไข',
  resubmit: 'ยื่นใหม่',
  assign: 'จัดรถ',
  cancel: 'ยกเลิกใบจอง',
  complete: 'บันทึกเลขไมล์ / ปิดงาน',
} as const satisfies Record<import('../api/types').BookingAction, string>;

export const EVENT_LABEL = {
  submitted: 'ยื่นใบจอง',
  edited: 'แก้ไขใบจอง',
  approved: 'อนุมัติ',
  rejected: 'ไม่อนุมัติ / ถอนการอนุมัติ',
  fleet_rejected: 'ผู้จัดรถส่งกลับ',
  resubmitted: 'ยื่นใหม่',
  assigned: 'จัดรถ',
  reassigned: 'เปลี่ยนการจัดรถ',
  cancelled: 'ยกเลิก',
  completed: 'ปิดงาน',
} as const satisfies Record<import('../api/types').BookingEventType, string>;

export const REASON_LABEL = {
  UNAVAILABLE: 'ไม่พร้อมใช้งาน',
  SEATS_TOO_FEW: 'ที่นั่งไม่พอ',
  TIME_CONFLICT: 'ชนเวลากับใบอื่น',
} as const;

const tripDay = new Intl.DateTimeFormat('th-TH', { timeZone: BANGKOK, weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' });
const tripClock = new Intl.DateTimeFormat('en-GB', { timeZone: BANGKOK, hour: '2-digit', minute: '2-digit' });

/** When a trip runs, without repeating the date when it starts and ends on the same Bangkok day. */
export function tripTime(startAt: string, endAt: string): string {
  const [start, end] = [new Date(startAt), new Date(endAt)];
  const [startDay, endDay] = [tripDay.format(start), tripDay.format(end)];
  return startDay === endDay
    ? `${startDay} เวลา ${tripClock.format(start)}–${tripClock.format(end)}\u00a0น.`
    : `${startDay} ${tripClock.format(start)}\u00a0น. ถึง ${endDay} ${tripClock.format(end)}\u00a0น.`;
}

/** How far off a trip is, counted in Bangkok calendar days. */
export function tripCountdown(startAt: string, now: Date = new Date()): string {
  const days = Math.round((Date.parse(bangkokToday(new Date(startAt))) - Date.parse(bangkokToday(now))) / 86_400_000);
  if (Date.parse(startAt) <= now.getTime()) return 'เริ่มเดินทางแล้ว';
  return days === 0 ? 'วันนี้' : days === 1 ? 'พรุ่งนี้' : `อีก ${days} วัน`;
}
