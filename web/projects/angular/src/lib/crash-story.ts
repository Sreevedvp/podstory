import { DatePipe, DecimalPipe } from '@angular/common';
import { Component, computed, input } from '@angular/core';
import type { CrashStoryData } from '@podstory/core';
import { LogLines } from './log-lines';

const CERTAINTY: Readonly<Record<string, string>> = {
  confirmed: 'Confirmed by Kubernetes',
  likely: 'Likely',
  exit_confirmed: 'Exit confirmed, cause unknown',
  unknown: 'Cause unknown',
  none: 'No problem found',
};

/** Shows why a container stopped or does not start, with the evidence. */
@Component({
  selector: 'ps-crash-story',
  imports: [DatePipe, DecimalPipe, LogLines],
  templateUrl: './crash-story.html',
  styleUrls: ['./theme.css', './crash-story.css'],
})
export class CrashStory {
  readonly story = input.required<CrashStoryData>();

  protected readonly certainty = computed(() => CERTAINTY[this.story().cause.certainty] ?? 'Cause unknown');
  protected readonly logTitle = computed(() =>
    this.story().log.run === 'previous' ? 'Last lines before it stopped' : 'Last lines',
  );
}
