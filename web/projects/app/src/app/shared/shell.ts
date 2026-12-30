import { Component, inject } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { Session } from './session';

/**
 * The frame around every page: a sidebar with the main navigation, and the page.
 * Put a page's own sidebar content in an element with the attribute "side".
 */
@Component({
  selector: 'app-shell',
  imports: [RouterLink, RouterLinkActive],
  template: `
    <aside>
      <a class="name" routerLink="/logs">PodStory</a>
      <nav aria-label="Main">
        <a routerLink="/logs" routerLinkActive="current" ariaCurrentWhenActive="page">
          <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M2.5 3.5h11M2.5 6.5h8M2.5 9.5h11M2.5 12.5h5" /></svg>
          Logs
        </a>
        <a routerLink="/access" routerLinkActive="current" ariaCurrentWhenActive="page">
          <svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="5" cy="8" r="2.8" /><path d="M7.8 8h6M11.5 8v2.5" /></svg>
          Access
        </a>
        @if (session.me()?.manages?.length) {
          <a routerLink="/audit" routerLinkActive="current" ariaCurrentWhenActive="page">
            <svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="5.5" /><path d="M8 5v3.2l2 1.3" /></svg>
            Audit
          </a>
        }
      </nav>
      <div class="side"><ng-content select="[side]" /></div>
      @if (session.me(); as me) {
        <div class="account">
          <span [title]="me.email">{{ me.email || 'Signed in' }}</span>
          <button type="button" (click)="session.signOut()">Sign out</button>
        </div>
      }
    </aside>
    <main><ng-content /></main>
  `,
  styles: `
    :host { display: grid; grid-template-columns: 272px minmax(0, 1fr); height: 100%; }
    aside { display: flex; flex-direction: column; min-height: 0; padding: 14px 8px 8px; background: var(--side); }
    .side { flex: 1; min-height: 0; overflow: auto; }
    .account { display: flex; align-items: center; gap: 8px; padding: 8px 8px 0; border-top: 1px solid var(--rule); color: var(--quiet); font-size: 13px; }
    .account span { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    .account button { flex: none; padding: 3px 8px; border: 0; border-radius: 6px; background: none; color: inherit; font: inherit; cursor: pointer; }
    .account button:hover { background: var(--hover); color: var(--ink); }
    .name { display: block; padding: 4px 8px 12px; color: var(--ink); font-size: 15px; font-weight: 650; text-decoration: none; }
    nav { display: grid; gap: 1px; }
    nav a { display: flex; align-items: center; gap: 8px; padding: 4px 8px; border-radius: 6px; color: var(--quiet); font-weight: 500; text-decoration: none; }
    nav a:hover { background: var(--hover); }
    nav a.current { background: var(--chosen); color: var(--ink); }
    svg { width: 16px; height: 16px; fill: none; stroke: currentColor; stroke-width: 1.4; stroke-linecap: round; }
    main { display: flex; flex-direction: column; min-width: 0; min-height: 0; overflow: auto; }
    @media (max-width: 760px) {
      :host { grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr); }
      aside { max-height: 38dvh; border-bottom: 1px solid var(--rule); }
    }
  `,
})
export class Shell {
  protected readonly session = inject(Session);
}
