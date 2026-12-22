import { HttpClient, HttpParams } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import { API_BASE, type BookingAction, type BookingDetail, type BookingPage, type BookingStatus, type BookingSummary } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { addDays, bangkokToday, dayRange } from '../../core/calendar';
import { STATUS_LABEL, tripCountdown, tripTime } from '../../core/format';
import { SessionService } from '../../core/session';
import { BookingsApi } from '../bookings/bookings-api';
import { TripSign } from '../bookings/trip-sign';
import { Dashboard } from '../dashboard/dashboard';

/** Bookings waiting for this person to do one particular thing. */
interface Queue {
  title: string;
  /** What the person does with each row; also the link text. */
  verb: string;
  empty: string | null;
  items: BookingSummary[];
}

const UPCOMING: readonly BookingStatus[] = ['pending_approval', 'approved', 'assigned'];
/** A trip that is still running may have started days ago; the API can only filter by start. */
const LOOK_BACK_DAYS = 14;

/** First page for every role: what needs you now, then what is coming up. */
@Component({
  selector: 'app-home',
  imports: [RouterLink, TripSign, Dashboard],
  templateUrl: './home.html',
  styleUrl: './home.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Home {
  private readonly http = inject(HttpClient);
  private readonly bookings = inject(BookingsApi);
  private readonly session = inject(SessionService);

  protected readonly role = this.session.user()?.role ?? 'user';
  protected readonly travels = this.role === 'user' || this.role === 'driver';
  protected readonly statusLabel = STATUS_LABEL;
  protected readonly tripTime = tripTime;
  protected readonly tripCountdown = tripCountdown;

  protected readonly loading = signal(true);
  protected readonly error = signal<string | null>(null);
  protected readonly queues = signal<Queue[]>([]);
  protected readonly trips = signal<BookingSummary[]>([]);
  /** The nearest trip in full: the list has neither the route nor the phone numbers. */
  protected readonly next = signal<BookingDetail | null>(null);
  protected readonly later = computed(() => this.trips().filter((t) => t.id !== this.next()?.id));

  constructor() {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      if (this.role === 'admin') await this.loadFleet();
      else if (this.role === 'approver') await this.loadApprovals();
      else await this.loadTrips();
    } catch (e) {
      this.error.set(toApiError(e).message);
    } finally {
      this.loading.set(false);
    }
  }

  private async loadApprovals(): Promise<void> {
    const [pending, returned] = await Promise.all([this.list({ status: 'pending_approval' }), this.returned()]);
    this.queues.set([toApprove(pending, 'ไม่มีใบจองรออนุมัติ'), returned]);
  }

  private async loadFleet(): Promise<void> {
    const now = new Date();
    const [pending, approved, started, returned] = await Promise.all([
      this.list({ status: 'pending_approval' }),
      this.list({ status: 'approved' }),
      this.list({ status: 'assigned', start_to: now.toISOString() }),
      this.returned(),
    ]);
    const finished = started.filter((b) => Date.parse(b.end_at) <= now.getTime());
    this.queues.set([
      { title: 'รอจัดรถ', verb: 'จัดรถ', empty: 'ไม่มีใบจองรอจัดรถ', items: allowing(approved, 'assign') },
      { title: 'กลับมาแล้ว รอบันทึกเลขไมล์', verb: 'บันทึกเลขไมล์', empty: null, items: allowing(finished, 'complete') },
      toApprove(pending, null), // an admin may approve only what an approver booked
      returned,
    ]);
  }

  private async loadTrips(): Promise<void> {
    const [live, returned] = await Promise.all([this.list({ status: UPCOMING, start_from: lookBack() }), this.returned()]);
    this.queues.set([returned]);
    const now = Date.now();
    // Once the start has passed, only a booking that got a car is really a trip.
    const trips = live.filter((b) => Date.parse(b.end_at) > now && (b.status === 'assigned' || Date.parse(b.start_at) > now));
    if (trips.length > 0) this.next.set(await this.bookings.get(trips[0].id));
    this.trips.set(trips);
  }

  /** Every role can book a car, so every role can get a booking sent back. */
  private async returned(): Promise<Queue> {
    const items = await this.list({ status: 'fleet_rejected', start_from: lookBack() });
    return { title: 'ผู้จัดรถส่งกลับ รอคุณแก้ไข', verb: 'แก้ไขและยื่นใหม่', empty: null, items: allowing(items, 'resubmit') };
  }

  /** All matching bookings, earliest first. Reads every page: a queue cut short would hide work. */
  private async list(filter: Record<string, string | readonly string[]>): Promise<BookingSummary[]> {
    const items: BookingSummary[] = [];
    for (let page = 1; ; page++) {
      const params = new HttpParams({ fromObject: { page, page_size: 100, sort: 'start_asc', ...filter } });
      const res = await firstValueFrom(this.http.get<BookingPage>(`${API_BASE}/bookings`, { params }));
      items.push(...res.items);
      if (res.items.length === 0 || items.length >= res.total) return items;
    }
  }
}

const lookBack = () => dayRange(addDays(bangkokToday(), -LOOK_BACK_DAYS)).from;

/** Your own booking is in the list too, but someone else has to approve it. */
const toApprove = (pending: BookingSummary[], empty: string | null): Queue => ({
  title: 'รอคุณอนุมัติ',
  verb: 'ตรวจและอนุมัติ',
  empty,
  items: allowing(pending, 'approve'),
});

/** The server decides who may act; a row is only "waiting for you" if it says you can. */
const allowing = (items: BookingSummary[], action: BookingAction) => items.filter((b) => b.allowed_actions.includes(action));
