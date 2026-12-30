import { httpResource, type HttpErrorResponse, type HttpInterceptorFn } from '@angular/common/http';
import { DOCUMENT, inject, Injectable } from '@angular/core';
import { Router } from '@angular/router';
import { catchError, throwError } from 'rxjs';
import type { Namespace } from './api';

export interface Me {
  readonly id: string;
  readonly email: string;
  readonly admin: boolean;
  /** Namespaces in which this person may give access and read the audit list. */
  readonly manages: readonly Namespace[];
  readonly csrfToken: string;
}

/** Who is signed in. The server decides what they may do; this is for display. */
@Injectable({ providedIn: 'root' })
export class Session {
  private readonly document = inject(DOCUMENT);
  private readonly resource = httpResource<Me>(() => '/api/me');

  readonly me = () => (this.resource.hasValue() ? this.resource.value() : undefined);

  async signOut(): Promise<void> {
    // Not through HttpClient: a session that has ended already is fine here.
    await fetch('/auth/logout', { method: 'POST', headers: { 'X-CSRF-Token': this.me()?.csrfToken ?? '' } });
    // Loading the page anew also drops every log line that is still in memory.
    this.document.location.assign('/sign-in');
  }
}

/** Adds the token that the server wants with every change. */
export const sendCsrfToken: HttpInterceptorFn = (request, next) => {
  if (request.method === 'GET' || request.method === 'HEAD') return next(request);
  const token = inject(Session).me()?.csrfToken ?? '';
  return next(request.clone({ setHeaders: { 'X-CSRF-Token': token } }));
};

/** Sends people to the sign-in page when the server no longer knows them. */
export const signInWhenNeeded: HttpInterceptorFn = (request, next) => {
  const router = inject(Router);
  return next(request).pipe(
    catchError((error: HttpErrorResponse) => {
      // Several requests usually fail together. The first one is on its way to the
      // sign-in page already when the others arrive here.
      const navigation = router.currentNavigation();
      const target = (navigation?.finalUrl ?? navigation?.initialUrl)?.toString() ?? router.url;
      if (error.status === 401 && !target.startsWith('/sign-in')) {
        void router.navigate(['/sign-in'], { queryParams: { return: target } });
      }
      return throwError(() => error);
    }),
  );
};
