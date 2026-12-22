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
/** The most the API allows. */
const PAGE_SIZE = 100;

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
  /** null = not loaded, so the page must not claim there are none. */
  protected readonly trips = signal<BookingSummary[] | null>(null);
  /** The nearest trip in full: the list has neither the route nor the phone numbers. */
  protected readonly next = signal<BookingDetail | null>(null);
  protected readonly later = computed(() => (this.trips() ?? []).filter((t) => t.id !== this.next()?.id));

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
    await this.show([this.toApprove('ไม่มีใบจองรออนุมัติ'), this.returned()]);
  }

  private async loadFleet(): Promise<void> {
    await this.show([
      this.toAssign(),
      this.toComplete(),
      this.toApprove(null), // an admin may approve only what an approver booked
      this.returned(),
    ]);
  }

  private async loadTrips(): Promise<void> {
    const live = this.list({ status: UPCOMING, start_from: lookBack() }).then((all) => all.filter((b) => Date.parse(b.end_at) > Date.now()));
    // Once the start has passed, only a booking that got a car is really a trip.
    const late = (b: BookingSummary) => b.status !== 'assigned' && Date.parse(b.start_at) <= Date.now();
    const overdue = live.then((all) => ({ title: 'ถึงเวลาเดินทางแล้ว แต่ยังไม่ได้รถ', verb: 'ดูใบจอง', empty: null, items: all.filter(late) }));
    await this.show([this.returned(), overdue]);
    const trips = (await live).filter((b) => !late(b));
    if (trips.length > 0) this.next.set(await this.bookings.get(trips[0].id));
    this.trips.set(trips);
  }

  /** Shows the queues that loaded even if another one failed. */
  private async show(loading: Promise<Queue>[]): Promise<void> {
    const results = await Promise.allSettled(loading);
    this.queues.set(results.filter((r) => r.status === 'fulfilled').map((r) => r.value));
    const failed = results.find((r) => r.status === 'rejected');
    if (failed) this.error.set(`โหลดงานที่รออยู่ได้ไม่ครบ ${toApiError(failed.reason).message}`);
  }

  private async toApprove(empty: string | null): Promise<Queue> {
    const pending = await this.list({ status: 'pending_approval' });
    // Your own booking is in the list too, but someone else has to approve it.
    return { title: 'รอคุณอนุมัติ', verb: 'ตรวจและอนุมัติ', empty, items: allowing(pending, 'approve') };
  }

  private async toAssign(): Promise<Queue> {
    const approved = await this.list({ status: 'approved' });
    return { title: 'รอจัดรถ', verb: 'จัดรถ', empty: 'ไม่มีใบจองรอจัดรถ', items: allowing(approved, 'assign') };
  }

  private async toComplete(): Promise<Queue> {
    const now = new Date();
    const started = await this.list({ status: 'assigned', start_to: now.toISOString() });
    const finished = started.filter((b) => Date.parse(b.end_at) <= now.getTime());
    return { title: 'กลับมาแล้ว รอบันทึกเลขไมล์', verb: 'บันทึกเลขไมล์', empty: null, items: allowing(finished, 'complete') };
  }

  /**
   * Every role can book a car, so every role can get a booking sent back. Old ones drop off on
   * purpose: a booking cannot be cancelled after its start, so its owner could never clear it.
   */
  private async returned(): Promise<Queue> {
    const items = await this.list({ status: 'fleet_rejected', start_from: lookBack() });
    return { title: 'ผู้จัดรถส่งกลับ รอคุณแก้ไข', verb: 'แก้ไขและยื่นใหม่', empty: null, items: allowing(items, 'resubmit') };
  }

  /**
   * All matching bookings, earliest first. Reads every page: a queue cut short would hide work.
   * Rows can move between pages while we read: one seen twice is kept once, one missed is back on reload.
   */
  private async list(filter: Record<string, string | readonly string[]>): Promise<BookingSummary[]> {
    const items = new Map<string, BookingSummary>();
    for (let page = 1, total = 1; (page - 1) * PAGE_SIZE < total; page++) {
      const params = new HttpParams({ fromObject: { page, page_size: PAGE_SIZE, sort: 'start_asc', ...filter } });
      const res = await firstValueFrom(this.http.get<BookingPage>(`${API_BASE}/bookings`, { params }));
      for (const b of res.items) items.set(b.id, b);
      total = res.total;
    }
    return [...items.values()];
  }
}

const lookBack = () => dayRange(addDays(bangkokToday(), -LOOK_BACK_DAYS)).from;

/** The server decides who may act; a row is only "waiting for you" if it says you can. */
const allowing = (items: BookingSummary[], action: BookingAction) => items.filter((b) => b.allowed_actions.includes(action));
