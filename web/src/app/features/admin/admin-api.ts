import { HttpClient, HttpParams } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import {
  API_BASE,
  type BookingSettings,
  type Organization,
  type OrganizationInput,
  type Role,
  type User,
  type UserCreate,
  type UserPage,
  type UserUpdate,
  type Vehicle,
  type VehicleCreate,
  type VehicleStatus,
  type VehicleUpdate,
} from '../../api/types';

export interface UserFilter {
  q?: string;
  role?: Role;
  organizationId?: string;
  isActive?: boolean;
  page: number;
  pageSize: number;
}

/** Admin-only screens (the server enforces the role; these calls simply 403 for anyone else). */
@Injectable({ providedIn: 'root' })
export class AdminApi {
  private readonly http = inject(HttpClient);

  // vehicles
  vehicles(q: string, status: VehicleStatus | null): Promise<Vehicle[]> {
    let params = new HttpParams();
    if (q.trim()) params = params.set('q', q.trim());
    if (status) params = params.set('status', status);
    return firstValueFrom(this.http.get<Vehicle[]>(`${API_BASE}/vehicles`, { params }));
  }
  createVehicle(body: VehicleCreate): Promise<Vehicle> {
    return firstValueFrom(this.http.post<Vehicle>(`${API_BASE}/vehicles`, body));
  }
  updateVehicle(id: string, body: VehicleUpdate): Promise<Vehicle> {
    return firstValueFrom(this.http.patch<Vehicle>(`${API_BASE}/vehicles/${encodeURIComponent(id)}`, body));
  }
  deleteVehicle(id: string): Promise<void> {
    return firstValueFrom(this.http.delete<void>(`${API_BASE}/vehicles/${encodeURIComponent(id)}`));
  }

  // users
  users(f: UserFilter): Promise<UserPage> {
    let params = new HttpParams().set('page', f.page).set('page_size', f.pageSize);
    if (f.q?.trim()) params = params.set('q', f.q.trim());
    if (f.role) params = params.set('role', f.role);
    if (f.organizationId) params = params.set('organization_id', f.organizationId);
    if (f.isActive !== undefined) params = params.set('is_active', f.isActive);
    return firstValueFrom(this.http.get<UserPage>(`${API_BASE}/users`, { params }));
  }
  createUser(body: UserCreate): Promise<User> {
    return firstValueFrom(this.http.post<User>(`${API_BASE}/users`, body));
  }
  updateUser(id: string, body: UserUpdate): Promise<User> {
    return firstValueFrom(this.http.patch<User>(`${API_BASE}/users/${encodeURIComponent(id)}`, body));
  }
  resetPassword(id: string, newPassword: string): Promise<void> {
    return firstValueFrom(
      this.http.post<void>(`${API_BASE}/users/${encodeURIComponent(id)}/reset-password`, { new_password: newPassword }),
    );
  }

  // organizations
  organizations(): Promise<Organization[]> {
    return firstValueFrom(this.http.get<Organization[]>(`${API_BASE}/organizations`));
  }
  createOrganization(body: OrganizationInput): Promise<Organization> {
    return firstValueFrom(this.http.post<Organization>(`${API_BASE}/organizations`, body));
  }
  updateOrganization(id: string, body: OrganizationInput): Promise<Organization> {
    return firstValueFrom(this.http.patch<Organization>(`${API_BASE}/organizations/${encodeURIComponent(id)}`, body));
  }

  // settings
  bookingSettings(): Promise<BookingSettings> {
    return firstValueFrom(this.http.get<BookingSettings>(`${API_BASE}/settings/booking`));
  }
  updateBookingSettings(workingDays: number): Promise<BookingSettings> {
    return firstValueFrom(
      this.http.put<BookingSettings>(`${API_BASE}/settings/booking`, { min_lead: { working_days: workingDays } }),
    );
  }
}
