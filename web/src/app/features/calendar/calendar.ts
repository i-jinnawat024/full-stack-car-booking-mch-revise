import { HttpClient, HttpParams } from '@angular/common/http';
import { booleanAttribute, ChangeDetectionStrategy, Component, computed, effect, inject, input, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import { API_BASE, type CalendarEvent } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { bangkokToday, dayRange, eventsOnDay, monthGrid, shiftMonth } from '../../core/calendar';
import { SessionService } from '../../core/session';
import { isoToBangkokInput } from '../../core/time';

const monthName = new Intl.DateTimeFormat('th-TH', { timeZone: 'UTC', month: 'long', year: 'numeric' });
const longDay = new Intl.DateTimeFormat('th-TH', { timeZone: 'UTC', weekday: 'long', day: 'numeric', month: 'long' });
export const WEEKDAYS = ['อา', 'จ', 'อ', 'พ', 'พฤ', 'ศ', 'ส'] as const;

interface Cell {
  day: string;
  inMonth: boolean;
  today: boolean;
  events: Chip[];
}
interface Chip {
  key: string;
  bookingId: string;
  time: string;
  text: string;
  status: CalendarEvent['status'];
  masked: boolean;
}

@Component({
  selector: 'app-calendar',
  imports: [RouterLink],
  templateUrl: './calendar.html',
  styleUrl: './calendar.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Calendar {
  private readonly http = inject(HttpClient);
  private readonly isAdmin = inject(SessionService).hasRole('admin');

  /** Inside another page the title is a section heading, not a second h1. */
  readonly embedded = input(false, { transform: booleanAttribute });

  protected readonly weekdays = WEEKDAYS;
  protected readonly today = bangkokToday();
  protected readonly view = signal({ year: Number(this.today.slice(0, 4)), month: Number(this.today.slice(5, 7)) });
  protected readonly events = signal<CalendarEvent[]>([]);
  protected readonly error = signal<string | null>(null);
  protected readonly loading = signal(false);

  protected readonly title = computed(() => monthName.format(new Date(Date.UTC(this.view().year, this.view().month - 1, 1))));
  protected readonly weeks = computed<Cell[][]>(() => {
    const { year, month } = this.view();
    const events = this.events();
    return monthGrid(year, month).map((week) =>
      week.map((day) => ({
        day,
        inMonth: Number(day.slice(5, 7)) === month,
        today: day === this.today,
        events: eventsOnDay(events, day).map((e) => this.chip(e, day)),
      })),
    );
  });

  /** Only the latest request may fill the grid: flipping months quickly must not show an older month's data. */
  private seq = 0;

  constructor() {
    effect(() => void this.load(this.view().year, this.view().month));
  }

  /** The phone layout is a list of days, where a bare number says too little. */
  protected dayName(day: string): string {
    return longDay.format(new Date(`${day}T00:00:00Z`));
  }

  protected move(delta: number): void {
    this.view.update((v) => shiftMonth(v.year, v.month, delta));
  }

  protected reset(): void {
    this.view.set({ year: Number(this.today.slice(0, 4)), month: Number(this.today.slice(5, 7)) });
  }

  protected link(c: Chip): string[] | null {
    // The server answers 404 for a booking you may not read, so only admins (who can read all) get a link.
    return this.isAdmin ? ['/bookings', c.bookingId] : null;
  }

  private chip(e: CalendarEvent, day: string): Chip {
    const { from, to } = dayRange(day);
    const startsToday = Date.parse(e.start_at) >= Date.parse(from);
    const endsToday = Date.parse(e.end_at) <= Date.parse(to);
    const start = startsToday ? isoToBangkokInput(e.start_at).slice(11) : '00:00';
    const end = endsToday ? isoToBangkokInput(e.end_at).slice(11) : '24:00';
    const d = e.detail;
    return {
      key: `${e.booking_id}:${day}`,
      bookingId: e.booking_id,
      time: `${start}–${end}`,
      text: d ? `${d.purpose} · ${d.requester_name} (${d.organization_name})` : 'จองแล้ว',
      status: e.status,
      masked: e.masked,
    };
  }

  private async load(year: number, month: number): Promise<void> {
    const mine = ++this.seq;
    const grid = monthGrid(year, month);
    const params = new HttpParams()
      .set('from', dayRange(grid[0][0]).from)
      .set('to', dayRange(grid.at(-1)![6]).to);
    this.loading.set(true);
    this.error.set(null);
    try {
      const list = await firstValueFrom(this.http.get<CalendarEvent[]>(`${API_BASE}/calendar/events`, { params }));
      if (mine === this.seq) this.events.set(list);
    } catch (e) {
      if (mine === this.seq) this.error.set(toApiError(e).message);
    } finally {
      if (mine === this.seq) this.loading.set(false);
    }
  }
}
