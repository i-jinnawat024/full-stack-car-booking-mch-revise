import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import type { FieldError } from '../api/types';

/** The red box under a form: the message, plus the server's per-field complaints (it reports them in English). */
@Component({
  selector: 'app-form-error',
  template: `
    @if (message(); as m) {
      <div class="error" role="alert">
        {{ m }}
        @if (fields().length) {
          <ul>
            @for (f of fields(); track f.field) {
              <li><code>{{ f.field }}</code>: {{ f.message }}</li>
            }
          </ul>
        }
      </div>
    }
  `,
  styles: 'ul { margin: 0.25rem 0 0; padding-left: 1.25rem; }',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FormError {
  readonly message = input<string | null>(null);
  readonly fields = input<readonly FieldError[]>([]);
}
