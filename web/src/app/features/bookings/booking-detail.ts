import { ChangeDetectionStrategy, Component, computed, type OnInit, inject, input, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { BookingDetail, BookingStatus } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { BangkokTimePipe, EVENT_LABEL, STATUS_LABEL } from '../../core/format';
import { BookingActions } from './booking-actions';
import { BookingsApi } from './bookings-api';
import { TripSign } from './trip-sign';

/** How many steps are behind a booking that is on track. Rejected, returned and cancelled ones have left the track. */
const STEPS_DONE: Partial<Record<BookingStatus, number>> = { pending_approval: 1, approved: 2, assigned: 3, completed: 4 };

@Component({
  selector: 'app-booking-detail',
  imports: [RouterLink, BangkokTimePipe, BookingActions, TripSign],
  templateUrl: './booking-detail.html',
  styleUrl: './booking-detail.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BookingDetailPage implements OnInit {
  readonly id = input.required<string>();

  private readonly api = inject(BookingsApi);

  protected readonly booking = signal<BookingDetail | null>(null);
  protected readonly error = signal<string | null>(null);
  protected readonly statusLabel = STATUS_LABEL;
  protected readonly eventLabel = EVENT_LABEL;
  protected readonly steps = ['ยื่นใบจอง', 'หัวหน้าอนุมัติ', 'จัดรถ', 'เดินทางและปิดงาน'] as const;
  protected readonly step = computed(() => {
    const b = this.booking();
    return b ? STEPS_DONE[b.status] : undefined;
  });

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    try {
      this.booking.set(await this.api.get(this.id()));
      this.error.set(null);
    } catch (e) {
      this.error.set(toApiError(e).message);
    }
  }
}
