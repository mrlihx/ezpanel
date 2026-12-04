export function requestAddress(host: string, uri: string, scheme?: string) {
  if (!host || host === '-' || /^https?:\/\//i.test(uri)) return uri;
  const prefix = scheme === 'http' || scheme === 'https' ? `${scheme}://` : '';
  return `${prefix}${host}${uri.startsWith('/') ? '' : '/'}${uri}`;
}
