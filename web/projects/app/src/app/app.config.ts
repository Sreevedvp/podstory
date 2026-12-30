import { provideHttpClient, withInterceptors } from '@angular/common/http';
import { ApplicationConfig, provideBrowserGlobalErrorListeners } from '@angular/core';
import { provideRouter, withComponentInputBinding } from '@angular/router';
import { providePodStory } from '@podstory/angular';
import { routes } from './app.routes';
import { sendCsrfToken, signInWhenNeeded } from './shared/session';

export const appConfig: ApplicationConfig = {
  providers: [
    provideBrowserGlobalErrorListeners(),
    provideRouter(routes, withComponentInputBinding()),
    provideHttpClient(withInterceptors([sendCsrfToken, signInWhenNeeded])),
    providePodStory({ streamUrl: '/api/stream' }),
  ],
};
