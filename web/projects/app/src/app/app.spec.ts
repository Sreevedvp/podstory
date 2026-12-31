import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, withComponentInputBinding } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { providePodStory } from '@podstory/angular';
import { fakeStreamTransport } from '@podstory/core/testing';
import { routes } from './app.routes';
import { signInWhenNeeded } from './shared/session';

describe('Logs page', () => {
  async function open(url: string, signedIn = true) {
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, withComponentInputBinding()),
        provideHttpClient(withInterceptors([signInWhenNeeded])),
        provideHttpClientTesting(),
        providePodStory({ streamUrl: '/unused', transport: fakeStreamTransport({ linesPerSecond: 1 }) }),
      ],
    });
    const harness = await RouterTestingHarness.create(url);
    const http = TestBed.inject(HttpTestingController);
    const page = harness.routeNativeElement!;
    const settle = async () => {
      await new Promise((resolve) => setTimeout(resolve, 10));
      harness.detectChanges();
    };
    const me = http.expectOne('/api/me');
    if (signedIn) me.flush({ id: '1', email: 'alice@example.com', admin: false, manages: [], csrfToken: 't' });
    else me.flush({}, { status: 401, statusText: 'x' });
    return { http, page, settle, harness };
  }

  it('lists pods and opens the container named in the address', async () => {
    const { http, page, settle } = await open('/logs?ns=payments&log=api-8c9fcf4d7-6ngjw/api');
    http.expectOne('/api/namespaces').flush([{ name: 'orders' }, { name: 'payments', expiresAt: new Date(Date.now() + 90 * 60_000 + 5000).toISOString() }]);
    await settle();
    http.expectOne('/api/namespaces/payments/pods').flush([
      { namespace: 'payments', pod: 'api-8c9fcf4d7-6ngjw', container: 'api', node: 'w1', state: 'running', ready: true, restarts: 2 },
    ]);
    await settle();
    expect(page.querySelector('h1')?.textContent).toBe('api-8c9fcf4d7-6ngjw');
    expect(page.querySelector('dl')?.textContent).toMatch(/Running.*w1.*Restarts2/);
    expect(page.textContent).toContain('1 h 30 min of access left');
    expect(page.querySelector('.pod.chosen .open')?.textContent).toBe('api-8c9fcf4d7-6ngjw');
    expect(page.querySelector('ps-log-viewer')).not.toBeNull();
  });

  it('opens every pod of a workload, together or side by side', async () => {
    const { http, page, settle } = await open('/logs?ns=payments');
    http.expectOne('/api/namespaces').flush([{ name: 'payments' }]);
    await settle();
    const pod = (id: string, container: string) => ({
      namespace: 'payments', pod: `api-8c9fcf4d7-${id}`, container, state: 'running', ready: true, restarts: 0,
    });
    http.expectOne('/api/namespaces/payments/pods').flush([
      pod('6ngjw', 'api'), pod('6ngjw', 'proxy'), pod('wstms', 'api'), pod('wstms', 'proxy'),
    ]);
    await settle();
    page.querySelector<HTMLButtonElement>('.all')!.click();
    await settle();
    expect(page.querySelector('h1')?.textContent).toBe('2 containers');
    expect([...page.querySelectorAll('.sources li')].map((e) => e.textContent?.trim())).toEqual(['6ngjw', 'wstms']);
    [...page.querySelectorAll<HTMLButtonElement>('.switch button')][1]!.click();
    await settle();
    expect(page.querySelectorAll('ps-log-viewer')).toHaveLength(2);
    page.querySelector<HTMLInputElement>('.pod.chosen input')!.click();
    await settle();
    expect(page.querySelector('h1')?.textContent).toBe('api-8c9fcf4d7-wstms');
  });

  it('keeps the page in place when the lists are loaded again', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
    try {
      const { http, page, settle } = await open('/logs?ns=payments&log=api-1/api');
      const pods = [{ namespace: 'payments', pod: 'api-1', container: 'api', state: 'running', ready: true, restarts: 0 }];
      http.expectOne('/api/namespaces').flush([{ name: 'payments' }]);
      await settle();
      http.expectOne('/api/namespaces/payments/pods').flush(pods);
      await settle();
      const tree = page.querySelector('app-pod-tree');
      const viewer = page.querySelector('ps-log-viewer');
      expect(tree).not.toBeNull();

      vi.advanceTimersByTime(30_000);
      await settle();
      http.expectOne('/api/namespaces').flush([{ name: 'payments' }]);
      await settle();
      // One request at most: the regular one, not another because of the new list.
      const again = http.match('/api/namespaces/payments/pods').filter((call) => !call.cancelled);
      expect(again).toHaveLength(1);
      expect(page.querySelector('app-pod-tree')).toBe(tree);
      again[0]!.flush(pods);
      await settle();
      expect(page.querySelector('app-pod-tree')).toBe(tree);
      expect(page.querySelector('ps-log-viewer')).toBe(viewer);
    } finally {
      vi.useRealTimers();
    }
  });

  it('says what to do without access', async () => {
    const { http, page, settle } = await open('/logs');
    http.expectOne('/api/namespaces').flush([]);
    await settle();
    expect(page.textContent).toContain('Ask the owner of a namespace');
  });

  it('asks people to sign in, and remembers where they were', async () => {
    const { http, settle, harness } = await open('/logs?ns=payments&log=api-1/api', false);
    http.expectOne('/api/namespaces').flush({}, { status: 401, statusText: 'x' });
    await settle();
    await settle();
    const link = harness.routeNativeElement!.querySelector('a')!.getAttribute('href')!;
    expect(new URL(link, 'http://x').searchParams.get('return')).toBe('/logs?ns=payments&log=api-1%2Fapi');
  });

  it('shows the explanation of the server', async () => {
    const { http, page, settle } = await open('/logs');
    http.expectOne('/api/namespaces').flush({ error: { message: 'Try later.' } }, { status: 503, statusText: 'x' });
    await settle();
    expect(page.querySelector('[role=alert]')?.textContent).toBe('Try later.');
  });
});
