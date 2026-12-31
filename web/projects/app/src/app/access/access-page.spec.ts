import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { sendCsrfToken } from '../shared/session';
import { AccessPage } from './access-page';

describe('Access page', () => {
  let fixture: ComponentFixture<AccessPage>;
  let http: HttpTestingController;
  let page: HTMLElement;
  const inHours = (hours: number) => new Date(Date.now() + hours * 3_600_000).toISOString();
  const settle = async () => {
    await new Promise((resolve) => setTimeout(resolve, 5));
    // Not whenStable: it would wait for requests that the test answers later.
    fixture.detectChanges();
  };
  const set = (selector: string, value: string) => {
    const element = page.querySelector<HTMLInputElement>(selector)!;
    element.value = value;
    element.dispatchEvent(new Event(element.tagName === 'SELECT' ? 'change' : 'input'));
  };

  async function open(me: object, grants: object[]) {
    TestBed.configureTestingModule({
      providers: [provideRouter([]), provideHttpClient(withInterceptors([sendCsrfToken])), provideHttpClientTesting()],
    });
    fixture = TestBed.createComponent(AccessPage);
    http = TestBed.inject(HttpTestingController);
    page = fixture.nativeElement as HTMLElement;
    fixture.detectChanges();
    http.expectOne('/api/me').flush({ id: '1', email: 'me@example.com', admin: false, manages: [], csrfToken: 'token', ...me });
    http.expectOne('/api/grants').flush(grants);
    await settle();
  }

  it('gives access for a limited time', async () => {
    await open({ manages: [{ name: 'payments' }] }, []);
    expect(page.querySelectorAll('select')).toHaveLength(1);
    set('input[type=email]', 'alice@example.com');
    await settle();
    page.querySelector<HTMLButtonElement>('form .primary')!.click();
    await settle();
    const call = http.expectOne({ url: '/api/grants', method: 'POST' });
    expect(call.request.headers.get('X-CSRF-Token')).toBe('token');
    expect(call.request.body).toMatchObject({ email: 'alice@example.com', namespace: 'payments', role: 'viewer', daily: null });
    const hours = (Date.parse(call.request.body.expiresAt) - Date.now()) / 3_600_000;
    expect(hours).toBeCloseTo(2, 1);
    call.flush(null, { status: 201, statusText: 'Created' });
    await settle();
    expect(page.querySelector('.done')?.textContent).toContain('alice@example.com can read payments.');
  });

  it('keeps an owner from giving more time than they have', async () => {
    await open({ manages: [{ name: 'payments', expiresAt: inHours(1.5) }] }, []);
    set('input[type=email]', 'alice@example.com');
    page.querySelector<HTMLButtonElement>('form .primary')!.click();
    await settle();
    expect(page.querySelector('.error')?.textContent).toContain('Your own access ends on');
    http.expectNone({ url: '/api/grants', method: 'POST' });
  });

  it('gives access for the same hours on several days', async () => {
    await open({ manages: [{ name: 'payments' }] }, []);
    set('input[type=email]', 'alice@example.com');
    [...page.querySelectorAll<HTMLButtonElement>('.presets button')].find((b) => b.textContent === '9 to 17 for five days')!.click();
    await settle();
    expect(page.querySelector<HTMLInputElement>('.check input')?.checked).toBe(true);
    expect(page.querySelector('.hint')?.textContent).toContain('Every day 09:00 to 17:00');
    page.querySelector<HTMLButtonElement>('form .primary')!.click();
    await settle();
    const { body } = http.expectOne({ url: '/api/grants', method: 'POST' }).request;
    expect(body.daily).toEqual({ from: '09:00', to: '17:00', timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone });
    expect(new Date(body.startsAt).getHours()).toBe(9);
    expect(Math.round((Date.parse(body.expiresAt) - Date.parse(body.startsAt)) / 3_600_000)).toBe(4 * 24 + 8);
  });

  it('removes access after a second click', async () => {
    const grant = { id: 'g1', email: 'bob@example.com', namespace: 'payments', role: 'viewer', grantedBy: 'me@example.com', createdAt: inHours(-1), startsAt: inHours(-1), expiresAt: inHours(1), active: true, activeUntil: inHours(1), manageable: true };
    await open({ manages: [{ name: 'payments' }] }, [grant, { ...grant, id: 'g2', manageable: false }]);
    const buttons = page.querySelectorAll<HTMLButtonElement>('.action button');
    expect(buttons).toHaveLength(1);
    buttons[0]!.click();
    http.expectNone({ method: 'DELETE' });
    buttons[0]!.click();
    http.expectOne({ url: '/api/grants/g1', method: 'DELETE' }).flush(null);
    await settle();
    expect(page.querySelector('.done')?.textContent).toContain('bob@example.com can no longer');
  });

  it('shows people without rights only their own access', async () => {
    await open({}, []);
    expect(page.querySelector('form')).toBeNull();
    expect(page.textContent).toContain('Ask the owner of a namespace');
  });
});
