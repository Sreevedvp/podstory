import {
  DestroyRef,
  inject,
  Injectable,
  InjectionToken,
  makeEnvironmentProviders,
  signal,
  type EnvironmentProviders,
} from '@angular/core';
import { StreamClient, webSocketTransport, type ConnectionState, type Transport } from '@podstory/core';

export interface PodStoryOptions {
  /** Address of the PodStory stream. May be relative to the page. */
  readonly streamUrl: string;
  /** Lines kept per viewer. The default is 10,000. */
  readonly capacity?: number;
  /** Replaces the WebSocket, for example with fakeStreamTransport(). */
  readonly transport?: Transport;
}

export const PODSTORY_OPTIONS = new InjectionToken<PodStoryOptions>('PODSTORY_OPTIONS');

export function providePodStory(options: PodStoryOptions): EnvironmentProviders {
  return makeEnvironmentProviders([{ provide: PODSTORY_OPTIONS, useValue: options }]);
}

/** The one connection that every viewer on the page shares. */
@Injectable({ providedIn: 'root' })
export class PodStoryConnection {
  private readonly options = inject(PODSTORY_OPTIONS);
  private readonly connectionState = signal<ConnectionState>('idle');

  readonly client = new StreamClient({
    transport: this.options.transport ?? webSocketTransport(this.options.streamUrl),
  });
  readonly state = this.connectionState.asReadonly();

  constructor() {
    this.client.onStateChange((state) => this.connectionState.set(state));
    inject(DestroyRef).onDestroy(() => this.client.close());
  }
}
