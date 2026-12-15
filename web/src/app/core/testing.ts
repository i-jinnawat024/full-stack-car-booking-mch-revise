import type { Me, Role } from '../api/types';

export function me(role: Role = 'user', over: Partial<Me['user']> = {}): Me {
  return {
    csrf_token: 'csrf-1',
    user: {
      id: '11111111-1111-1111-1111-111111111111',
      employee_id: 'e1',
      first_name: 'สมชาย',
      last_name: 'ใจดี',
      organization: { id: '22222222-2222-2222-2222-222222222222', name: 'กองกลาง', short_name: 'กก.' },
      role,
      mobile_number: '0812345678',
      email: null,
      is_active: true,
      must_change_password: false,
      created_at: '2026-01-01T00:00:00Z',
      ...over,
    },
  };
}

export const problem = (status: number, code: string, extra: Record<string, unknown> = {}) => ({
  title: code,
  status,
  code,
  ...extra,
});

import type { BookingDetail } from '../api/types';

export function booking(over: Partial<BookingDetail> = {}): BookingDetail {
  return {
    id: '44444444-4444-4444-4444-444444444444',
    booking_no: '2026-7',
    status: 'pending_approval',
    version: 3,
    requester: {
      id: '11111111-1111-1111-1111-111111111111',
      name: 'สมชาย ใจดี',
      organization_id: '22222222-2222-2222-2222-222222222222',
      organization_name: 'กองกลาง',
      mobile: '0812345678',
    },
    purpose: 'ประชุมที่กรมฯ',
    origin: 'สำนักงาน',
    destination: 'กรมฯ',
    start_at: '2026-12-20T02:30:00Z', // 09:30 Bangkok
    end_at: '2026-12-20T09:00:00Z', // 16:00 Bangkok
    passengers: ['สมชาย ใจดี', 'สมหญิง'],
    passenger_count: 2,
    overtime_compensation: { requested: false, detail: null },
    allowed_actions: [],
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z',
    events: [],
    ...over,
  };
}

import type { Organization, Vehicle } from '../api/types';

export const org = (over: Partial<Organization> = {}): Organization => ({
  id: '22222222-2222-2222-2222-222222222222',
  name: 'กองกลาง',
  short_name: 'กก.',
  ...over,
});

export const vehicle = (over: Partial<Vehicle> = {}): Vehicle => ({
  id: '55555555-5555-5555-5555-555555555555',
  plate: 'กข 1234',
  vehicle_type: 'รถตู้',
  seats: 9,
  status: 'available',
  last_odometer: 12000,
  ...over,
});
