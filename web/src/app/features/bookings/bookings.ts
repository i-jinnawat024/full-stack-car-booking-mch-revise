import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal } from '@angular/core';
import { FormBuilder, ReactiveFormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import { API_BASE, type BookingPage, type BookingStatus, type Organization } from '../../api/types';
import { toApiError } from '../../core/api-error';
import { BangkokTimePipe, STATUS_LABEL, STATUS_ORDER } from '../../core/format';
import { SessionService } from '../../core/session';
import { AdminApi } from '../admin/admin-api';
import { DEFAULT_FILTERS, SORT_LABEL, SORTS, fromQuery, isFiltered, rangeError, toParams, toQuery, type Filters, type Sort } from './filters';

@Component({
  selector: 'app-bookings',
  imports: [BangkokTimePipe, RouterLink, ReactiveFormsModule],
  templateUrl: './bookings.html',
  styleUrl: './bookings.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Bookings {
  private readonly http = inject(HttpClient);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly fb = inject(FormBuilder).nonNullable;
  private readonly admin = inject(AdminApi);

  protected readonly statuses = STATUS_ORDER;
  protected readonly label = STATUS_LABEL;
  protected readonly sorts = SORTS;
  protected readonly sortLabel = SORT_LABEL;

  /** Users only ever see their own organisation's bookings, so the organisation filter is for those who see several. */
  protected readonly canFilterOrg = inject(SessionService).hasRole('admin', 'approver');
  protected readonly orgs = signal<Organization[]>([]);

  /** What the list shows. The URL mirrors it so a reload or a shared link gives the same view. */
  protected readonly filters = signal<Filters>(fromQuery((k) => this.route.snapshot.queryParamMap.get(k)));
  protected readonly form = this.fb.group({
    q: [this.filters().q],
    org: [this.filters().org],
    from: [this.filters().from],
    to: [this.filters().to],
    sort: [this.filters().sort as Sort],
  });
  /** Shown from the start when the link that opened the page already uses one of them. */
  protected readonly moreOpen = !!(this.filters().org || this.filters().from || this.filters().to || this.filters().sort !== 'priority');
  protected readonly rangeProblem = signal<string | null>(null);
  protected readonly filtered = computed(() => isFiltered(this.filters()));

  protected readonly data = signal<BookingPage | null>(null);
  protected readonly loading = signal(false);
  protected readonly error = signal<string | null>(null);

  protected readonly pages = computed(() => {
    const d = this.data();
    return d ? Math.max(1, Math.ceil(d.total / d.page_size)) : 1;
  });
  protected readonly totalAll = computed(() =>
    Object.values(this.data()?.status_counts ?? {}).reduce((a, b) => a + b, 0),
  );

  /** Only the latest request may write results: a slow earlier page must not overwrite a newer one. */
  private seq = 0;
  private url = JSON.stringify(toQuery(this.filters()));

  constructor() {
    effect(() => {
      const f = this.filters();
      void this.load(f);
      this.syncUrl(f);
    });
    if (this.canFilterOrg) void this.loadOrgs();
  }

  protected count(s: BookingStatus): number {
    return this.data()?.status_counts[s] ?? 0;
  }

  protected pick(s: BookingStatus | null): void {
    this.filters.update((f) => ({ ...f, status: s, page: 1 }));
  }

  /** Apply what is typed in the form; any change of filter starts again from page 1. */
  protected apply(): void {
    const v = this.form.getRawValue();
    const next: Filters = { ...this.filters(), q: v.q.trim(), org: v.org, from: v.from, to: v.to, sort: v.sort, page: 1 };
    this.rangeProblem.set(rangeError(next));
    if (this.rangeProblem()) return;
    this.filters.set(next);
  }

  protected clear(): void {
    this.form.reset({ q: '', org: '', from: '', to: '', sort: this.filters().sort });
    this.rangeProblem.set(null);
    this.filters.update((f) => ({ ...DEFAULT_FILTERS, status: f.status, sort: f.sort }));
  }

  protected go(delta: number): void {
    this.filters.update((f) => ({ ...f, page: Math.min(this.pages(), Math.max(1, f.page + delta)) }));
  }

  private syncUrl(f: Filters): void {
    const next = JSON.stringify(toQuery(f));
    if (next === this.url) return;
    this.url = next;
    void this.router.navigate([], { relativeTo: this.route, queryParams: toQuery(f), replaceUrl: true });
  }

  private async loadOrgs(): Promise<void> {
    try {
      this.orgs.set(await this.admin.organizations());
    } catch {
      // the filter is optional; the list still works without it
    }
  }

  private async load(f: Filters): Promise<void> {
    const mine = ++this.seq;
    this.loading.set(true);
    this.error.set(null);
    try {
      const result = await firstValueFrom(this.http.get<BookingPage>(`${API_BASE}/bookings`, { params: toParams(f) }));
      if (mine === this.seq) this.data.set(result);
    } catch (e) {
      if (mine === this.seq) this.error.set(toApiError(e).message);
    } finally {
      if (mine === this.seq) this.loading.set(false);
    }
  }
}
