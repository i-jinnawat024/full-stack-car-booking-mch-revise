import { HttpClient } from '@angular/common/http';
import { Injectable, computed, inject, signal } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import { API_BASE, type ChangePasswordRequest, type LoginRequest, type Me, type Role, type User } from '../api/types';
import { toApiError } from './api-error';

export type SessionState = 'unknown' | 'anonymous' | 'authenticated';

/**
 * Who is signed in. The session itself is an HttpOnly cookie the browser manages; this holds only
 * the user and the CSRF token the server hands back (`/auth/login`, `/auth/me`).
 */
@Injectable({ providedIn: 'root' })
export class SessionService {
  private readonly http = inject(HttpClient);

  private readonly me = signal<Me | null>(null);
  readonly state = signal<SessionState>('unknown');

  readonly user = computed<User | null>(() => this.me()?.user ?? null);
  readonly csrfToken = computed(() => this.me()?.csrf_token ?? null);
  readonly mustChangePassword = computed(() => this.user()?.must_change_password ?? false);

  hasRole(...roles: Role[]): boolean {
    const u = this.user();
    return u !== null && roles.includes(u.role);
  }

  /** Asks the server who we are. 401 means "nobody"; anything else is a real failure. */
  async restore(): Promise<void> {
    try {
      this.set(await firstValueFrom(this.http.get<Me>(`${API_BASE}/auth/me`)));
    } catch (e) {
      const err = toApiError(e);
      if (err.status === 401) {
        this.clear();
        return;
      }
      throw err;
    }
  }

  async login(employeeId: string, password: string): Promise<User> {
    const body: LoginRequest = { employee_id: employeeId, password };
    const me = await firstValueFrom(this.http.post<Me>(`${API_BASE}/auth/login`, body));
    this.set(me);
    return me.user;
  }

  async logout(): Promise<void> {
    try {
      await firstValueFrom(this.http.post<void>(`${API_BASE}/auth/logout`, null));
    } catch (e) {
      // A 401 means the session was already gone, which is what we wanted.
      if (toApiError(e).status !== 401) throw e;
    } finally {
      this.clear();
    }
  }

  /** The server keeps this session alive and ends the user's others; refresh to drop the must-change flag. */
  async changePassword(current: string, next: string): Promise<void> {
    const body: ChangePasswordRequest = { current_password: current, new_password: next };
    await firstValueFrom(this.http.post<void>(`${API_BASE}/auth/change-password`, body));
    await this.restore();
  }

  /** Forget the user locally (the cookie is the server's to clear). */
  clear(): void {
    this.me.set(null);
    this.state.set('anonymous');
  }

  private set(me: Me): void {
    this.me.set(me);
    this.state.set('authenticated');
  }
}
