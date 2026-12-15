import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import type { FieldError } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { FormError } from '../../shared/form-error';
import { AdminApi } from './admin-api';

@Component({
  selector: 'app-settings',
  imports: [ReactiveFormsModule, FormError],
  templateUrl: './settings.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Settings {
  private readonly api = inject(AdminApi);

  protected readonly form = inject(FormBuilder).group({
    workingDays: [null as number | null, [Validators.required, Validators.min(0), Validators.max(365), Validators.pattern(/^\d+$/)]],
  });
  protected readonly loaded = signal(false);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly fields = signal<readonly FieldError[]>([]);
  protected readonly notice = signal<string | null>(null);

  constructor() {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      const s = await this.api.bookingSettings();
      this.form.reset({ workingDays: s.min_lead.working_days });
      this.loaded.set(true);
    } catch (e) {
      this.error.set(toApiError(e).message);
    }
  }

  protected async save(): Promise<void> {
    if (this.busy()) return;
    if (this.form.invalid) {
      this.form.markAllAsTouched();
      return;
    }
    this.error.set(null);
    this.fields.set([]);
    this.notice.set(null);
    this.busy.set(true);
    try {
      const saved = await this.api.updateBookingSettings(Number(this.form.value.workingDays));
      this.form.reset({ workingDays: saved.min_lead.working_days });
      this.notice.set('บันทึกแล้ว มีผลกับใบจองที่ยื่นต่อจากนี้ทันที');
    } catch (e) {
      const err = toApiError(e);
      this.error.set(err.message);
      this.fields.set(err.fieldErrors);
    } finally {
      this.busy.set(false);
    }
  }
}
