import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { ROLE_LABEL } from '../../core/format';
import { SessionService } from '../../core/session';

interface NavItem {
  path: string;
  label: string;
  visible: boolean;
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
  protected readonly roleLabel = computed(() => {
    const u = this.user();
    return u ? ROLE_LABEL[u.role] : '';
  });
  protected readonly nav = computed<NavItem[]>(() => {
    const admin = this.session.hasRole('admin');
    return [
      { path: '/bookings', label: 'ใบจอง', visible: true },
      { path: '/calendar', label: 'ปฏิทิน', visible: true },
      { path: '/dashboard', label: 'ภาพรวม', visible: admin },
      { path: '/vehicles', label: 'รถ', visible: admin },
      { path: '/users', label: 'ผู้ใช้', visible: admin },
      { path: '/organizations', label: 'หน่วยงาน', visible: admin },
      { path: '/settings', label: 'ค่าตั้ง', visible: admin },
    ].filter((i) => i.visible);
  });

  protected async logout(): Promise<void> {
    await this.session.logout();
    await this.router.navigateByUrl('/login');
  }
}
