import type { ClientMessage, ServerMessage, WireLine } from './protocol.js';
import type { Transport } from './transport.js';

export interface FakeStreamOptions {
  /** Lines per second for each stream. */
  readonly linesPerSecond?: number;
  /** How often a batch is sent, in milliseconds. */
  readonly interval?: number;
  /** Makes the text of line n. */
  readonly line?: (n: number) => string;
}

/**
 * A server that lives in the browser: it speaks the real protocol and invents
 * the log lines. Use it for demos, component tests and load checks.
 */
export function fakeStreamTransport(options: FakeStreamOptions = {}): Transport {
  const rate = options.linesPerSecond ?? 1000;
  const interval = options.interval ?? 50;
  const makeLine = options.line ?? sampleLine;

  return (handlers) => {
    const timers = new Map<string, ReturnType<typeof setInterval>>();
    let open = true;
    const send = (message: ServerMessage) => open && handlers.onMessage(JSON.stringify(message));
    queueMicrotask(() => open && handlers.onOpen());

    const start = (id: string, tail: number) => {
      const began = Date.now();
      const existing = Array.from({ length: tail }, (_, n) => wireLine(began - tail + n, makeLine(n)));
      if (existing.length > 0) send({ v: 1, type: 'lines', id, lines: existing });
      let sent = 0;
      // Counting from elapsed time keeps the rate right when timers are late.
      const tick = () => {
        const now = Date.now();
        const due = Math.floor(((now - began) * rate) / 1000);
        const lines: WireLine[] = [];
        while (sent < due) lines.push(wireLine(now, makeLine(tail + sent++)));
        if (lines.length > 0) send({ v: 1, type: 'lines', id, lines });
      };
      timers.set(id, setInterval(tick, interval));
    };
    const stop = (id: string) => {
      clearInterval(timers.get(id));
      timers.delete(id);
    };

    return {
      send: (data) => {
        const message = JSON.parse(data) as ClientMessage;
        if (message.type === 'subscribe') start(message.id, message.tail ?? 0);
        else stop(message.id);
      },
      close: () => {
        open = false;
        for (const id of [...timers.keys()]) stop(id);
      },
    };
  };
}

function wireLine(ms: number, text: string): WireLine {
  return { ts: new Date(ms).toISOString(), text };
}

/** A repeating mix of plain, colored, JSON and hostile lines. */
export function sampleLine(n: number): string {
  switch (n % 10) {
    case 1:
      return `\u001b[32mINFO\u001b[0m  request ${n} finished in \u001b[1m${(n * 7) % 90} ms\u001b[0m`;
    case 3:
      return `{"level":"info","msg":"order accepted","order":${n},"region":"eu-west"}`;
    case 5:
      return `\u001b[33mWARN\u001b[0m  retrying payment ${n}, attempt 2`;
    case 7:
      return `{"level":"error","msg":"card declined","order":${n},"code":"do_not_honor"}`;
    case 8:
      return `user agent was <img src=x onerror="alert(${n})">`;
    case 9:
      return `\u001b[31mERROR\u001b[0m connection ${n} reset by peer`;
    default:
      return `worker ${n % 4} handled message ${n}`;
  }
}
