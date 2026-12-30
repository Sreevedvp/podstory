import {
  decodeServerMessage,
  encodeClientMessage,
  type EndReason,
  type ErrorCode,
  type ServerMessage,
  type Target,
  type WireLine,
} from './protocol.js';
import { ResumePoint } from './resume.js';
import type { Connection, Transport } from './transport.js';

export type ConnectionState = 'idle' | 'connecting' | 'open' | 'reconnecting' | 'closed';

export interface StreamRequest {
  readonly target: Target;
  readonly tail?: number;
  readonly since?: string;
  readonly previous?: boolean;
}

export interface StreamHandlers {
  onLines(lines: readonly WireLine[]): void;
  onGap?(skipped: number): void;
  /** The stream was open and has stopped. Nothing follows. */
  onEnd?(reason: EndReason): void;
  /** The stream could not be opened. Nothing follows. */
  onError?(code: ErrorCode, message: string): void;
}

export interface StreamClientOptions {
  readonly transport: Transport;
  /** First reconnect delay in milliseconds. It doubles up to maxDelay. */
  readonly minDelay?: number;
  readonly maxDelay?: number;
  /** How long an unused connection stays open. */
  readonly idleDelay?: number;
  /** Random number from 0 to 1, replaceable in tests. */
  readonly random?: () => number;
}

interface ActiveStream {
  readonly request: StreamRequest;
  readonly handlers: StreamHandlers;
  readonly resume: ResumePoint;
}

/** Carries any number of log streams over one connection, and restores them. */
export class StreamClient {
  private readonly streams = new Map<string, ActiveStream>();
  private readonly listeners = new Set<(state: ConnectionState) => void>();
  private readonly options: Required<StreamClientOptions>;
  private connection: Connection | null = null;
  private currentState: ConnectionState = 'idle';
  private attempts = 0;
  private nextId = 1;
  private retryTimer: ReturnType<typeof setTimeout> | undefined;
  private idleTimer: ReturnType<typeof setTimeout> | undefined;

  constructor(options: StreamClientOptions) {
    this.options = {
      minDelay: 500,
      maxDelay: 30_000,
      idleDelay: 5_000,
      random: Math.random,
      ...options,
    };
  }

  get state(): ConnectionState {
    return this.currentState;
  }

  /** Calls the listener on every change. Returns a function that removes it. */
  onStateChange(listener: (state: ConnectionState) => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  /** Opens a stream and returns a function that stops it. */
  subscribe(request: StreamRequest, handlers: StreamHandlers): () => void {
    if (this.currentState === 'closed') throw new Error('The stream client is closed.');
    const id = `s${this.nextId++}`;
    const stream: ActiveStream = { request, handlers, resume: new ResumePoint() };
    this.streams.set(id, stream);
    clearTimeout(this.idleTimer);
    if (this.currentState === 'open') this.sendSubscribe(id, stream);
    else if (this.currentState === 'idle') this.connect('connecting');
    return () => {
      if (!this.streams.delete(id)) return;
      if (this.currentState === 'open') {
        this.connection?.send(encodeClientMessage({ v: 1, type: 'unsubscribe', id }));
      }
      this.closeWhenIdle();
    };
  }

  /** Tries again now instead of waiting for the next attempt. */
  reconnectNow(): void {
    if (this.currentState !== 'reconnecting' || this.connection) return;
    clearTimeout(this.retryTimer);
    this.connect('reconnecting');
  }

  /** Stops everything. The client cannot be used again. */
  close(): void {
    this.streams.clear();
    this.disconnect();
    this.setState('closed');
    this.listeners.clear();
  }

  private connect(state: ConnectionState): void {
    this.setState(state);
    // Handlers from a connection that has been replaced must do nothing.
    let current = true;
    const connection = this.options.transport({
      onOpen: () => {
        if (!current) return;
        this.setState('open');
        for (const [id, stream] of this.streams) this.sendSubscribe(id, stream);
      },
      onMessage: (data) => current && this.receive(data),
      onClose: () => {
        if (!current) return;
        current = false;
        this.connection = null;
        this.retryLater();
      },
    });
    this.connection = {
      send: (data) => connection.send(data),
      close: () => {
        current = false;
        connection.close();
      },
    };
  }

  private disconnect(): void {
    clearTimeout(this.retryTimer);
    clearTimeout(this.idleTimer);
    this.connection?.close();
    this.connection = null;
    this.attempts = 0;
  }

  private retryLater(): void {
    if (this.streams.size === 0) {
      this.disconnect();
      this.setState('idle');
      return;
    }
    const { minDelay, maxDelay, random } = this.options;
    const ceiling = Math.min(maxDelay, minDelay * 2 ** this.attempts++);
    // Half fixed and half random, so many tabs do not return at the same moment.
    const delay = ceiling / 2 + (ceiling / 2) * random();
    this.setState('reconnecting');
    this.retryTimer = setTimeout(() => this.connect('reconnecting'), delay);
  }

  private closeWhenIdle(): void {
    if (this.streams.size > 0) return;
    clearTimeout(this.idleTimer);
    this.idleTimer = setTimeout(() => {
      this.disconnect();
      this.setState('idle');
    }, this.options.idleDelay);
  }

  private sendSubscribe(id: string, stream: ActiveStream): void {
    const { target, tail, since, previous } = stream.request;
    const resumeFrom = stream.resume.since;
    stream.resume.resume();
    const start = resumeFrom ?? since;
    this.connection?.send(
      encodeClientMessage({
        v: 1,
        type: 'subscribe',
        id,
        target,
        ...(resumeFrom === undefined && tail !== undefined ? { tail } : {}),
        ...(start !== undefined ? { since: start } : {}),
        ...(previous ? { previous } : {}),
      }),
    );
  }

  private receive(data: string): void {
    let message: ServerMessage | null;
    try {
      message = decodeServerMessage(data);
    } catch (error) {
      console.error('PodStory ignored a broken stream message.', error);
      return;
    }
    if (!message) return;
    // The server really works, so the next drop starts with a short delay again.
    // Resetting on open alone would hammer a server that accepts and then closes.
    this.attempts = 0;
    const stream = this.streams.get(message.id);
    if (!stream) return;
    switch (message.type) {
      case 'lines': {
        const lines = stream.resume.accept(message.lines);
        if (lines.length > 0) stream.handlers.onLines(lines);
        break;
      }
      case 'gap':
        stream.handlers.onGap?.(message.skipped);
        break;
      case 'end':
        this.streams.delete(message.id);
        stream.handlers.onEnd?.(message.reason);
        this.closeWhenIdle();
        break;
      case 'error':
        this.streams.delete(message.id);
        stream.handlers.onError?.(message.code, message.message);
        this.closeWhenIdle();
        break;
    }
  }

  private setState(state: ConnectionState): void {
    if (state === this.currentState) return;
    this.currentState = state;
    for (const listener of [...this.listeners]) listener(state);
  }
}
