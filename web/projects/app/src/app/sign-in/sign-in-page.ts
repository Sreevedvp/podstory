import { Component, computed, input } from '@angular/core';

const PROBLEMS: Readonly<Record<string, string>> = {
  provider_unavailable: 'The login service cannot be reached right now. Try again in a moment.',
  refused: 'The login service did not let you in. Try again, or ask your admin.',
  expired: 'That login took too long or started in another tab. Try again.',
  failed: 'The login could not be finished. Try again.',
};

@Component({
  selector: 'app-sign-in-page',
  template: `
    <main>
      <h1>PodStory</h1>
      <p>Read live logs from the namespaces you have been given.</p>
      @if (problem(); as problem) {
        <p class="notice" role="alert">{{ problem }}</p>
      }
      <a class="button primary" [href]="link()">Sign in</a>
    </main>
  `,
  styles: `
    :host { display: grid; min-height: 100%; place-items: center; }
    main { display: grid; justify-items: start; gap: 14px; width: min(360px, 100% - 40px); margin-bottom: 12vh; }
    p { color: var(--quiet); font-size: 16px; }
    .notice { width: 100%; color: var(--red); font-size: 14px; }
    .button { margin-top: 6px; padding: 8px 20px; font-size: 15px; }
  `,
})
export class SignInPage {
  readonly error = input<string>();
  readonly return = input<string>();

  protected readonly problem = computed(() => {
    const code = this.error();
    return code === undefined ? '' : (PROBLEMS[code] ?? PROBLEMS['failed']);
  });
  protected readonly link = computed(
    () => `/auth/login?return=${encodeURIComponent(this.return() ?? '/logs')}`,
  );
}
