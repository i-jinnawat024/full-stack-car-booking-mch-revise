import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import type { FieldError, Organization } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { FormError } from '../../shared/form-error';
import { AdminApi } from './admin-api';

type Panel = { kind: 'create' } | { kind: 'edit'; org: Organization } | null;

@Component({
  selector: 'app-organizations',
  imports: [ReactiveFormsModule, FormError],
  templateUrl: './organizations.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Organizations {
  private readonly api = inject(AdminApi);
  private readonly fb = inject(FormBuilder).nonNullable;

  protected readonly items = signal<Organization[] | null>(null);
  protected readonly panel = signal<Panel>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly fields = signal<readonly FieldError[]>([]);
  protected readonly notice = signal<string | null>(null);

  protected readonly form = this.fb.group({
    name: ['', [Validators.required, Validators.maxLength(200)]],
    shortName: ['', [Validators.required, Validators.maxLength(100)]],
  });

  constructor() {
    void this.load();
  }

  protected async load(): Promise<void> {
    try {
      this.items.set(await this.api.organizations());
    } catch (e) {
      this.error.set(toApiError(e).message);
    }
  }

  protected openCreate(): void {
    this.open({ kind: 'create' }, '', '');
  }

  protected openEdit(o: Organization): void {
    this.open({ kind: 'edit', org: o }, o.name, o.short_name);
  }

  protected close(): void {
    this.panel.set(null);
    this.error.set(null);
  }

  protected async save(): Promise<void> {
    const panel = this.panel();
    if (panel === null || this.busy()) return;
    const v = this.form.getRawValue();
    const body = { name: v.name.trim(), short_name: v.shortName.trim() };
    if (this.form.invalid || body.name === '' || body.short_name === '') {
      this.form.markAllAsTouched();
      this.error.set('กรุณากรอกชื่อหน่วยงานและชื่อย่อ');
      return;
    }
    this.error.set(null);
    this.fields.set([]);
    this.busy.set(true);
    try {
      if (panel.kind === 'create') await this.api.createOrganization(body);
      else await this.api.updateOrganization(panel.org.id, body);
      this.notice.set(panel.kind === 'create' ? 'เพิ่มหน่วยงานแล้ว' : 'บันทึกแล้ว');
      this.panel.set(null);
      await this.load();
    } catch (e) {
      const err = toApiError(e);
      this.error.set(err.code === 'DUPLICATE' ? 'ชื่อหน่วยงานนี้มีอยู่แล้ว' : err.message);
      this.fields.set(err.fieldErrors);
    } finally {
      this.busy.set(false);
    }
  }

  private open(panel: Panel, name: string, shortName: string): void {
    this.panel.set(panel);
    this.error.set(null);
    this.fields.set([]);
    this.notice.set(null);
    this.form.reset({ name, shortName });
  }
}
