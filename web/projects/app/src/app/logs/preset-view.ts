import { DatePipe } from '@angular/common';
import { httpResource } from '@angular/common/http';
import { Component, computed, input, output } from '@angular/core';
import { CrashStory, LogLines } from '@podstory/angular';
import type { Target } from '@podstory/core';
import { errorText, type Preset, type PresetResult } from '../shared/api';
import { healthOf, keyOf, stateOf } from './pods';

/** Asks the server one preset and shows the answer. */
@Component({
  selector: 'app-preset-view',
  imports: [CrashStory, DatePipe, LogLines],
  template: `
    @if (answer.error(); as error) {
      <p class="notice" role="alert">{{ errorText(error) }}</p>
    } @else if (answer.hasValue()) {
      @let result = answer.value();
      @if (result.story; as story) {
        <ps-crash-story [story]="story" />
      } @else if (result.log; as log) {
        @if (log.lines.length === 0 && !log.note) {
          <p class="none">The log is empty.</p>
        }
        <ps-log-lines [excerpt]="log" />
      } @else if (result.pods; as pods) {
        @if (pods.length === 0) {
          <p class="none">Every pod is healthy.</p>
        } @else {
          <div class="scroll">
            <table>
              <thead><tr><th>Pod</th><th>Container</th><th>Status</th><th>Restarts</th><th>Last stopped</th><th></th></tr></thead>
              <tbody>
                @for (c of pods; track keyOf(c)) {
                  <tr>
                    <td class="mono">{{ c.pod }}</td>
                    <td>{{ c.container }}</td>
                    <td><span class="tag" [class]="healthOf(c)">{{ stateOf(c) }}</span></td>
                    <td>{{ c.restarts }}</td>
                    <td class="quiet">{{ c.lastExit ? (c.lastExit | date: 'HH:mm:ss') : 'Never ran' }}</td>
                    <td class="action"><button type="button" class="button" [attr.aria-label]="'Explain ' + c.pod" (click)="openPod.emit(keyOf(c))">Explain</button></td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
        }
      } @else if (result.events; as events) {
        @if (events.length === 0) {
          <p class="none">No recent warnings. Kubernetes often keeps events for only about an hour.</p>
        } @else {
          <div class="scroll">
            <table>
              <thead><tr><th>Last seen</th><th>Object</th><th>What</th></tr></thead>
              <tbody>
                @for (event of events; track $index) {
                  <tr>
                    <td class="quiet when">{{ event.lastSeen | date: 'HH:mm:ss' }}</td>
                    <td class="mono">{{ event.object }}</td>
                    <td>
                      <strong>{{ event.reason }}</strong>
                      @if (event.count > 1) {<span class="quiet"> {{ event.count }} times</span>}
                      <div class="quiet message">{{ event.message }}</div>
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
        }
      }
    } @else {
      <p class="none" role="status">Asking Kubernetes…</p>
    }
  `,
  styles: `
    :host { display: block; }
    .mono { font-family: var(--mono); font-size: 13px; }
    .when { white-space: nowrap; }
    .message { max-width: 90ch; overflow-wrap: anywhere; }
    .action { width: 1%; }
    strong { font-weight: 600; }
    td { vertical-align: top; }
  `,
})
export class PresetView {
  readonly preset = input.required<Preset>();
  /** The pod may be empty for questions about a whole namespace. */
  readonly target = input.required<Target>();
  /** Someone wants to know more about the container with this key. */
  readonly openPod = output<string>();

  protected readonly errorText = errorText;
  protected readonly healthOf = healthOf;
  protected readonly stateOf = stateOf;
  protected readonly keyOf = keyOf;

  // As text, so that an equal target in a new object asks nothing again.
  private readonly address = computed(() => {
    const { namespace, pod, container } = this.target();
    const query = new URLSearchParams({ ...(pod ? { pod } : {}), ...(container ? { container } : {}) }).toString();
    const path = `/api/namespaces/${encodeURIComponent(namespace)}/presets/${encodeURIComponent(this.preset().id)}`;
    return query ? `${path}?${query}` : path;
  });
  protected readonly answer = httpResource<PresetResult>(() => this.address());
}
