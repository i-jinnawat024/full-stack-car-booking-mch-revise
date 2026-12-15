import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import type { FieldError, Organization, Role, User, UserCreate, UserPage, UserUpdate } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { ROLE_LABEL } from '../../core/format';
import { SessionService } from '../../core/session';
import { FormError } from '../../shared/form-error';
import { AdminApi } from './admin-api';

const PAGE_SIZE = 20;
const ROLES: readonly Role[] = ['approver', 'admin', 'user', 'driver'];

type Panel = { kind: 'create' } | { kind: 'edit'; user: User } | { kind: 'reset'; user: User } | null;

@Component({
  selector: 'app-users',
  imports: [ReactiveFormsModule, FormError],
  templateUrl: './users.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Users {
  private readonly api = inject(AdminApi);
  private readonly fb = inject(FormBuilder).nonNullable;
  protected readonly me = inject(SessionService).user;

  protected readonly roles = ROLES;
  protected readonly roleLabel = ROLE_LABEL;
  protected readonly orgs = signal<Organization[]>([]);
  protected readonly data = signal<UserPage | null>(null);
  protected readonly page = signal(1);
  protected readonly panel = signal<Panel>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly fields = signal<readonly FieldError[]>([]);
  protected readonly notice = signal<string | null>(null);
  protected readonly pages = computed(() => {
    const d = this.data();
    return d ? Math.max(1, Math.ceil(d.total / d.page_size)) : 1;
  });

  protected readonly filter = this.fb.group({ q: [''], role: ['' as Role | ''], organizationId: [''], active: ['' as '' | 'true' | 'false'] });
  protected readonly form = this.fb.group({
    employeeId: ['', [Validators.required, Validators.maxLength(50)]],
    password: ['', [Validators.minLength(8), Validators.maxLength(128)]],
    firstName: ['', [Validators.required, Validators.maxLength(100)]],
    lastName: ['', [Validators.required, Validators.maxLength(100)]],
    organizationId: ['', [Validators.required]],
    role: ['user' as Role],
    mobile: ['', [Validators.required, Validators.pattern(/^[0-9]{10}$/)]],
    email: ['', [Validators.email]],
    isActive: [true],
  });
  protected readonly resetPassword = this.fb.control('', [Validators.required, Validators.minLength(8), Validators.maxLength(128)]);

  private seq = 0;

  constructor() {
    void this.loadOrgs();
    void this.load();
  }

  protected async load(page = 1): Promise<void> {
    const mine = ++this.seq;
    this.page.set(page);
    const f = this.filter.getRawValue();
    try {
      const result = await this.api.users({
        q: f.q,
        role: f.role || undefined,
        organizationId: f.organizationId || undefined,
        isActive: f.active === '' ? undefined : f.active === 'true',
        page,
        pageSize: PAGE_SIZE,
      });
      if (mine === this.seq) this.data.set(result);
    } catch (e) {
      if (mine === this.seq) this.error.set(toApiError(e).message);
    }
  }

  protected openCreate(): void {
    this.begin({ kind: 'create' });
    this.form.reset({ employeeId: '', password: '', firstName: '', lastName: '', organizationId: this.orgs()[0]?.id ?? '', role: 'user', mobile: '', email: '', isActive: true });
  }

  protected openEdit(u: User): void {
    this.begin({ kind: 'edit', user: u });
    this.form.reset({
      employeeId: u.employee_id,
      password: '',
      firstName: u.first_name,
      lastName: u.last_name,
      organizationId: u.organization.id,
      role: u.role,
      mobile: u.mobile_number,
      email: u.email ?? '',
      isActive: u.is_active,
    });
  }

  protected openReset(u: User): void {
    this.begin({ kind: 'reset', user: u });
    this.resetPassword.reset('');
  }

  protected close(): void {
    this.begin(null);
  }

  protected async save(): Promise<void> {
    const panel = this.panel();
    if (panel === null || panel.kind === 'reset' || this.busy()) return;
    const v = this.form.getRawValue();
    const needsPassword = panel.kind === 'create' && v.password === '';
    if (this.form.invalid || needsPassword) {
      this.form.markAllAsTouched();
      if (needsPassword) this.form.controls.password.setErrors({ required: true });
      return;
    }
    this.error.set(null);
    this.fields.set([]);
    this.busy.set(true);
    try {
      if (panel.kind === 'create') {
        const body: UserCreate = {
          employee_id: v.employeeId.trim(),
          password: v.password,
          first_name: v.firstName.trim(),
          last_name: v.lastName.trim(),
          organization_id: v.organizationId,
          role: v.role,
          mobile_number: v.mobile.trim(),
          ...(v.email.trim() ? { email: v.email.trim() } : {}),
        };
        await this.api.createUser(body);
        this.notice.set('เพิ่มสมาชิกแล้ว ผู้ใช้ต้องเปลี่ยนรหัสผ่านตอนเข้าครั้งแรก');
      } else {
        const changes = this.changes(panel.user);
        if (changes === null) {
          this.error.set('ไม่มีการเปลี่ยนแปลง');
          return;
        }
        await this.api.updateUser(panel.user.id, changes);
        this.notice.set('บันทึกแล้ว');
      }
      this.panel.set(null);
      await this.load(this.page());
    } catch (e) {
      this.fail(e);
    } finally {
      this.busy.set(false);
    }
  }

  protected async doReset(): Promise<void> {
    const panel = this.panel();
    if (panel === null || panel.kind !== 'reset' || this.busy()) return;
    if (this.resetPassword.invalid) {
      this.resetPassword.markAsTouched();
      return;
    }
    this.error.set(null);
    this.busy.set(true);
    try {
      await this.api.resetPassword(panel.user.id, this.resetPassword.value);
      this.notice.set(`ตั้งรหัสผ่านชั่วคราวให้ ${panel.user.first_name} แล้ว ผู้ใช้ต้องเปลี่ยนตอนเข้าครั้งถัดไป และเซสชันเดิมถูกยกเลิก`);
      this.panel.set(null);
    } catch (e) {
      this.fail(e);
    } finally {
      this.busy.set(false);
    }
  }

  protected goto(delta: number): void {
    void this.load(Math.min(this.pages(), Math.max(1, this.page() + delta)));
  }

  private changes(o: User): UserUpdate | null {
    const v = this.form.getRawValue();
    const out: UserUpdate = {};
    if (v.firstName.trim() !== o.first_name) out.first_name = v.firstName.trim();
    if (v.lastName.trim() !== o.last_name) out.last_name = v.lastName.trim();
    if (v.organizationId !== o.organization.id) out.organization_id = v.organizationId;
    if (v.role !== o.role) out.role = v.role;
    if (v.mobile.trim() !== o.mobile_number) out.mobile_number = v.mobile.trim();
    if ((v.email.trim() || null) !== (o.email ?? null)) out.email = v.email.trim() || null;
    if (v.isActive !== o.is_active) out.is_active = v.isActive;
    return Object.keys(out).length === 0 ? null : out;
  }

  private fail(e: unknown): void {
    const err = toApiError(e);
    this.error.set(err.code === 'DUPLICATE' ? 'รหัสพนักงานนี้มีอยู่แล้ว' : err.message);
    this.fields.set(err.fieldErrors);
  }

  private begin(panel: Panel): void {
    this.panel.set(panel);
    this.error.set(null);
    this.fields.set([]);
    this.notice.set(null);
  }

  private async loadOrgs(): Promise<void> {
    try {
      this.orgs.set(await this.api.organizations());
    } catch (e) {
      this.error.set(toApiError(e).message);
    }
  }
}
