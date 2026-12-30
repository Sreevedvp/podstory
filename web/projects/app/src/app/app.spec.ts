import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { provideRouter, withComponentInputBinding } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { providePodStory } from '@podstory/angular';
import { fakeStreamTransport } from '@podstory/core/testing';
import { routes } from './app.routes';

describe('Logs page', () => {
  async function open(url: string) {
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes, withComponentInputBinding()),
        provideHttpClient(),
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
    return { http, page, settle };
  }

  it('lists pods and opens the container named in the address', async () => {
    const { http, page, settle } = await open('/logs?ns=payments&pod=api-8c9fcf4d7-6ngjw&container=api');
    http.expectOne('/api/namespaces').flush([{ name: 'orders' }, { name: 'payments', expiresAt: new Date(Date.now() + 90 * 60_000 + 5000).toISOString() }]);
    await settle();
    http.expectOne('/api/namespaces/payments/pods').flush([
      { namespace: 'payments', pod: 'api-8c9fcf4d7-6ngjw', container: 'api', node: 'w1', state: 'running', ready: true, restarts: 2 },
    ]);
    await settle();
    expect(page.querySelector('.suffix')?.textContent).toBe('-8c9fcf4d7-6ngjw');
    expect(page.querySelector('.where')?.textContent).toContain('on w1, 2 restarts');
    expect(page.querySelector('app-time-left')?.textContent).toBeDefined();
    expect(page.textContent).toContain('1 h 30 min of access left');
    expect(page.querySelector('.container[aria-current]')?.textContent).toBe('api');
    expect(page.querySelector('ps-log-viewer')).not.toBeNull();
  });

  it('says what to do without access', async () => {
    const { http, page, settle } = await open('/logs');
    http.expectOne('/api/namespaces').flush([]);
    await settle();
    expect(page.textContent).toContain('Ask the owner of a namespace');
  });

  it('shows the explanation of the server', async () => {
    const { http, page, settle } = await open('/logs');
    http.expectOne('/api/namespaces').flush({ error: { message: 'Try later.' } }, { status: 503, statusText: 'x' });
    await settle();
    expect(page.querySelector('[role=alert]')?.textContent).toBe('Try later.');
  });
});
