import { ChangeDetectionStrategy, Component, computed, effect, inject, input, output, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { RouterLink } from '@angular/router';
import type { AssignmentOptions, Booking, BookingAction, ResourceConflict } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { ACTION_LABEL, REASON_LABEL } from '../../core/format';
import { BookingsApi, type Command } from './bookings-api';

/** Commands that open a panel. `edit` is a plain link to the form. */
type PanelAction = Exclude<BookingAction, 'edit'>;

const NOTE_REQUIRED: readonly PanelAction[] = ['reject', 'fleet_reject'];
const WITH_NOTE: readonly PanelAction[] = ['approve', 'reject', 'fleet_reject', 'cancel'];

/**
 * The buttons are exactly `booking.allowed_actions`: the server already worked out what this user may
 * do with this booking in its current status, so the UI holds no permission rules of its own.
 */
@Component({
  selector: 'app-booking-actions',
  imports: [ReactiveFormsModule, RouterLink],
  templateUrl: './booking-actions.html',
  styleUrl: './booking-actions.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BookingActions {
  readonly booking = input.required<Booking>();
  /** Something changed (or is stale): the parent should reload the booking. */
  readonly refresh = output<void>();

  private readonly api = inject(BookingsApi);
  private readonly fb = inject(FormBuilder).nonNullable;

  protected readonly active = signal<PanelAction | null>(null);
  protected readonly busy = signal(false);
  protected readonly error = signal<string | null>(null);
  protected readonly conflicts = signal<readonly ResourceConflict[]>([]);
  protected readonly options = signal<AssignmentOptions | null>(null);

  protected readonly note = this.fb.control('', [Validators.maxLength(1000)]);
  protected readonly assign = this.fb.group({
    vehicleId: ['', [Validators.required]],
    driverId: ['', [Validators.required]],
  });
  protected readonly complete = this.fb.group({
    kmStart: this.fb.control<number | null>(null, [Validators.required, Validators.min(0)]),
    kmEnd: this.fb.control<number | null>(null, [Validators.required, Validators.min(0)]),
    reason: [''],
  });

  protected readonly reasonLabel = REASON_LABEL;
  protected readonly canEdit = computed(() => this.booking().allowed_actions.includes('edit'));
  protected readonly buttons = computed(() =>
    this.booking()
      .allowed_actions.filter((a): a is PanelAction => a !== 'edit')
      .map((a) => {
        const danger = a === 'reject' || a === 'fleet_reject' || a === 'cancel';
        // One solid button at most: the step that moves the booking forward.
        const quiet = danger || (a === 'assign' && this.booking().status === 'assigned');
        return { action: a, label: this.label(a), danger, quiet };
      })
      .sort((a, b) => Number(a.danger) - Number(b.danger)),
  );
  protected readonly noteRequired = computed(() => {
    const a = this.active();
    return a !== null && NOTE_REQUIRED.includes(a);
  });
  protected readonly showsNote = computed(() => {
    const a = this.active();
    return a !== null && WITH_NOTE.includes(a);
  });
  // A form control's value is not a signal: a plain computed() over `.value` would be evaluated once and
  // never again, so the reason field would never appear. Mirror the control into a signal.
  private readonly kmStart = toSignal(this.complete.controls.kmStart.valueChanges, {
    initialValue: this.complete.controls.kmStart.value,
  });
  protected readonly kmStartChanged = computed(() => this.kmStart() !== this.booking().km_start_suggested);

  constructor() {
    // If a reload took the open action away (someone else acted first), close its panel.
    effect(() => {
      const a = this.active();
      if (a !== null && !this.booking().allowed_actions.includes(a)) this.active.set(null);
    });
  }

  protected label(a: PanelAction): string {
    const b = this.booking();
    if (a === 'reject' && b.status === 'approved') return 'ถอนการอนุมัติ';
    if (a === 'assign' && b.status === 'assigned') return 'เปลี่ยนการจัดรถ';
    return ACTION_LABEL[a];
  }

  protected async open(a: PanelAction): Promise<void> {
    if (this.active() === a) {
      this.close();
      return;
    }
    this.close();
    this.active.set(a);
    if (a === 'assign') await this.loadOptions();
    if (a === 'complete') {
      this.complete.reset({ kmStart: this.booking().km_start_suggested ?? null, kmEnd: null, reason: '' });
    }
  }

  protected close(): void {
    this.active.set(null);
    this.error.set(null);
    this.conflicts.set([]);
    this.note.reset('');
  }

  protected async submit(): Promise<void> {
    const a = this.active();
    if (a === null || this.busy()) return;
    const body = this.body(a);
    if (body === null) return;
    this.busy.set(true);
    this.error.set(null);
    this.conflicts.set([]);
    try {
      await this.api.command(this.booking().id, a as Command, this.booking().version, body);
      this.close();
      this.refresh.emit();
    } catch (e) {
      const err = toApiError(e);
      this.error.set(err.message);
      this.conflicts.set(err.conflicts);
      // Someone else got there first: show what the server now says, keep this message on screen.
      if (err.code === 'VERSION_CONFLICT' || err.code === 'ILLEGAL_TRANSITION') {
        this.active.set(null);
        this.refresh.emit();
      }
    } finally {
      this.busy.set(false);
    }
  }

  /** The request body for the open panel, or null (after marking fields) if the form is not valid yet. */
  private body(a: PanelAction): object | null {
    if (WITH_NOTE.includes(a)) {
      const note = this.note.value.trim();
      if (this.note.invalid || (NOTE_REQUIRED.includes(a) && note === '')) {
        this.note.markAsTouched();
        this.note.setErrors({ required: true });
        return null;
      }
      return note === '' ? {} : { note };
    }
    if (a === 'assign') {
      if (this.assign.invalid) {
        this.assign.markAllAsTouched();
        return null;
      }
      const v = this.assign.getRawValue();
      return { vehicle_id: v.vehicleId, driver_id: v.driverId };
    }
    if (a === 'complete') {
      const v = this.complete.getRawValue();
      const reason = v.reason.trim();
      if (this.complete.invalid || v.kmStart === null || v.kmEnd === null) {
        this.complete.markAllAsTouched();
        return null;
      }
      if (v.kmEnd <= v.kmStart) {
        this.error.set('เลขไมล์สิ้นสุดต้องมากกว่าเลขไมล์เริ่ม');
        return null;
      }
      if (this.kmStartChanged() && this.booking().km_start_suggested != null && reason === '') {
        this.error.set('เลขไมล์เริ่มต่างจากเลขไมล์ล่าสุดของรถ ต้องระบุเหตุผล');
        return null;
      }
      return { km_start: v.kmStart, km_end: v.kmEnd, ...(reason === '' ? {} : { km_start_override_reason: reason }) };
    }
    return {}; // resubmit
  }

  private async loadOptions(): Promise<void> {
    this.options.set(null);
    this.busy.set(true);
    try {
      const o = await this.api.assignmentOptions(this.booking().id);
      this.options.set(o);
      const current = this.booking().assignment;
      this.assign.reset({ vehicleId: current?.vehicle_id ?? '', driverId: current?.driver_id ?? '' });
    } catch (e) {
      this.error.set(toApiError(e).message);
    } finally {
      this.busy.set(false);
    }
  }
}
