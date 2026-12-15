import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { AbstractControl, FormBuilder, ReactiveFormsModule, ValidationErrors, Validators } from '@angular/forms';
import { Router } from '@angular/router';
import { ApiError, toApiError } from '../../core/api-error';
import { SessionService } from '../../core/session';

function sameAsNew(group: AbstractControl): ValidationErrors | null {
  const next = group.get('next')?.value as string;
  const confirm = group.get('confirm')?.value as string;
  return next === confirm ? null : { mismatch: true };
}

@Component({
  selector: 'app-change-password',
  imports: [ReactiveFormsModule],
  templateUrl: './change-password.html',
  styleUrl: './change-password.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChangePassword {
  protected readonly session = inject(SessionService);
  private readonly router = inject(Router);

  protected readonly form = inject(FormBuilder).nonNullable.group(
    {
      current: ['', [Validators.required]],
      // Same bounds as the API (ChangePasswordRequest); the server is still the authority.
      next: ['', [Validators.required, Validators.minLength(8), Validators.maxLength(128)]],
      confirm: ['', [Validators.required]],
    },
    { validators: sameAsNew },
  );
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
      const { current, next } = this.form.getRawValue();
      await this.session.changePassword(current, next);
      await this.router.navigateByUrl('/');
    } catch (e) {
      const err: ApiError = toApiError(e);
      // The API answers a wrong current password with a plain 403 FORBIDDEN (no dedicated code), and no other
      // 403 FORBIDDEN is possible here: the password-change gate itself uses PASSWORD_CHANGE_REQUIRED.
      const wrongCurrent = err.status === 403 && err.code === 'FORBIDDEN' ? 'รหัสผ่านเดิมไม่ถูกต้อง' : undefined;
      this.error.set(
        err.fieldMessage('new_password') ?? err.fieldMessage('current_password') ?? wrongCurrent ?? err.message,
      );
    } finally {
      this.busy.set(false);
    }
  }

  protected async logout(): Promise<void> {
    await this.session.logout();
    await this.router.navigateByUrl('/login');
  }
}
