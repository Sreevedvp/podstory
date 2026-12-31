import { HttpClient, httpResource } from '@angular/common/http';
import { Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { email, form, FormField, FormRoot, required, validate } from '@angular/forms/signals';
import { firstValueFrom } from 'rxjs';
import { TimeLeft } from '../logs/time-left';
import { errorText, reloadEvery, type Grant } from '../shared/api';
import { Session } from '../shared/session';
import { Shell } from '../shared/shell';
import { lasting, momentText, officeHours, rangeText, type Range } from './times';

/** Common choices, which fill in the fields. */
const PRESETS: readonly { readonly label: string; readonly range: () => Range }[] = [
  { label: '1 hour', range: () => lasting(1) },
  { label: '2 hours', range: () => lasting(2) },
  { label: '9 to 17 for one day', range: () => officeHours(1) },
  { label: '9 to 17 for five days', range: () => officeHours(5) },
];

@Component({
  selector: 'app-access-page',
  imports: [FormField, FormRoot, Shell, TimeLeft],
  templateUrl: './access-page.html',
  styleUrl: './access-page.css',
})
export class AccessPage {
  private readonly http = inject(HttpClient);
  protected readonly session = inject(Session);
  protected readonly errorText = errorText;

  protected readonly grants = httpResource<Grant[]>(() => '/api/grants');
  protected readonly managed = computed(() => this.session.me()?.manages ?? []);
  /** The grant whose removal waits for a second click. */
  protected readonly removing = signal<string | null>(null);
  protected readonly message = signal('');
  protected readonly problem = signal('');

  private readonly model = signal({ email: '', namespace: '', role: 'viewer', ...lasting(2) });
  protected readonly form = form(
    this.model,
    (path) => {
      required(path.email, { message: 'Enter the address this person signs in with.' });
      email(path.email, { message: 'This is not a complete email address.' });
      required(path.namespace, { message: 'Pick a namespace.' });
      validate(path.to, ({ value, valueOf }) => {
        const to = value() ? Date.parse(value()) : Infinity;
        const from = Date.parse(valueOf(path.from));
        const own = this.ownEnd(valueOf(path.namespace), valueOf(path.role));
        if (to <= Date.now()) return { kind: 'past', message: 'The end is in the past.' };
        if (valueOf(path.role) === 'viewer' && to <= from) {
          return { kind: 'order', message: 'The end must come after the start.' };
        }
        if (own !== undefined && to > own) {
          return { kind: 'tooLong', message: `Your own access ends on ${momentText(new Date(own))}. Choose an earlier end.` };
        }
        return null;
      });
      validate(path.daily, ({ value, valueOf }) =>
        value() && valueOf(path.role) === 'viewer' && valueOf(path.to) && valueOf(path.from).slice(11) >= valueOf(path.to).slice(11)
          ? { kind: 'hours', message: 'For daily hours, the time of the end must be later than the time of the start.' }
          : null,
      );
    },
    { submission: { action: () => this.give() } },
  );
  protected readonly presets = PRESETS;
  protected readonly rangeText = rangeText;
  protected readonly momentText = momentText;
  protected readonly timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  /** Hours of each day make a difference only when there is more than one day. */
  protected readonly severalDays = computed(() => {
    const { from, to, role } = this.model();
    return role === 'viewer' && to !== '' && from.slice(0, 10) < to.slice(0, 10);
  });
  /** The grant as the server will understand it. */
  private readonly request = computed(() => {
    const { email, namespace, role, from, to, daily } = this.model();
    const viewer = role === 'viewer';
    return {
      email: email.trim(),
      namespace,
      role,
      startsAt: viewer && from ? new Date(from).toISOString() : new Date().toISOString(),
      expiresAt: to ? new Date(to).toISOString() : null,
      daily: daily && this.severalDays() ? { from: from.slice(11), to: to.slice(11), timeZone: this.timeZone } : null,
    };
  });
  protected readonly summary = computed(() => {
    const { startsAt, expiresAt, daily } = this.request();
    return rangeText({ startsAt, ...(expiresAt ? { expiresAt } : {}), ...(daily ? { daily } : {}) });
  });

  constructor() {
    reloadEvery(30_000, this.grants, computed(() => true));
    // Preselects the only choice, or the first one, once the list is known.
    effect(() => {
      const first = this.managed()[0]?.name;
      untracked(() => {
        if (first && !this.model().namespace) this.form.namespace().value.set(first);
      });
    });
  }

  protected fill(range: Range): void {
    this.model.update((model) => ({ ...model, ...range }));
  }

  /** When an owner's own access ends, which limits what they can give. */
  private ownEnd(namespace: string, role: string): number | undefined {
    const end = this.managed().find((n) => n.name === namespace)?.expiresAt;
    return end && role === 'viewer' ? Date.parse(end) : undefined;
  }

  private async give(): Promise<undefined> {
    const request = this.request();
    this.message.set('');
    this.problem.set('');
    try {
      await firstValueFrom(
        this.http.post('/api/grants', request),
      );
      this.message.set(`${request.email} can read ${request.namespace}. ${this.summary()}.`);
      this.model.update((model) => ({ ...model, email: '' }));
      this.form().reset();
      this.grants.reload();
    } catch (error) {
      this.problem.set(errorText(error));
    }
    return undefined;
  }

  protected async remove(grant: Grant): Promise<void> {
    if (this.removing() !== grant.id) {
      this.removing.set(grant.id);
      return;
    }
    this.removing.set(null);
    this.message.set('');
    this.problem.set('');
    try {
      await firstValueFrom(this.http.delete(`/api/grants/${grant.id}`));
      this.message.set(`${grant.email} can no longer use this access to ${grant.namespace}. Open logs close within 30 seconds.`);
    } catch (error) {
      this.problem.set(errorText(error));
    }
    this.grants.reload();
  }
}
