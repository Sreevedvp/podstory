import { Routes } from '@angular/router';

export const routes: Routes = [
  { path: 'logs', title: 'Logs | PodStory', loadComponent: () => import('./logs/logs-page').then((m) => m.LogsPage) },
  {
    path: 'access',
    title: 'Access | PodStory',
    loadComponent: () => import('./access/access-page').then((m) => m.AccessPage),
  },
  {
    path: 'audit',
    title: 'Audit | PodStory',
    loadComponent: () => import('./audit/audit-page').then((m) => m.AuditPage),
  },
  {
    path: 'sign-in',
    title: 'Sign in | PodStory',
    loadComponent: () => import('./sign-in/sign-in-page').then((m) => m.SignInPage),
  },
  { path: '**', redirectTo: 'logs' },
];
