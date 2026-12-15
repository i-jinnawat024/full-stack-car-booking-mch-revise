import { ChangeDetectionStrategy, Component, type OnInit, computed, inject, input, signal } from '@angular/core';
import {
  AbstractControl,
  FormArray,
  FormBuilder,
  ReactiveFormsModule,
  ValidationErrors,
  Validators,
} from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import type { BookingChanges, BookingCreate, BookingDetail, FieldError } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { bangkokInputToIso, isoToBangkokInput } from '../../core/time';
import { BookingsApi } from './bookings-api';

const MAX_PASSENGERS = 50;

function endAfterStart(group: AbstractControl): ValidationErrors | null {
  const start = bangkokInputToIso(group.get('startAt')?.value as string);
  const end = bangkokInputToIso(group.get('endAt')?.value as string);
  return start && end && end <= start ? { endBeforeStart: true } : null;
}

function overtimeNeedsDetail(group: AbstractControl): ValidationErrors | null {
  const requested = group.get('overtime')?.value as boolean;
  const detail = (group.get('overtimeDetail')?.value as string).trim();
  return requested && detail === '' ? { overtimeDetail: true } : null;
}

/** One form for both "new" (no `id`) and "edit" (`id` from the route). */
@Component({
  selector: 'app-booking-form',
  imports: [ReactiveFormsModule, RouterLink],
  templateUrl: './booking-form.html',
  styleUrl: './booking-form.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BookingForm implements OnInit {
  readonly id = input<string>();

  private readonly api = inject(BookingsApi);
  private readonly router = inject(Router);
  private readonly fb = inject(FormBuilder).nonNullable;

  protected readonly form = this.fb.group(
    {
      purpose: ['', [Validators.required, Validators.maxLength(500)]],
      origin: ['', [Validators.required, Validators.maxLength(300)]],
      destination: ['', [Validators.required, Validators.maxLength(300)]],
      startAt: ['', [Validators.required]],
      endAt: ['', [Validators.required]],
      passengers: this.fb.array([this.passenger()]),
      overtime: [false],
      overtimeDetail: ['', [Validators.maxLength(1000)]],
      contactMobile: ['', [Validators.pattern(/^[0-9]{10}$/)]],
    },
    { validators: [endAfterStart, overtimeNeedsDetail] },
  );

  protected readonly editing = computed(() => this.id() !== undefined);
  protected readonly busy = signal(false);
  protected readonly loading = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly serverFields = signal<readonly FieldError[]>([]);
  protected readonly minLeadDays = signal<number | null>(null);
  protected readonly maxPassengers = MAX_PASSENGERS;

  private original: BookingDetail | null = null;

  ngOnInit(): void {
    void this.init();
  }

  protected get passengers(): FormArray {
    return this.form.controls.passengers;
  }

  protected addPassenger(): void {
    if (this.passengers.length < MAX_PASSENGERS) this.passengers.push(this.passenger());
  }

  protected removePassenger(i: number): void {
    if (this.passengers.length > 1) this.passengers.removeAt(i);
  }

  protected async submit(): Promise<void> {
    this.error.set(null);
    this.serverFields.set([]);
    if (this.form.invalid || this.busy()) {
      this.form.markAllAsTouched();
      return;
    }
    this.busy.set(true);
    try {
      const id = this.id();
      if (id === undefined) {
        const created = await this.api.create(this.toCreate());
        await this.router.navigate(['/bookings', created.id]);
      } else {
        const changes = this.changes();
        if (changes === null) {
          this.error.set('ไม่มีการเปลี่ยนแปลง');
          return;
        }
        await this.api.update(id, this.original!.version, changes);
        await this.router.navigate(['/bookings', id]);
      }
    } catch (e) {
      const err = toApiError(e);
      this.error.set(err.message);
      this.serverFields.set(err.fieldErrors);
    } finally {
      this.busy.set(false);
    }
  }

  private async init(): Promise<void> {
    const id = this.id();
    if (id === undefined) {
      // The minimum lead time is only a hint; a failure to read it must not block the form.
      this.api.settings().then((s) => this.minLeadDays.set(s.min_lead.working_days), () => undefined);
      return;
    }
    this.loading.set(true);
    try {
      const b = await this.api.get(id);
      if (!b.allowed_actions.includes('edit')) {
        this.error.set('ใบจองนี้แก้ไขไม่ได้ในสถานะปัจจุบัน');
        return;
      }
      this.original = b;
      this.form.patchValue({
        purpose: b.purpose,
        origin: b.origin,
        destination: b.destination,
        startAt: isoToBangkokInput(b.start_at),
        endAt: isoToBangkokInput(b.end_at),
        overtime: b.overtime_compensation.requested,
        overtimeDetail: b.overtime_compensation.detail ?? '',
      });
      this.passengers.clear();
      for (const name of b.passengers) this.passengers.push(this.passenger(name));
    } catch (e) {
      this.error.set(toApiError(e).message);
    } finally {
      this.loading.set(false);
    }
  }

  private passenger(name = ''): AbstractControl {
    return this.fb.control(name, [Validators.required, Validators.maxLength(200), noBlank]);
  }

  private values() {
    const v = this.form.getRawValue();
    return {
      purpose: v.purpose.trim(),
      origin: v.origin.trim(),
      destination: v.destination.trim(),
      start_at: bangkokInputToIso(v.startAt)!,
      end_at: bangkokInputToIso(v.endAt)!,
      passengers: (v.passengers as string[]).map((p) => p.trim()),
      overtime_compensation: {
        requested: v.overtime,
        detail: v.overtime ? v.overtimeDetail.trim() : null,
      },
      contact_mobile: v.contactMobile.trim(),
    };
  }

  private toCreate(): BookingCreate {
    const { contact_mobile, ...rest } = this.values();
    return contact_mobile === '' ? rest : { ...rest, contact_mobile };
  }

  /** Only what the user changed (the API wants at least one field), or null when nothing changed. */
  private changes(): BookingChanges | null {
    const o = this.original!;
    const v = this.values();
    const out: BookingChanges = {};
    if (v.purpose !== o.purpose) out.purpose = v.purpose;
    if (v.origin !== o.origin) out.origin = v.origin;
    if (v.destination !== o.destination) out.destination = v.destination;
    if (new Date(v.start_at).getTime() !== new Date(o.start_at).getTime()) out.start_at = v.start_at;
    if (new Date(v.end_at).getTime() !== new Date(o.end_at).getTime()) out.end_at = v.end_at;
    if (JSON.stringify(v.passengers) !== JSON.stringify(o.passengers)) out.passengers = v.passengers;
    const ot = o.overtime_compensation;
    if (v.overtime_compensation.requested !== ot.requested || (v.overtime_compensation.detail ?? null) !== (ot.detail ?? null)) {
      out.overtime_compensation = v.overtime_compensation;
    }
    return Object.keys(out).length === 0 ? null : out;
  }
}

function noBlank(c: AbstractControl): ValidationErrors | null {
  return typeof c.value === 'string' && c.value.trim() === '' ? { required: true } : null;
}
