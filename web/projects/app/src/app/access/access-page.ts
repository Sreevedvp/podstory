import { HttpClient, httpResource } from '@angular/common/http';
import { Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { email, form, FormField, FormRoot, required, validate } from '@angular/forms/signals';
import { firstValueFrom } from 'rxjs';
import { TimeLeft } from '../logs/time-left';
import { errorText, reloadEvery, type Grant } from '../shared/api';
import { Session } from '../shared/session';
import { Shell } from '../shared/shell';

const HOUR = 3_600_000;
const DURATIONS = [
  { value: '1', label: '1 hour' },
  { value: '2', label: '2 hours' },
  { value: '8', label: '8 hours' },
  { value: '24', label: '1 day' },
  { value: '168', label: '1 week' },
  { value: '', label: 'No end' },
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

  private readonly model = signal({ email: '', namespace: '', role: 'viewer', hours: '2' });
  protected readonly form = form(
    this.model,
    (path) => {
      required(path.email, { message: 'Enter the address this person signs in with.' });
      email(path.email, { message: 'This is not a complete email address.' });
      required(path.namespace, { message: 'Pick a namespace.' });
      validate(path.hours, ({ value, valueOf }) => {
        const own = this.ownEnd(valueOf(path.namespace), valueOf(path.role));
        if (own === undefined) return null;
        const hours = value();
        return hours && Date.now() + Number(hours) * HOUR <= own
          ? null
          : { kind: 'tooLong', message: 'This is longer than your own access.' };
      });
    },
    { submission: { action: () => this.give() } },
  );
  protected readonly durations = DURATIONS;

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

  /** When an owner's own access ends, which limits what they can give. */
  private ownEnd(namespace: string, role: string): number | undefined {
    const end = this.managed().find((n) => n.name === namespace)?.expiresAt;
    return end && role === 'viewer' ? Date.parse(end) : undefined;
  }

  private async give(): Promise<undefined> {
    const { email, namespace, role, hours } = this.model();
    this.message.set('');
    this.problem.set('');
    try {
      await firstValueFrom(
        this.http.post('/api/grants', {
          email: email.trim(),
          namespace,
          role,
          expiresAt: hours ? new Date(Date.now() + Number(hours) * HOUR) : null,
        }),
      );
      this.message.set(`${email.trim()} can now read ${namespace}.`);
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
