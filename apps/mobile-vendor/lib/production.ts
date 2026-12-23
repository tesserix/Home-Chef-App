// Public version checks also run before the vendor has a session.
export function publicApi(base: string) {
  return base.replace(/\/bff\/api\/v1\/?$/, '/api/v1');
}

export function showDeveloperTools(base: string) {
  return /^https?:\/\/(?:localhost|127\.0\.0\.1|vendors\.dev\.fe3dr\.com)(?::\d+)?\//.test(base);
}
