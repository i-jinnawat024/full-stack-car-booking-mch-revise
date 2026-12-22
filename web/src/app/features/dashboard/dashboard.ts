import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import { API_BASE, type Dashboard as DashboardData } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { Calendar } from '../calendar/calendar';

/** The fleet manager's part of the home page. */
@Component({
  selector: 'app-dashboard',
  imports: [Calendar],
  templateUrl: './dashboard.html',
  styleUrl: './dashboard.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Dashboard {
  private readonly http = inject(HttpClient);

  protected readonly data = signal<DashboardData | null>(null);
  protected readonly error = signal<string | null>(null);

  constructor() {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      this.data.set(await firstValueFrom(this.http.get<DashboardData>(`${API_BASE}/dashboard`)));
    } catch (e) {
      this.error.set(toApiError(e).message);
    }
  }
}
