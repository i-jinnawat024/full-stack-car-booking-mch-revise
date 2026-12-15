import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import {
  API_BASE,
  type AssignmentOptions,
  type Booking,
  type BookingChanges,
  type BookingCreate,
  type BookingDetail,
  type BookingSettings,
} from '../../api/types';

/** Command name → URL segment. The server decides who may do what; this is only the wire format. */
const COMMAND_PATH = {
  approve: 'approve',
  reject: 'reject',
  fleet_reject: 'fleet-reject',
  resubmit: 'resubmit',
  assign: 'assign',
  cancel: 'cancel',
  complete: 'complete',
} as const;
export type Command = keyof typeof COMMAND_PATH;

@Injectable({ providedIn: 'root' })
export class BookingsApi {
  private readonly http = inject(HttpClient);

  get(id: string): Promise<BookingDetail> {
    return firstValueFrom(this.http.get<BookingDetail>(`${API_BASE}/bookings/${encodeURIComponent(id)}`));
  }

  create(body: BookingCreate): Promise<Booking> {
    return firstValueFrom(this.http.post<Booking>(`${API_BASE}/bookings`, body));
  }

  update(id: string, version: number, changes: BookingChanges): Promise<Booking> {
    return firstValueFrom(
      this.http.patch<Booking>(`${API_BASE}/bookings/${encodeURIComponent(id)}`, { version, changes }),
    );
  }

  /** `body` carries everything except `version`, which always comes from the booking the user is looking at. */
  command(
    id: string,
    name: Command,
    version: number,
    body: object = {},
  ): Promise<Booking> {
    return firstValueFrom(
      this.http.post<Booking>(`${API_BASE}/bookings/${encodeURIComponent(id)}/${COMMAND_PATH[name]}`, {
        ...body,
        version,
      }),
    );
  }

  assignmentOptions(id: string): Promise<AssignmentOptions> {
    return firstValueFrom(
      this.http.get<AssignmentOptions>(`${API_BASE}/bookings/${encodeURIComponent(id)}/assignment-options`),
    );
  }

  settings(): Promise<BookingSettings> {
    return firstValueFrom(this.http.get<BookingSettings>(`${API_BASE}/settings/booking`));
  }
}
