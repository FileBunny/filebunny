// Routes live in the URL fragment (#/d/<id>), so the same links work on the
// site and in the downloadable single HTML file opened from file://. The
// fragment is never sent to the server.

export type Route =
  | { page: 'send' }
  /** sum: SHA-256 of the ciphertext (lowercase hex), checked before decrypting; '' in links from before v0.13. */
  | { page: 'download'; id: string; sum: string }
  | { page: 'delete'; id: string; token: string }
  | { page: 'receive' }
  | { page: 'key' }
  /** fingerprint: lowercase hex, checked against the key the server sends. */
  | { page: 'inbox-upload'; id: string; fingerprint: string }
  | { page: 'inbox-manage'; id: string; token: string }
  /** A file stored directly at an external service; the server knows nothing of it. */
  /** sum: SHA-256 of the ciphertext (lowercase hex), checked before decrypting. */
  | { page: 'external'; service: 'filebin'; bin: string; sum: string }
  | { page: 'status' }
  | { page: 'about' }
  | { page: 'terms' }
  | { page: 'privacy' }
  | { page: 'contact' }
  /** token: the keyed hash of an address, from the link in a mail. */
  | { page: 'block'; token: string }
  /**
   * A share link whose check code (the SHA-256 at the end) is cut off,
   * too long or changed in case. Never opened without the check: a broken
   * code must not be a way around it.
   */
  | { page: 'damaged-link' }
  | { page: 'not-found' };

const id = '([A-Za-z0-9_-]{22})';
const token = '([A-Za-z0-9_-]{43})';
// v4 (40 hex) or v6 (64 hex) fingerprints.
const fingerprint = '([0-9a-f]{40}|[0-9a-f]{64})';
// Filebin bin names as made by FileBunny (see filebin.ts).
const bin = '([0-9a-f]{32})';
const sha256 = '([0-9a-f]{64})';

export function parseRoute(hash: string): Route {
  const path = hash.replace(/^#/, '');
  if (path === '' || path === '/') return { page: 'send' };
  let m = path.match(new RegExp(`^/d/${id}(?:/${sha256})?$`));
  if (m) return { page: 'download', id: m[1]!, sum: m[2] ?? '' };
  m = path.match(new RegExp(`^/delete/${id}/${token}$`));
  if (m) return { page: 'delete', id: m[1]!, token: m[2]! };
  if (path === '/receive') return { page: 'receive' };
  if (path === '/key') return { page: 'key' };
  m = path.match(new RegExp(`^/u/${id}/${fingerprint}$`));
  if (m) return { page: 'inbox-upload', id: m[1]!, fingerprint: m[2]! };
  m = path.match(new RegExp(`^/m/${id}/${token}$`));
  if (m) return { page: 'inbox-manage', id: m[1]!, token: m[2]! };
  m = path.match(new RegExp(`^/x/filebin/${bin}/${sha256}$`));
  if (m) return { page: 'external', service: 'filebin', bin: m[1]!, sum: m[2]! };
  if (path === '/status') return { page: 'status' };
  for (const page of ['about', 'terms', 'privacy', 'contact'] as const) if (path === `/${page}`) return { page };
  m = path.match(new RegExp(`^/block/${token}$`));
  if (m) return { page: 'block', token: m[1]! };
  if (new RegExp(`^/d/${id}/`).test(path) || new RegExp(`^/x/filebin/${bin}(?:/|$)`).test(path)) {
    return { page: 'damaged-link' };
  }
  return { page: 'not-found' };
}

/**
 * The share link, with the SHA-256 of the ciphertext: the recipient's
 * browser decrypts nothing else, whatever the server or an external
 * service returns.
 */
export function shareLink(base: string, fileId: string, sum: string): string {
  return `${base}/#/d/${fileId}/${sum}`;
}

export function deleteLink(base: string, fileId: string, deleteToken: string): string {
  return `${base}/#/delete/${fileId}/${deleteToken}`;
}

/** Fingerprint as it goes into a link: lowercase hex without spaces. */
export function linkFingerprint(fingerprint: string): string {
  return fingerprint.replace(/\s+/g, '').toLowerCase();
}

/**
 * The public upload link. It carries the key's fingerprint, so the upload
 * page can check the key the server sends: a server that swapped the key
 * would be caught.
 */
export function uploadLink(base: string, inboxId: string, fingerprint: string): string {
  return `${base}/#/u/${inboxId}/${linkFingerprint(fingerprint)}`;
}

export function manageLink(base: string, inboxId: string, manageToken: string): string {
  return `${base}/#/m/${inboxId}/${manageToken}`;
}

/**
 * The share link of a file stored directly at Filebin, with the SHA-256 of
 * the ciphertext: anyone who knows the bin can replace the file there.
 */
export function filebinLink(base: string, bin: string, sum: string): string {
  return `${base}/#/x/filebin/${bin}/${sum}`;
}
