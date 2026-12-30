# @podstory/core

Log parsing, a bounded buffer, search and a reconnecting stream client for
PodStory. It has no dependencies and works with any framework or none.

```ts
import { LogStore, StreamClient, webSocketTransport } from '@podstory/core';

const store = new LogStore({ capacity: 10_000 });
const client = new StreamClient({ transport: webSocketTransport('/podstory/stream') });

const stop = client.subscribe(
  { target: { namespace: 'payments', pod: 'api-7d9', container: 'api' }, tail: 200 },
  {
    onLines: (lines) => store.enqueueLines(lines),
    onGap: (skipped) => store.enqueueGap(skipped),
    onEnd: (reason) => console.log('ended:', reason),
    onError: (code, message) => console.log(code, message),
  },
);

// Once per frame: take everything that arrived, then draw the visible rows.
if (store.flush()) draw(store.slice(firstRow, lastRow));
```

- `enqueueLines` only queues. `flush` parses and stores, so you choose when the work happens.
- The buffer and the queue are both limited to `capacity`. The oldest lines go first.
- After a dropped connection the client resumes from the last timestamp and removes repeats.
- Log text is untrusted. Put it on the page with `textContent`, never `innerHTML`.

`@podstory/core/testing` has `fakeStreamTransport()`, which speaks the same
protocol and invents 1,000 lines a second.
