import { Component, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import type { ConnectionHandlers, LineEntry, LogFormat, SubscribeMessage, Target } from '@podstory/core';
import { LogViewer } from './log-viewer';
import { providePodStory } from './provide';

class ResizeObserverStub {
  observe() {}
  disconnect() {}
}

@Component({
  imports: [LogViewer],
  template: `<ps-log-viewer
    [target]="target()"
    [(query)]="query"
    [(follow)]="follow"
    [(paused)]="paused"
    [(format)]="format"
    (lineSelected)="selected.push($event)"
  />`,
})
class Host {
  readonly target = signal<Target | readonly Target[] | null>({ namespace: 'payments', pod: 'api' });
  readonly query = signal('');
  readonly follow = signal(true);
  readonly paused = signal(false);
  readonly format = signal<LogFormat>('formatted');
  readonly selected: LineEntry[] = [];
}

describe('LogViewer', () => {
  let fixture: ComponentFixture<Host>;
  let host: Host;
  let page: HTMLElement;
  let sent: SubscribeMessage[];
  let server: ConnectionHandlers;

  const nextFrame = async () => {
    await new Promise((resolve) => requestAnimationFrame(resolve));
    await fixture.whenStable();
  };
  const say = (message: object) => server.onMessage(JSON.stringify({ v: 1, id: sent.at(-1)?.id, ...message }));
  const lines = async (...texts: string[]) => {
    say({ type: 'lines', lines: texts.map((text) => ({ ts: '2026-12-30T15:30:00Z', text })) });
    await nextFrame();
  };
  const rows = () => [...page.querySelectorAll('.row')];
  const texts = () => rows().map((row) => row.querySelector('.text')?.textContent ?? row.textContent);
  const button = (name: string) =>
    [...page.querySelectorAll('button')].find((b) => (b.ariaLabel ?? b.textContent)?.trim() === name)!;
  const press = async (key: string) => {
    page.querySelector('.viewport')!.dispatchEvent(new KeyboardEvent('keydown', { key }));
    await fixture.whenStable();
  };

  beforeEach(async () => {
    vi.stubGlobal('ResizeObserver', ResizeObserverStub);
    sent = [];
    TestBed.configureTestingModule({
      imports: [Host],
      providers: [
        providePodStory({
          streamUrl: '/unused',
          capacity: 1000,
          transport: (handlers) => {
            server = handlers;
            return { send: (data) => void sent.push(JSON.parse(data)), close: () => {} };
          },
        }),
      ],
    });
    fixture = TestBed.createComponent(Host);
    host = fixture.componentInstance;
    page = fixture.nativeElement as HTMLElement;
    await fixture.whenStable();
    server.onOpen();
    await fixture.whenStable();
  });

  it('subscribes to the target and shows its lines', async () => {
    expect(sent).toEqual([
      { v: 1, type: 'subscribe', id: 's1', target: { namespace: 'payments', pod: 'api' }, tail: 200 },
    ]);
    await lines('one', '\u001b[31mtwo\u001b[0m');
    expect(texts()).toEqual(['one', 'two']);
    const red = rows()[1].querySelector<HTMLElement>('.text span')!;
    expect(red.style.color).toBe('var(--ps-ansi-1)');
    expect(page.querySelector('.status')?.textContent).toContain('Live');
  });

  it('merges several containers in order of time and labels each line', async () => {
    host.target.set([
      { namespace: 'payments', pod: 'api-7d9-abcde', container: 'api' },
      { namespace: 'payments', pod: 'api-7d9-fghij', container: 'api' },
    ]);
    await fixture.whenStable();
    const [first, second] = sent.slice(-2).map((message) => message.id);
    const line = (second: string, text: string) => ({ ts: `2026-12-30T15:30:${second}Z`, text });
    say({ type: 'lines', id: first, lines: [line('01', 'one'), line('03', 'three')] });
    say({ type: 'lines', id: second, lines: [line('02', 'two')] });
    await new Promise((resolve) => setTimeout(resolve, 450));
    await nextFrame();
    expect(rows().map((row) => row.querySelector('.source')?.textContent)).toEqual(['abcde', 'fghij', 'abcde']);
    expect(texts()).toEqual(['one', 'two', 'three']);

    say({ type: 'end', id: first, reason: 'completed' });
    await fixture.whenStable();
    expect(page.querySelector('.sources li')?.textContent).toContain('End of log');
    expect(page.querySelector('.status')?.textContent).toContain('Live');
    say({ type: 'end', id: second, reason: 'completed' });
    await fixture.whenStable();
    expect(page.querySelector('.status')?.textContent).toContain('End of log');
  });

  it('never turns log text into HTML', async () => {
    await lines('<img src=x onerror=alert(1)>', '{"msg":"<b>bold</b>","x":"<script>"}');
    expect(page.querySelector('.viewport img, .viewport b, .viewport script')).toBeNull();
    expect(texts()).toEqual(['<img src=x onerror=alert(1)>', '<b>bold</b> x=<script>']);
  });

  it('draws only the rows that fit', async () => {
    await lines(...Array.from({ length: 900 }, (_, i) => `line ${i}`));
    expect(rows().length).toBeLessThan(60);
    expect(texts().at(-1)).toBe('line 899');
    expect(page.querySelector<HTMLElement>('.sizer')?.style.height).toBe('18000px');
  });

  it('opens another stream only when the target really changes', async () => {
    await lines('old');
    host.target.set({ namespace: 'payments', pod: 'api' });
    await fixture.whenStable();
    expect(sent).toHaveLength(1);
    host.target.set({ namespace: 'payments', pod: 'worker' });
    await fixture.whenStable();
    expect(sent.slice(1).map((m) => [m.type, m.id])).toEqual([['unsubscribe', 's1'], ['subscribe', 's2']]);
    expect(rows()).toHaveLength(0);
    host.target.set(null);
    await fixture.whenStable();
    expect(sent.at(-1)).toMatchObject({ type: 'unsubscribe', id: 's2' });
  });

  it('highlights matches and moves between them', async () => {
    await lines('alpha', 'beta', 'alphabet');
    host.query.set('ALPHA');
    await fixture.whenStable();
    expect([...page.querySelectorAll('.match')].map((e) => e.textContent)).toEqual(['alpha', 'alpha']);
    expect(page.querySelector('.count')?.textContent).toContain('2 matching');
    button('Next match').click();
    await fixture.whenStable();
    expect(host.follow()).toBe(false);
    expect(page.querySelector('.count')?.textContent).toContain('1 of 2');
    button('Previous match').click();
    await fixture.whenStable();
    expect(page.querySelector('.count')?.textContent).toContain('2 of 2');
  });

  it('reports a broken regular expression', async () => {
    button('Regular expression').click();
    host.query.set('(');
    await fixture.whenStable();
    expect(page.querySelector('.count')?.textContent).toContain('Invalid expression');
  });

  it('holds lines back while paused', async () => {
    await lines('before');
    await press(' ');
    expect(host.paused()).toBe(true);
    await lines('during', 'also during');
    expect(texts()).toEqual(['before']);
    expect(page.querySelector('.status')?.textContent).toContain('2 new lines waiting');
    host.paused.set(false);
    await fixture.whenStable();
    await nextFrame();
    expect(texts()).toEqual(['before', 'during', 'also during']);
  });

  it('works with the keyboard', async () => {
    await lines('one', 'two', 'three');
    await press('Home');
    await press('ArrowDown');
    expect(page.querySelector('.row.active .text')?.textContent).toBe('two');
    expect(page.querySelector('.viewport')?.getAttribute('aria-activedescendant')).toBe(
      page.querySelector('.row.active')?.id,
    );
    await press('Enter');
    expect(host.selected.map((entry) => entry.plain)).toEqual(['two']);
    expect(host.follow()).toBe(false);
    await press('f');
    expect(host.follow()).toBe(true);
    await press('ArrowUp');
    expect(host.follow()).toBe(false);
    await press('End');
    expect(host.follow()).toBe(true);
  });

  it('does not take its own late scroll event for the user returning to the end', async () => {
    await lines(...Array.from({ length: 100 }, (_, i) => `line ${i}`));
    const viewport = page.querySelector<HTMLElement>('.viewport')!;
    expect(viewport.scrollTop).toBeGreaterThan(0);
    Object.defineProperty(viewport, 'scrollHeight', { value: 2000 });
    Object.defineProperty(viewport, 'clientHeight', { value: 600 });
    await press('ArrowUp');
    viewport.dispatchEvent(new Event('scroll'));
    expect(host.follow()).toBe(false);
    viewport.scrollTop = 1000;
    viewport.dispatchEvent(new Event('scroll'));
    viewport.scrollTop = 1400;
    viewport.dispatchEvent(new Event('scroll'));
    expect(host.follow()).toBe(true);
  });

  it('switches JSON lines between formatted and raw', async () => {
    await lines('{"msg":"hi","id":4}');
    expect(texts()).toEqual(['hi id=4']);
    button('Raw').click();
    await fixture.whenStable();
    expect(texts()).toEqual(['{"msg":"hi","id":4}']);
  });

  it('shows skipped lines and why a stream stopped, then retries', async () => {
    await lines('one');
    say({ type: 'gap', skipped: 1200 });
    say({ type: 'end', reason: 'grant_expired' });
    await nextFrame();
    expect(rows()[1].textContent).toContain('1,200 lines skipped');
    expect(page.querySelector('.status')?.textContent).toContain('Your access has expired');
    button('Try again').click();
    await fixture.whenStable();
    expect(sent.at(-1)).toMatchObject({ type: 'subscribe', id: 's2' });
  });

  it('shows why a stream was refused', async () => {
    say({ type: 'error', code: 'forbidden', message: 'You do not have access.' });
    await fixture.whenStable();
    expect(page.querySelector('.status')?.textContent).toContain('You do not have access.');
  });
});
