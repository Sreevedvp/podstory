import { Routes } from '@angular/router';

export const routes: Routes = [
  { path: 'logs', title: 'Logs | PodStory', loadComponent: () => import('./logs/logs-page').then((m) => m.LogsPage) },
  {
    path: 'sign-in',
    title: 'Sign in | PodStory',
    loadComponent: () => import('./sign-in/sign-in-page').then((m) => m.SignInPage),
  },
  { path: '**', redirectTo: 'logs' },
];
