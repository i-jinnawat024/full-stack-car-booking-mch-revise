import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { ROLE_LABEL } from '../../core/format';
import { SessionService } from '../../core/session';

interface NavItem {
  path: string;
  label: string;
  /** Path data for a 24×24 stroked icon. */
  icon: string;
}

@Component({
  selector: 'app-shell',
  imports: [RouterLink, RouterLinkActive, RouterOutlet],
  templateUrl: './shell.html',
  styleUrl: './shell.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Shell {
  private readonly session = inject(SessionService);
  private readonly router = inject(Router);

  protected readonly user = this.session.user;
  /** First consonant of the name: a leading vowel such as เ or ไ means nothing on its own. */
  protected readonly initial = computed(() => this.user()?.first_name.replace(/^[เแโใไ]/, '').charAt(0) ?? '');
  protected readonly roleLabel = computed(() => {
    const u = this.user();
    return u ? ROLE_LABEL[u.role] : '';
  });
  protected readonly isAdmin = computed(() => this.session.hasRole('admin'));
  /** Admins get the calendar on their home page, so it is not listed twice. */
  protected readonly nav = computed<NavItem[]>(() => [
    { path: '/home', label: 'หน้าหลัก', icon: 'M4 11l8-7 8 7v9h-5v-6H9v6H4z' },
    { path: '/bookings', label: 'ใบจอง', icon: 'M6 3h12v18H6zM9.5 8h5M9.5 12h5M9.5 16h3' },
    ...(this.isAdmin() ? [] : [{ path: '/calendar', label: 'ปฏิทิน', icon: 'M4 6h16v14H4zM4 10.5h16M8.5 3v4M15.5 3v4' }]),
  ]);
  protected readonly adminNav: readonly NavItem[] = [
    { path: '/vehicles', label: 'รถ', icon: 'M3 16v-4l2.5-6h13L21 12v4zM3 12h18M6 16v3M18 16v3' },
    { path: '/users', label: 'ผู้ใช้', icon: 'M12 12a4 4 0 100-8 4 4 0 000 8zM4 20c1-4 4-5.5 8-5.5s7 1.5 8 5.5' },
    { path: '/organizations', label: 'หน่วยงาน', icon: 'M5 21V4h9v17M14 9h5v12M3 21h18M8.5 8h2M8.5 12h2M8.5 16h2' },
    { path: '/settings', label: 'ค่าตั้งการจอง', icon: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 5v4M9 15v4' },
  ];
  /** Phones only: on a wide screen the menu is always there. */
  protected readonly menuOpen = signal(false);

  protected async logout(): Promise<void> {
    await this.session.logout();
    await this.router.navigateByUrl('/login');
  }
}
