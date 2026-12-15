import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import type { FieldError, Vehicle, VehicleStatus, VehicleUpdate } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { FormError } from '../../shared/form-error';
import { AdminApi } from './admin-api';

export const VEHICLE_STATUS_LABEL: Record<VehicleStatus, string> = {
  available: 'พร้อมใช้งาน',
  unavailable: 'ไม่พร้อมใช้งาน',
};

type Panel = { kind: 'create' } | { kind: 'edit'; vehicle: Vehicle } | null;

@Component({
  selector: 'app-vehicles',
  imports: [ReactiveFormsModule, FormError],
  templateUrl: './vehicles.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Vehicles {
  private readonly api = inject(AdminApi);
  private readonly fb = inject(FormBuilder).nonNullable;

  protected readonly label = VEHICLE_STATUS_LABEL;
  protected readonly items = signal<Vehicle[] | null>(null);
  protected readonly panel = signal<Panel>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly fields = signal<readonly FieldError[]>([]);
  protected readonly notice = signal<string | null>(null);

  protected readonly filter = this.fb.group({ q: [''], status: ['' as VehicleStatus | ''] });
  protected readonly form = this.fb.group({
    plate: ['', [Validators.required, Validators.maxLength(20)]],
    vehicleType: ['', [Validators.required, Validators.maxLength(100)]],
    seats: this.fb.control<number | null>(null, [Validators.required, Validators.min(1), Validators.max(100)]),
    status: ['available' as VehicleStatus],
    lastOdometer: this.fb.control<number | null>(0, [Validators.min(0)]),
  });

  private seq = 0;

  constructor() {
    void this.load();
  }

  protected async load(): Promise<void> {
    const mine = ++this.seq;
    const { q, status } = this.filter.getRawValue();
    try {
      const list = await this.api.vehicles(q, status || null);
      if (mine === this.seq) this.items.set(list);
    } catch (e) {
      if (mine === this.seq) this.error.set(toApiError(e).message);
    }
  }

  protected openCreate(): void {
    this.reset({ kind: 'create' });
    this.form.reset({ plate: '', vehicleType: '', seats: null, status: 'available', lastOdometer: 0 });
  }

  protected openEdit(v: Vehicle): void {
    this.reset({ kind: 'edit', vehicle: v });
    this.form.reset({ plate: v.plate, vehicleType: v.vehicle_type, seats: v.seats, status: v.status, lastOdometer: v.last_odometer });
  }

  protected close(): void {
    this.reset(null);
  }

  protected async save(): Promise<void> {
    const panel = this.panel();
    if (panel === null || this.busy()) return;
    if (this.form.invalid) {
      this.form.markAllAsTouched();
      return;
    }
    const v = this.form.getRawValue();
    this.error.set(null);
    this.fields.set([]);
    this.busy.set(true);
    try {
      if (panel.kind === 'create') {
        await this.api.createVehicle({
          plate: v.plate.trim(),
          vehicle_type: v.vehicleType.trim(),
          seats: v.seats!,
          status: v.status,
          last_odometer: v.lastOdometer ?? 0,
        });
        this.notice.set('เพิ่มรถแล้ว');
      } else {
        const changes = this.changes(panel.vehicle);
        if (changes === null) {
          this.error.set('ไม่มีการเปลี่ยนแปลง');
          return;
        }
        await this.api.updateVehicle(panel.vehicle.id, changes);
        this.notice.set('บันทึกแล้ว');
      }
      this.panel.set(null);
      await this.load();
    } catch (e) {
      const err = toApiError(e);
      this.error.set(err.code === 'DUPLICATE' ? 'ทะเบียนนี้มีอยู่แล้ว' : err.message);
      this.fields.set(err.fieldErrors);
    } finally {
      this.busy.set(false);
    }
  }

  protected async remove(v: Vehicle): Promise<void> {
    if (!confirm(`ลบรถทะเบียน ${v.plate}?`)) return;
    this.reset(null);
    try {
      await this.api.deleteVehicle(v.id);
      this.notice.set(`ลบรถ ${v.plate} แล้ว`);
      await this.load();
    } catch (e) {
      const err = toApiError(e);
      this.error.set(err.code === 'IN_USE' ? `ลบรถ ${v.plate} ไม่ได้ เพราะมีใบจองอ้างอิงอยู่ ให้ตั้งเป็น "ไม่พร้อมใช้งาน" แทน` : err.message);
    }
  }

  private changes(o: Vehicle): VehicleUpdate | null {
    const v = this.form.getRawValue();
    const out: VehicleUpdate = {};
    if (v.plate.trim() !== o.plate) out.plate = v.plate.trim();
    if (v.vehicleType.trim() !== o.vehicle_type) out.vehicle_type = v.vehicleType.trim();
    if (v.seats !== o.seats) out.seats = v.seats!;
    if (v.status !== o.status) out.status = v.status;
    return Object.keys(out).length === 0 ? null : out;
  }

  private reset(panel: Panel): void {
    this.panel.set(panel);
    this.error.set(null);
    this.fields.set([]);
    this.notice.set(null);
  }
}
