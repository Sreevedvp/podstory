import { Component, inject, signal } from '@angular/core';
import { RouterLink, RouterLinkActive } from '@angular/router';
import { Session } from './session';
import { MAX_WIDTH, MIN_WIDTH, Sidebar } from './sidebar';

/**
 * The frame around every page: a sidebar with the main navigation, and the page.
 * Put a page's own sidebar content in an element with the attribute "side".
 */
@Component({
  selector: 'app-shell',
  imports: [RouterLink, RouterLinkActive],
  template: `
    <aside [attr.aria-label]="'Sidebar'">
      <div class="top">
        <a class="name" routerLink="/logs">PodStory</a>
        <button
          type="button"
          class="collapse"
          [attr.aria-expanded]="!sidebar.collapsed()"
          [attr.aria-label]="sidebar.collapsed() ? 'Show sidebar' : 'Hide sidebar'"
          [title]="sidebar.collapsed() ? 'Show sidebar' : 'Hide sidebar'"
          (click)="sidebar.collapsed.set(!sidebar.collapsed())"
        >
          <svg viewBox="0 0 16 16" aria-hidden="true"><rect x="2" y="3" width="12" height="10" rx="1.5" /><path d="M6.5 3v10" /></svg>
        </button>
      </div>
      <nav aria-label="Main">
        <a routerLink="/logs" routerLinkActive="current" ariaCurrentWhenActive="page" title="Logs">
          <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M2.5 3.5h11M2.5 6.5h8M2.5 9.5h11M2.5 12.5h5" /></svg>
          <span>Logs</span>
        </a>
        <a routerLink="/access" routerLinkActive="current" ariaCurrentWhenActive="page" title="Access">
          <svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="5" cy="8" r="2.8" /><path d="M7.8 8h6M11.5 8v2.5" /></svg>
          <span>Access</span>
        </a>
        @if (session.me()?.manages?.length) {
          <a routerLink="/audit" routerLinkActive="current" ariaCurrentWhenActive="page" title="Audit">
            <svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="5.5" /><path d="M8 5v3.2l2 1.3" /></svg>
            <span>Audit</span>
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
      @if (!sidebar.collapsed()) {
        <div
          class="handle"
          role="separator"
          tabindex="0"
          aria-orientation="vertical"
          aria-label="Width of the sidebar"
          title="Drag to resize. Double-click to reset."
          [attr.aria-valuenow]="sidebar.width()"
          [attr.aria-valuemin]="min"
          [attr.aria-valuemax]="max"
          [class.dragging]="dragging()"
          (pointerdown)="startDrag($event)"
          (pointermove)="drag($event)"
          (pointerup)="dragging.set(false)"
          (pointercancel)="dragging.set(false)"
          (dblclick)="sidebar.reset()"
          (keydown)="onKey($event)"
        ></div>
      }
    </aside>
    <main><ng-content /></main>
  `,
  styleUrl: './shell.css',
  host: { '[class.collapsed]': 'sidebar.collapsed()', '[style.--side-width.px]': 'sidebar.width()' },
})
export class Shell {
  protected readonly session = inject(Session);
  protected readonly sidebar = inject(Sidebar);
  protected readonly dragging = signal(false);
  protected readonly min = MIN_WIDTH;
  protected readonly max = MAX_WIDTH;

  protected startDrag(event: PointerEvent): void {
    // The handle keeps receiving the pointer when it moves over the page.
    (event.target as HTMLElement).setPointerCapture(event.pointerId);
    this.dragging.set(true);
    event.preventDefault();
  }

  protected drag(event: PointerEvent): void {
    if (this.dragging()) this.sidebar.resize(event.clientX);
  }

  protected onKey(event: KeyboardEvent): void {
    const step = event.shiftKey ? 64 : 16;
    if (event.key === 'ArrowLeft') this.sidebar.resize(this.sidebar.width() - step);
    else if (event.key === 'ArrowRight') this.sidebar.resize(this.sidebar.width() + step);
    else if (event.key === 'Home') this.sidebar.resize(MIN_WIDTH);
    else if (event.key === 'End') this.sidebar.resize(MAX_WIDTH);
    else return;
    event.preventDefault();
  }
}
