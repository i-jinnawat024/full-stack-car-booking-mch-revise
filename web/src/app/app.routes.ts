import type { Routes } from '@angular/router';
import { authGuard, guestGuard, roleGuard, signedInGuard } from './core/guards';

export const routes: Routes = [
  {
    path: 'login',
    canActivate: [guestGuard],
    title: 'เข้าสู่ระบบ',
    loadComponent: () => import('./features/login/login').then((m) => m.Login),
  },
  {
    path: 'change-password',
    canActivate: [signedInGuard],
    title: 'เปลี่ยนรหัสผ่าน',
    loadComponent: () => import('./features/change-password/change-password').then((m) => m.ChangePassword),
  },
  {
    path: 'bookings/:id/print', // outside the shell: nothing but the form goes on paper
    canActivate: [authGuard],
    title: 'พิมพ์ใบขอใช้รถ',
    loadComponent: () => import('./features/bookings/booking-print').then((m) => m.BookingPrint),
  },
  {
    path: '',
    canActivate: [authGuard],
    loadComponent: () => import('./features/shell/shell').then((m) => m.Shell),
    children: [
      { path: '', pathMatch: 'full', redirectTo: 'bookings' },
      {
        path: 'bookings',
        title: 'ใบจอง',
        loadComponent: () => import('./features/bookings/bookings').then((m) => m.Bookings),
      },
      {
        path: 'bookings/new',
        title: 'ขอใช้รถ',
        loadComponent: () => import('./features/bookings/booking-form').then((m) => m.BookingForm),
      },
      {
        path: 'bookings/:id/edit',
        title: 'แก้ไขใบจอง',
        loadComponent: () => import('./features/bookings/booking-form').then((m) => m.BookingForm),
      },
      {
        path: 'bookings/:id',
        title: 'ใบจอง',
        loadComponent: () => import('./features/bookings/booking-detail').then((m) => m.BookingDetailPage),
      },
      {
        path: 'calendar',
        title: 'ปฏิทิน',
        loadComponent: () => import('./features/calendar/calendar').then((m) => m.Calendar),
      },
      {
        path: 'dashboard',
        title: 'ภาพรวม',
        canActivate: [roleGuard('admin')],
        loadComponent: () => import('./features/dashboard/dashboard').then((m) => m.Dashboard),
      },
      {
        path: 'vehicles',
        title: 'จัดการรถ',
        canActivate: [roleGuard('admin')],
        loadComponent: () => import('./features/admin/vehicles').then((m) => m.Vehicles),
      },
      {
        path: 'users',
        title: 'ผู้ใช้',
        canActivate: [roleGuard('admin')],
        loadComponent: () => import('./features/admin/users').then((m) => m.Users),
      },
      {
        path: 'organizations',
        title: 'หน่วยงาน',
        canActivate: [roleGuard('admin')],
        loadComponent: () => import('./features/admin/organizations').then((m) => m.Organizations),
      },
      {
        path: 'settings',
        title: 'ค่าตั้งการจอง',
        canActivate: [roleGuard('admin')],
        loadComponent: () => import('./features/admin/settings').then((m) => m.Settings),
      },
    ],
  },
  { path: '**', redirectTo: '' },
];
