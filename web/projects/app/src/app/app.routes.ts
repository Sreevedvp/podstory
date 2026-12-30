import { Routes } from '@angular/router';

export const routes: Routes = [
  { path: 'logs', title: 'Logs | PodStory', loadComponent: () => import('./logs/logs-page').then((m) => m.LogsPage) },
  { path: '**', redirectTo: 'logs' },
];
