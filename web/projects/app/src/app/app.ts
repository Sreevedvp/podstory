import { Component } from '@angular/core';
import { RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';

@Component({
  selector: 'app-root',
  imports: [RouterLink, RouterLinkActive, RouterOutlet],
  template: `
    <header>
      <a class="name" routerLink="/logs">PodStory</a>
      <nav aria-label="Main">
        <a routerLink="/logs" routerLinkActive="current" ariaCurrentWhenActive="page">Logs</a>
      </nav>
    </header>
    <main><router-outlet /></main>
  `,
  styleUrl: './app.css',
})
export class App {}
