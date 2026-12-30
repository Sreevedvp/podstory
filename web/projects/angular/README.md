# @podstory/angular

Angular components for live Kubernetes logs and crash stories. Zoneless, signal-based, and usable
in any Angular 22 application.

## Install

```bash
npm install @podstory/core @podstory/angular
```

The packages are not on npm yet. Until then, run `npm run build && npm run pack`
in `web/` and install the two files from `web/dist/packs/`.

## Use

```ts
// app.config.ts
import { ApplicationConfig } from '@angular/core';
import { providePodStory } from '@podstory/angular';

export const appConfig: ApplicationConfig = {
  providers: [providePodStory({ streamUrl: '/podstory/stream' })],
};
```

```ts
// logs.ts
import { Component, signal } from '@angular/core';
import { LogViewer } from '@podstory/angular';
import type { LineEntry } from '@podstory/core';

@Component({
  selector: 'app-logs',
  imports: [LogViewer],
  styles: `ps-log-viewer { height: 480px; }`,
  template: `<ps-log-viewer [target]="target()" [(query)]="query" (lineSelected)="open($event)" />`,
})
export class Logs {
  readonly target = signal({ namespace: 'payments', pod: 'api-7d9', container: 'api' });
  readonly query = signal('');

  open(line: LineEntry) {
    console.log(line.ts, line.plain);
  }
}
```

The viewer fills its parent, so give it or its parent a height.

## Try it without a server

A fake stream speaks the real protocol and invents the log lines:

```ts
import { fakeStreamTransport } from '@podstory/core/testing';

providePodStory({
  streamUrl: '/unused',
  transport: fakeStreamTransport({ linesPerSecond: 1000 }),
});
```

## ps-log-viewer

| Name | Kind | Default | Purpose |
| --- | --- | --- | --- |
| `target` | input, required | | `{ namespace, pod, container? }`, a list of them to merge, or `null` for none |
| `tail` | input | `200` | Existing lines to load first |
| `since` | input | | Start at this RFC 3339 time instead of using `tail` |
| `previous` | input | `false` | Read the previous run of the container |
| `toolbar` | input | `true` | Show the controls |
| `rowHeight` | input | `20` | Height of one line in pixels |
| `query` | two-way | `''` | Search text |
| `follow` | two-way | `true` | Keep the newest line in view |
| `paused` | two-way | `false` | Freeze the view while the stream stays open |
| `format` | two-way | `'formatted'` | Show JSON lines as `'formatted'` or `'raw'` |
| `lineSelected` | output | | A line was clicked or chosen with Enter |
| `statusChange` | output | | Connecting, live, ended, and so on |

Each viewer keeps the newest 10,000 lines. Change that with `capacity` in
`providePodStory`.

## Several containers in one log

Give `target` a list, and the viewer merges the logs in order of time. Each line
gets a colored label with the part of the pod name that differs. Set
`--ps-source-0` to `--ps-source-7` on `ps-log-viewer` to change the colors.

```html
<ps-log-viewer [target]="[podA, podB, podC]" />
```

Lines that arrive much later than others, for example after a reconnect, are
added at the end and not moved back in time.

## ps-crash-story

Shows the answer of `GET /namespaces/{ns}/pods/{pod}/story`: the cause, how certain
it is, the evidence, the last lines and the events.

```ts
readonly story = httpResource<CrashStoryData>(() => '/podstory/namespaces/payments/pods/api-7d9/story');
```

```html
@if (story.hasValue()) {
  <ps-crash-story [story]="story.value()" />
}
```

`CrashStoryData` comes from `@podstory/core`. `<ps-log-lines [excerpt]="...">` shows
a finished piece of a log by itself.

## Keyboard

These work when the log has focus:

| Key | Action |
| --- | --- |
| Arrows, Page Up, Page Down, Home, End | Move between lines |
| Enter | Select the line |
| Space | Pause or continue |
| `f` | Turn follow on or off |
| `/` | Go to the search box |
| `n`, `N` | Next or previous match |

## Theme

Set any of these on the element or a parent: `--ps-background`,
`--ps-bar-background`, `--ps-text`, `--ps-muted`, `--ps-border`, `--ps-accent`,
`--ps-match`, `--ps-warn`, `--ps-error`, `--ps-font`, `--ps-font-mono`.

The default colors follow the page's `color-scheme`. To change the ANSI palette,
set `--ps-ansi-0` to `--ps-ansi-15` on `ps-log-viewer` itself.
