import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  LogStore,
  StreamClient,
  type ConnectionHandlers,
  type ServerMessage,
  type SubscribeMessage,
  type WireLine,
} from '../src/index.js';
import { fakeStreamTransport } from '../src/testing.js';

class FakeServer {
  readonly connections: { handlers: ConnectionHandlers; sent: SubscribeMessage[]; closed: boolean }[] = [];
  readonly transport = (handlers: ConnectionHandlers) => {
    const connection = { handlers, sent: [] as SubscribeMessage[], closed: false };
    this.connections.push(connection);
    return {
      send: (data: string) => void connection.sent.push(JSON.parse(data)),
      close: () => void (connection.closed = true),
    };
  };
  get last() {
    return this.connections.at(-1)!;
  }
  say(message: object) {
    this.last.handlers.onMessage(JSON.stringify({ v: 1, ...message } as ServerMessage));
  }
}

const target = { namespace: 'payments', pod: 'api' };
const at = (ts: string, text = ts): WireLine => ({ ts: `2026-12-30T15:30:${ts}Z`, text });

describe('StreamClient', () => {
  let server: FakeServer;
  let client: StreamClient;
  let received: string[];
  const onLines = (lines: readonly WireLine[]) => void received.push(...lines.map((l) => l.text));

  beforeEach(() => {
    vi.useFakeTimers();
    server = new FakeServer();
    client = new StreamClient({ transport: server.transport, random: () => 1, minDelay: 100, maxDelay: 1000 });
    received = [];
  });
  afterEach(() => {
    client.close();
    vi.useRealTimers();
  });

  it('carries several streams on one connection', () => {
    client.subscribe({ target, tail: 5 }, { onLines });
    client.subscribe({ target, previous: true }, { onLines: () => received.push('other') });
    expect(client.state).toBe('connecting');
    server.last.handlers.onOpen();
    expect(server.connections).toHaveLength(1);
    expect(server.last.sent).toEqual([
      { v: 1, type: 'subscribe', id: 's1', target, tail: 5 },
      { v: 1, type: 'subscribe', id: 's2', target, previous: true },
    ]);
    server.say({ type: 'lines', id: 's1', lines: [at('00', 'mine')] });
    expect(received).toEqual(['mine']);
  });

  it('resumes after a drop without losing or repeating lines', () => {
    client.subscribe({ target, tail: 5 }, { onLines });
    server.last.handlers.onOpen();
    server.say({ type: 'lines', id: 's1', lines: [at('00', 'a'), at('01.1', 'b'), at('01.5', 'c'), at('01.5', 'c')] });
    server.last.handlers.onClose();
    expect(client.state).toBe('reconnecting');
    vi.advanceTimersByTime(100);
    server.last.handlers.onOpen();
    expect(server.last.sent).toEqual([
      { v: 1, type: 'subscribe', id: 's1', target, since: '2026-12-30T15:30:01.5Z' },
    ]);
    // The server repeats second 01, which now also holds a third "c" and a "d".
    server.say({
      type: 'lines',
      id: 's1',
      lines: [at('01.1', 'b'), at('01.5', 'c'), at('01.5', 'c'), at('01.5', 'c'), at('01.7', 'd'), at('02', 'e')],
    });
    expect(received).toEqual(['a', 'b', 'c', 'c', 'c', 'd', 'e']);
  });

  it('compares nanoseconds and uneven fractions correctly', () => {
    client.subscribe({ target }, { onLines });
    server.last.handlers.onOpen();
    server.say({ type: 'lines', id: 's1', lines: [at('01'), at('01.000000002'), at('01.000000001')] });
    server.last.handlers.onClose();
    vi.advanceTimersByTime(100);
    server.last.handlers.onOpen();
    expect(server.last.sent[0]?.since).toBe('2026-12-30T15:30:01.000000002Z');
  });

  it('waits longer after each failure and starts over once data arrives', () => {
    client.subscribe({ target }, { onLines });
    const waits: number[] = [];
    const drop = () => {
      const before = server.connections.length;
      server.last.handlers.onClose();
      let waited = 0;
      while (server.connections.length === before) {
        vi.advanceTimersByTime(50);
        waited += 50;
      }
      waits.push(waited);
    };
    for (let i = 0; i < 5; i++) drop();
    server.last.handlers.onOpen();
    drop();
    server.last.handlers.onOpen();
    server.say({ type: 'gap', id: 's1', skipped: 1 });
    drop();
    expect(waits).toEqual([100, 200, 400, 800, 1000, 1000, 100]);
  });

  it('does not restore streams that ended or were stopped', () => {
    const onEnd = vi.fn();
    const onError = vi.fn();
    client.subscribe({ target }, { onLines, onEnd });
    client.subscribe({ target }, { onLines, onError });
    const stop = client.subscribe({ target }, { onLines });
    client.subscribe({ target }, { onLines });
    server.last.handlers.onOpen();
    server.say({ type: 'end', id: 's1', reason: 'grant_expired' });
    server.say({ type: 'error', id: 's2', code: 'forbidden', message: 'No.' });
    stop();
    expect(onEnd).toHaveBeenCalledWith('grant_expired');
    expect(onError).toHaveBeenCalledWith('forbidden', 'No.');
    expect(server.last.sent.at(-1)).toEqual({ v: 1, type: 'unsubscribe', id: 's3' });
    server.last.handlers.onClose();
    vi.advanceTimersByTime(100);
    server.last.handlers.onOpen();
    expect(server.last.sent.map((m) => m.id)).toEqual(['s4']);
  });

  it('closes an unused connection after a while', () => {
    const stop = client.subscribe({ target }, { onLines });
    server.last.handlers.onOpen();
    stop();
    vi.advanceTimersByTime(4000);
    expect(server.last.closed).toBe(false);
    vi.advanceTimersByTime(1000);
    expect(server.last.closed).toBe(true);
    expect(client.state).toBe('idle');
  });

  it('survives broken frames', () => {
    const report = vi.spyOn(console, 'error').mockImplementation(() => {});
    client.subscribe({ target }, { onLines });
    server.last.handlers.onOpen();
    server.last.handlers.onMessage('{');
    server.say({ type: 'lines', id: 's1', lines: [at('00', 'fine')] });
    expect(received).toEqual(['fine']);
    expect(report).toHaveBeenCalledOnce();
    report.mockRestore();
  });
});

describe('fake stream', () => {
  it('delivers 1,000 lines a second into a bounded store', () => {
    vi.useFakeTimers();
    const store = new LogStore({ capacity: 10_000 });
    const client = new StreamClient({ transport: fakeStreamTransport() });
    return Promise.resolve()
      .then(async () => {
        client.subscribe({ target }, { onLines: (lines) => store.enqueueLines(lines) });
        await vi.advanceTimersByTimeAsync(5_000);
        store.flush();
        expect(store.length).toBe(5_000);
        await vi.advanceTimersByTimeAsync(10_000);
        store.flush();
        expect(store.length).toBe(10_000);
        expect(store.evicted).toBe(5_000);
      })
      .finally(() => {
        client.close();
        vi.useRealTimers();
      });
  });

  it('keeps up in real time with little work', async () => {
    const store = new LogStore();
    const client = new StreamClient({ transport: fakeStreamTransport() });
    client.subscribe({ target }, { onLines: (lines) => store.enqueueLines(lines) });
    await new Promise((resolve) => setTimeout(resolve, 1050));
    client.close();
    const start = performance.now();
    store.flush();
    expect(store.length).toBeGreaterThanOrEqual(950);
    // One second of logs has to fit easily inside one second.
    expect(performance.now() - start).toBeLessThan(200);
  });
});
