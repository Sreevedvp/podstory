# PodStory stream protocol, version 1

One WebSocket per browser tab carries every live log. Each frame is a text frame
holding exactly one JSON object. Every object has `v` (always `1`) and `type`.

`examples/` is the executable part of this contract. The Go and TypeScript test
suites both read it, so changing a message means changing an example, and both
sides have to agree.

- `examples/client/`: valid messages from the browser
- `examples/server/`: valid messages from the server
- `examples/invalid/`: client messages the server must reject

## Browser to server

### `subscribe`

| Field | Type | Notes |
| --- | --- | --- |
| `id` | string, 1 to 64 characters | Chosen by the browser, unique on this connection |
| `target` | object | `namespace` and `pod` are required, `container` is optional when the pod has only one |
| `tail` | integer, 0 to 10000, optional | Existing lines to send first. Absent means the server default |
| `since` | RFC 3339 time, optional | Send lines from this time on |
| `previous` | boolean, optional | Read the previous run of the container. Such a stream ends by itself |

### `unsubscribe`

Carries only `id`. The server stops the stream and sends nothing more for it, not
even `end`. An unknown `id` is ignored, because the stream may just have ended.

## Server to browser

| Type | Fields | Meaning |
| --- | --- | --- |
| `lines` | `id`, `lines[]` | Log lines in order. Each has `ts` (RFC 3339, UTC), `text`, and `truncated: true` if it was cut |
| `gap` | `id`, `skipped` | This many lines were dropped at this position because the browser was too slow |
| `end` | `id`, `reason` | A stream that was open has stopped. Final |
| `error` | `id`, `code`, `message` | A stream could not be opened. Final. `id` is empty if the message was unreadable |

`ts` is empty when the source gave no timestamp.

End reasons: `completed`, `grant_expired`, `grant_revoked`, `session_ended`,
`access_check_failed`, `source_error`.

Error codes: `bad_request`, `forbidden`, `not_found`, `too_many_streams`,
`unavailable`.

`forbidden` is sent before the server looks at the cluster, so it never reveals
whether a pod exists.

## Rules for both sides

- Ignore unknown fields. Browsers also ignore unknown message types and unknown
  end reasons, so the server can add them within version 1.
- Text is untrusted. Render it as text and never as HTML.
- `text` may hold ANSI escape sequences. It never holds a line break.

## Reconnecting

After the socket drops, the browser opens a new one and subscribes again with
`since` set to the last timestamp it received, and without `tail`. Kubernetes
applies `since` with one-second precision, so the server may resend lines from
that second. The browser removes those it already has, comparing both timestamp
and text, and counting repeats so that genuinely repeated lines survive.
