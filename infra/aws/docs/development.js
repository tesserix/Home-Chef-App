/* global SwaggerUIBundle, SwaggerUIStandalonePreset */
'use strict';
SwaggerUIBundle({
  url: './openapi.json', dom_id: '#swagger-ui', deepLinking: true, filter: true,
  docExpansion: 'none', validatorUrl: null, withCredentials: true, persistAuthorization: false,
  presets: [SwaggerUIBundle.presets.apis, SwaggerUIStandalonePreset],
  requestInterceptor: async request => {
    const target = new URL(request.url, window.location.origin);
    if (target.origin === window.location.origin && target.pathname.startsWith('/api/v1/')) {
      target.pathname = '/bff' + target.pathname;
      request.url = target.toString();
      request.credentials = 'include';
      if (!['GET', 'HEAD', 'OPTIONS'].includes((request.method || 'GET').toUpperCase())) {
        const response = await fetch('/bff/auth/csrf', { credentials: 'include' });
        if (!response.ok) throw new Error('Enable API requests before sending this operation.');
        const data = await response.json();
        if (typeof data.csrf_token !== 'string') throw new Error('Could not initialize API request protection.');
        request.headers = { ...request.headers, 'X-CSRF-Token': data.csrf_token };
      }
    }
    return request;
  },
});
fetch('/bff/auth/session', { credentials: 'include' }).then(async response => {
  if (!response.ok) return;
  const data = await response.json();
  if (data.user?.email) document.getElementById('session-status').textContent = 'API session: ' + data.user.email;
}).catch(() => {});
