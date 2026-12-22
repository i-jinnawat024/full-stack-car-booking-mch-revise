import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import type { Booking } from '../../api/types';
import { tripTime } from '../../core/format';

/** The trip as a Thai highway guide sign: where from, where to, when. */
@Component({
  selector: 'app-trip-sign',
  template: `
    <p class="route">
      <span class="from"><span class="sr-only">จาก </span>{{ booking().origin }}</span>
      <svg viewBox="0 0 64 24" aria-hidden="true"><path d="M2 12h56M47 2l12 10-12 10" /></svg>
      <span class="to"><span class="sr-only">ไป </span>{{ booking().destination }}</span>
    </p>
    <p class="when">{{ when() }}</p>
  `,
  styleUrl: './trip-sign.scss',
  host: { class: 'sign' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TripSign {
  readonly booking = input.required<Pick<Booking, 'origin' | 'destination' | 'start_at' | 'end_at'>>();
  protected readonly when = computed(() => tripTime(this.booking().start_at, this.booking().end_at));
}
