import { ChangeDetectionStrategy, Component, type OnInit, inject, input, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { BookingDetail } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { BangkokTimePipe, EVENT_LABEL, STATUS_LABEL } from '../../core/format';
import { BookingActions } from './booking-actions';
import { BookingsApi } from './bookings-api';

@Component({
  selector: 'app-booking-detail',
  imports: [RouterLink, BangkokTimePipe, BookingActions],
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
