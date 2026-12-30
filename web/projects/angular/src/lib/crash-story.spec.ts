import { TestBed } from '@angular/core/testing';
import type { CrashStoryData } from '@podstory/core';
import { CrashStory } from './crash-story';

const story: CrashStoryData = {
  namespace: 'payments', pod: 'api-1', container: 'api', restarts: 2, state: { kind: 'waiting' },
  cause: { rule: 'exit_code', title: 'The app exited with code 1', detail: 'See its last lines.', certainty: 'exit_confirmed', evidence: [{ label: 'Exit code', value: '1' }] },
  log: { run: 'previous', lines: [{ ts: '2026-12-30T15:30:00Z', text: '\u001b[31mERROR\u001b[0m <b>bold</b>' }] },
  events: [{ type: 'Warning', reason: 'BackOff', message: '<i>again</i>', object: 'Pod/api-1', count: 5, lastSeen: '2026-12-30T15:30:01Z' }],
};

describe('CrashStory', () => {
  function show(data: CrashStoryData): HTMLElement {
    const fixture = TestBed.createComponent(CrashStory);
    fixture.componentRef.setInput('story', data);
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }

  it('shows cause, certainty, evidence, log and events', () => {
    const page = show(story);
    expect(page.querySelector('h2')?.textContent).toBe('The app exited with code 1');
    expect(page.querySelector('.certainty')?.textContent).toBe('Exit confirmed, cause unknown');
    expect(page.querySelector('dl')?.textContent).toContain('Exit code1');
    expect(page.querySelector('.row')?.getAttribute('data-level')).toBe('error');
    expect(page.querySelector('li')?.textContent).toContain('5 times');
    expect(page.querySelector('.row b, li i')).toBeNull();
  });

  it('explains what is missing', () => {
    const page = show({ ...story, log: { lines: [], note: 'It never started.' }, events: [], eventsNote: 'No events any more.' });
    expect(page.textContent).toContain('It never started.');
    expect(page.textContent).toContain('No events any more.');
  });

  it('does not claim more than it knows when the certainty is new', () => {
    const page = show({ ...story, cause: { ...story.cause, certainty: 'later' } });
    expect(page.querySelector('.certainty')?.textContent).toBe('Cause unknown');
  });
});
