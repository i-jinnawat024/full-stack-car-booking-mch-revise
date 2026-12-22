import { ChangeDetectionStrategy, Component, type OnInit, computed, inject, input, signal } from '@angular/core';
import { Title } from '@angular/platform-browser';
import { RouterLink } from '@angular/router';
import type { BookingDetail, Organization } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { BangkokTimePipe, STATUS_LABEL } from '../../core/format';
import { AdminApi } from '../admin/admin-api';
import { BookingsApi } from './bookings-api';

/** The A4 booking form. It lives outside the shell, so the menu never reaches the paper. */
@Component({
  selector: 'app-booking-print',
  imports: [RouterLink, BangkokTimePipe],
  templateUrl: './booking-print.html',
  styleUrl: './booking-print.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BookingPrint implements OnInit {
  readonly id = input.required<string>();

  private readonly api = inject(BookingsApi);
  private readonly admin = inject(AdminApi);
  private readonly title = inject(Title);

  protected readonly booking = signal<BookingDetail | null>(null);
  protected readonly org = signal<Organization | null>(null);
  protected readonly error = signal<string | null>(null);
  protected readonly statusLabel = STATUS_LABEL;

  /** Only a booking with a vehicle authorises a trip; any other status is printed with a warning. */
  protected readonly authorised = computed(() => {
    const status = this.booking()?.status;
    return status === 'assigned' || status === 'completed';
  });

  protected readonly signatures = computed(() => {
    const b = this.booking();
    if (!b) return [];
    return [
      { role: 'ผู้ขอใช้รถ', name: b.requester.name },
      { role: 'ผู้อนุมัติ', name: b.approval?.approver_name },
      { role: 'ผู้จัดรถ', name: b.assignment?.fleet_admin_name },
      { role: 'พนักงานขับรถ', name: b.assignment?.driver_name },
    ];
  });

  ngOnInit(): void {
    void this.load();
  }

  protected print(): void {
    window.print();
  }

  private async load(): Promise<void> {
    try {
      const b = await this.api.get(this.id());
      // The short name is a nicety: without it the form still shows the name stored on the booking.
      const orgs = await this.admin.organizations().catch(() => []);
      this.org.set(orgs.find((o) => o.id === b.requester.organization_id) ?? null);
      this.booking.set(b);
      this.title.setTitle(`ใบขอใช้รถ ${b.booking_no}`); // browsers suggest this as the PDF file name
    } catch (e) {
      this.error.set(toApiError(e).message);
    }
  }
}
