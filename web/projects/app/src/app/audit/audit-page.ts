import { DatePipe } from '@angular/common';
import { HttpClient, httpResource } from '@angular/common/http';
import { Component, computed, inject, input, linkedSignal, signal } from '@angular/core';
import { Router } from '@angular/router';
import { firstValueFrom } from 'rxjs';
import { errorText, type AuditEntry } from '../shared/api';
import { Session } from '../shared/session';
import { Shell } from '../shared/shell';

const PAGE = 100;

@Component({
  selector: 'app-audit-page',
  imports: [DatePipe, Shell],
  templateUrl: './audit-page.html',
  styleUrl: './audit-page.css',
})
export class AuditPage {
  private readonly http = inject(HttpClient);
  private readonly router = inject(Router);
  protected readonly session = inject(Session);
  protected readonly errorText = errorText;

  readonly ns = input<string>();
  private readonly filter = computed((): Record<string, string> => {
    const namespace = this.ns();
    return namespace ? { namespace } : {};
  });
  protected readonly newest = httpResource<AuditEntry[]>(() => ({ url: '/api/audit', params: this.filter() }));
  /** Older pages, dropped whenever the first page is loaded again. */
  private readonly older = linkedSignal<unknown, AuditEntry[]>({
    source: () => (this.newest.hasValue() ? this.newest.value() : undefined),
    computation: () => [],
  });
  protected readonly entries = computed(() => [
    ...(this.newest.hasValue() ? this.newest.value() : []),
    ...this.older(),
  ]);
  protected readonly more = linkedSignal(() => this.newest.hasValue() && this.newest.value().length === PAGE);
  protected readonly problem = signal('');

  protected choose(namespace: string): void {
    void this.router.navigate([], { queryParams: { ns: namespace || null } });
  }

  protected async loadOlder(): Promise<void> {
    const before = this.entries().at(-1)?.id;
    if (before === undefined) return;
    this.problem.set('');
    try {
      const page = await firstValueFrom(
        this.http.get<AuditEntry[]>('/api/audit', {
          params: { before, ...this.filter() },
        }),
      );
      this.older.update((entries) => [...entries, ...page]);
      this.more.set(page.length === PAGE);
    } catch (error) {
      this.problem.set(errorText(error));
    }
  }

  protected describe(entry: AuditEntry): string {
    const { person, role, container, previous } = entry.details;
    const place = [entry.pod, container].filter(Boolean).join(' / ');
    switch (entry.action) {
      case 'logs.open': return `Opened ${previous ? 'the previous log' : 'the log'} of ${place}`;
      case 'logs.open.denied': return `Was refused the log of ${place}`;
      case 'story.open': return `Asked why ${place} stopped`;
      case 'preset.run': return `Ran “${(entry.details['preset'] ?? '').replaceAll('-', ' ')}”${place ? ' for ' + place : ''}`;
      case 'story.open.denied':
      case 'preset.run.denied': return `Was refused an answer about ${place || entry.namespace}`;
      case 'grant.create': return `Made ${person} ${role === 'owner' ? 'an owner' : 'a viewer'}`;
      case 'grant.revoke': return `Removed ${person} as ${role === 'owner' ? 'an owner' : 'a viewer'}`;
      default: return [entry.action, place].filter(Boolean).join(' ');
    }
  }

  protected isRefusal(entry: AuditEntry): boolean {
    return entry.action.endsWith('.denied');
  }
}
