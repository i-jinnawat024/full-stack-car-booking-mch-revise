import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { toApiError } from '../../core/api-error';
import { SessionService } from '../../core/session';

@Component({
  selector: 'app-login',
  imports: [ReactiveFormsModule],
  templateUrl: './login.html',
  styleUrl: './login.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Login {
  private readonly session = inject(SessionService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);

  protected readonly form = inject(FormBuilder).nonNullable.group({
    employeeId: ['', [Validators.required]],
    password: ['', [Validators.required]],
  });
  protected readonly showPassword = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);

  protected async submit(): Promise<void> {
    if (this.form.invalid || this.busy()) {
      this.form.markAllAsTouched();
      return;
    }
    this.busy.set(true);
    this.error.set(null);
    try {
      const { employeeId, password } = this.form.getRawValue();
      const user = await this.session.login(employeeId.trim(), password);
      await this.router.navigateByUrl(user.must_change_password ? '/change-password' : this.returnUrl());
    } catch (e) {
      const err = toApiError(e);
      // The generic UNAUTHENTICATED text mentions an expired session, which makes no sense on a login form.
      this.error.set(err.code === 'UNAUTHENTICATED' ? 'รหัสพนักงานหรือรหัสผ่านไม่ถูกต้อง' : err.message);
      this.form.controls.password.reset('');
    } finally {
      this.busy.set(false);
    }
  }

  /** Only same-site paths: `returnUrl` comes from the address bar, so never follow it off-site. */
  private returnUrl(): string {
    const url = this.route.snapshot.queryParamMap.get('returnUrl');
    return url !== null && url.startsWith('/') && !url.startsWith('//') ? url : '/';
  }
}
