import { DatePipe } from '@angular/common';
import { Component, computed, input } from '@angular/core';
import { parseLine, type LogExcerpt } from '@podstory/core';
import { cssColor, runsOf } from './styled-text';

/** A finished piece of a log, for a few hundred lines. Use LogViewer for live ones. */
@Component({
  selector: 'ps-log-lines',
  imports: [DatePipe],
  template: `
    @if (excerpt().note; as note) {
      <p>{{ note }}</p>
    }
    @if (rows().length > 0) {
      <div class="lines" tabindex="0" role="region" aria-label="Log lines">
        @for (row of rows(); track $index) {
          <div class="row" [attr.data-level]="row.level"><span class="time" [title]="row.ts">{{ row.ts | date: 'HH:mm:ss.SSS' }}</span><span>@for (run of row.runs; track $index) {<span
            [class.bold]="run.style.bold"
            [class.dim]="run.style.dim"
            [class.underline]="run.style.underline"
            [style.color]="color(run.style.fg)"
            [style.background-color]="color(run.style.bg)"
          >{{ run.text }}</span>}</span></div>
        }
      </div>
    }
  `,
  styleUrls: ['./theme.css', './log-lines.css'],
})
export class LogLines {
  readonly excerpt = input.required<LogExcerpt>();

  protected readonly color = cssColor;
  protected readonly rows = computed(() =>
    this.excerpt().lines.map((line) => {
      const parsed = parseLine(line);
      return { ts: parsed.ts, level: parsed.level, runs: runsOf(parsed, 'formatted') };
    }),
  );
}
