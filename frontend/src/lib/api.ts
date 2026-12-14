// Client for the FileBunny API (docs/api.md). It only ever sends
// ciphertext.

import { solve, type Challenge, type PowAction } from './pow.ts';
import { Sha256 } from './sha256.ts';

/**
 * Where the API lives. Empty means the same origin as the page; the
 * downloadable single-file build sets VITE_FILEBUNNY_API to the public site,
 * because a page opened from file:// has no origin of its own.
 */
export const apiBase: string = (import.meta.env?.VITE_FILEBUNNY_API ?? '').replace(/\/+$/, '');

/** Base URL for share and delete links. */
export function siteBase(): string {
  return apiBase || location.origin;
}

/** Ciphertext is sent in parts of this size (the server allows 16 MiB). */
export const chunkSize = 8 << 20;

export class ApiError extends Error {
  readonly status: number;
  /** On a 409 for a chunk: the bytes the server has. */
  readonly offset?: number;

  constructor(status: number, message: string, offset?: number) {
    super(message);
    this.status = status;
    this.offset = offset;
  }
}

export type Limits = {
  /** Go duration, e.g. "24h". */
  expires: string;
  /** 0 means unlimited. */
  maxDownloads: number;
  /** An external service the server passes the file on to; omitted: this server. */
  storage?: string;
};

/** The most ciphertext a share link may hold (the server's default limit). */
export const maxCiphertext = 100 << 20;

export type StorageStatus = {
  name: string;
  available: boolean;
  /** null before the first check. */
  checkedAt: Date | null;
  maxExpirySeconds: number;
};

export type Uploaded = {
  id: string;
  deleteToken: string;
  size: number;
  expiresAt: Date;
  maxDownloads: number;
  /** SHA-256 of the ciphertext as sent (lowercase hex), for the share link. */
  sha256: string;
};

export type FileInfo = {
  size: number;
  expiresAt: Date;
  /** null when downloads are unlimited. */
  downloadsLeft: number | null;
};

type Progress = (bytesSent: number) => void;
/** Progress of the proof of work, from 0 to 1 (see pow.ts). */
type Work = (done: number) => void;

/**
 * Uploads a ciphertext stream. Small messages go in one request; anything
 * larger than one chunk becomes a chunked upload, so the browser never
 * holds more than one chunk of ciphertext.
 */
export async function upload(
  ciphertext: ReadableStream<Uint8Array>,
  limits: Limits,
  onProgress: Progress = () => {},
  signal?: AbortSignal,
  onWork?: Work,
): Promise<Uploaded> {
  const query = limitsQuery(limits);
  const hash = new Sha256();
  const done = await send(ciphertext, `/api/v1/files?${query}`, `/api/v1/uploads?${query}`, onProgress, signal, onWork, hash);
  return { ...toUploaded(done as Parameters<typeof toUploaded>[0]), sha256: hash.hex() };
}

/**
 * Uploads a ciphertext stream to an upload link, like upload(). Returns
 * the stored size; the uploader gets no ID or delete token.
 */
export async function uploadToInbox(
  inboxId: string,
  ciphertext: ReadableStream<Uint8Array>,
  onProgress: Progress = () => {},
  signal?: AbortSignal,
  onWork?: Work,
): Promise<number> {
  const done = await send(
    ciphertext,
    `${inboxPath(inboxId)}/files`,
    `/api/v1/uploads?inbox=${encodeURIComponent(inboxId)}`,
    onProgress,
    signal,
    onWork,
  );
  return (done as { size: number }).size;
}

/**
 * The proof-of-work header for action (see pow.ts), or none when the
 * server has proof of work off or predates it.
 */
async function proofHeader(action: PowAction, signal?: AbortSignal, onWork?: Work): Promise<Record<string, string>> {
  let c: Challenge;
  try {
    c = await (await request('GET', `/api/v1/challenge?action=${action}`, { signal })).json();
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return {};
    throw err;
  }
  if (!c.challenge) return {};
  return { 'FileBunny-PoW': await solve(c, signal, onWork) };
}

/** A 403 because the server did not accept the proof of work (abuse.go). */
function proofRejected(err: unknown): boolean {
  return err instanceof ApiError && err.status === 403 && err.message.startsWith('proof of work');
}

/**
 * Runs call with a proof-of-work header. If the server rejects the proof
 * (for example: it expired while the first chunk was encrypted, or the
 * server restarted), it tries once more with a fresh challenge; a second
 * rejection is passed on. The call must be safe to repeat: the server
 * checks the proof before it reads the body.
 */
async function withProof<T>(
  action: PowAction,
  call: (proof: Record<string, string>) => Promise<T>,
  signal?: AbortSignal,
  onWork?: Work,
): Promise<T> {
  try {
    return await call(await proofHeader(action, signal, onWork));
  } catch (err) {
    if (!proofRejected(err)) throw err;
    return await call(await proofHeader(action, signal, onWork));
  }
}

/** One request if the ciphertext fits in a chunk, a chunked upload otherwise. */
async function send(
  ciphertext: ReadableStream<Uint8Array>,
  singlePath: string,
  chunkedPath: string,
  onProgress: Progress,
  signal?: AbortSignal,
  onWork?: Work,
  hash?: Sha256,
): Promise<unknown> {
  const reader = ciphertext.getReader();
  const chunks = new Chunker(reader, hash);
  try {
    const first = await chunks.next();
    // After the first chunk: encrypting it gives a running start, and a
    // challenge expires in ten minutes.
    if (first.done) {
      const res = await withProof(
        'upload',
        (proof) => request('POST', singlePath, { body: first.chunk, signal, headers: proof }),
        signal,
        onWork,
      );
      onProgress(first.chunk.size);
      return await res.json();
    }
    const session = await withProof('upload', (proof) => request('POST', chunkedPath, { signal, headers: proof }), signal, onWork);
    return await uploadChunked(chunks, first.chunk, session, onProgress, signal);
  } finally {
    reader.releaseLock();
  }
}

async function uploadChunked(
  chunks: Chunker,
  first: Blob,
  res: Response,
  onProgress: Progress,
  signal?: AbortSignal,
): Promise<unknown> {
  const session: { id: string; upload_token: string; max_size: number } = await res.json();
  const path = `/api/v1/uploads/${encodeURIComponent(session.id)}`;
  const auth = { Authorization: `Bearer ${session.upload_token}` };
  try {
    let offset = 0;
    let next: { chunk: Blob; done: boolean } = { chunk: first, done: false };
    for (;;) {
      if (offset + next.chunk.size > session.max_size) {
        throw new ApiError(413, 'The encrypted file is larger than the server allows.');
      }
      offset = await sendChunk(path, auth, offset, next.chunk, signal);
      onProgress(offset);
      if (next.done) break;
      next = await chunks.next();
      if (next.chunk.size === 0) break;
    }
    const done = await request('POST', `${path}/complete`, { headers: auth, signal });
    return await done.json();
  } catch (err) {
    // Free the server's slot right away instead of waiting for the timeout.
    void request('DELETE', path, { headers: auth }).catch(() => {});
    throw err;
  }
}

/**
 * Sends one chunk, retrying network errors and server errors a few times.
 * A chunk is all or nothing on the server; after a lost response, a 409
 * tells whether it arrived.
 */
async function sendChunk(
  path: string,
  headers: Record<string, string>,
  offset: number,
  chunk: Blob,
  signal?: AbortSignal,
): Promise<number> {
  for (let attempt = 1; ; attempt++) {
    try {
      const res = await request('PUT', `${path}?offset=${offset}`, { headers, body: chunk, signal });
      return ((await res.json()) as { offset: number }).offset;
    } catch (err) {
      if (signal?.aborted) throw err;
      if (err instanceof ApiError && err.status === 409 && err.offset === offset + chunk.size) {
        return err.offset; // the previous attempt arrived after all
      }
      const retryable = !(err instanceof ApiError) || err.status >= 500 || err.status === 409;
      if (!retryable || attempt >= 4) throw err;
      await sleep(500 * 2 ** attempt, signal);
    }
  }
}

/** Cuts a stream into chunks of exactly chunkSize bytes (the last may be smaller). */
class Chunker {
  private rest: Uint8Array | null = null;
  private readonly reader: ReadableStreamDefaultReader<Uint8Array>;
  /** Hashes every byte as it is chunked, so nothing is kept for it. */
  private readonly hash?: Sha256;

  constructor(reader: ReadableStreamDefaultReader<Uint8Array>, hash?: Sha256) {
    this.reader = reader;
    this.hash = hash;
  }

  /** The next chunk; done is true when the stream has ended. */
  async next(): Promise<{ chunk: Blob; done: boolean }> {
    const parts: Uint8Array[] = [];
    let size = 0;
    for (;;) {
      let value = this.rest;
      this.rest = null;
      if (!value) {
        const r = await this.reader.read();
        if (r.done) return { chunk: new Blob(parts as BlobPart[]), done: true };
        value = r.value;
      }
      if (size + value.length > chunkSize) {
        this.rest = value.subarray(chunkSize - size);
        value = value.subarray(0, chunkSize - size);
      }
      this.hash?.update(value);
      parts.push(value);
      size += value.length;
      if (size === chunkSize) return { chunk: new Blob(parts as BlobPart[]), done: false };
    }
  }
}

/** HEAD: expiry and downloads left, without using up a download. null if gone. */
export async function fileInfo(id: string): Promise<FileInfo | null> {
  try {
    const res = await request('HEAD', filePath(id));
    const left = res.headers.get('Downloads-Remaining');
    return {
      size: Number(res.headers.get('Content-Length')),
      expiresAt: new Date(res.headers.get('Expires-At') ?? ''),
      downloadsLeft: left === null ? null : Number(left),
    };
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return null;
    throw err;
  }
}

/** Downloads the ciphertext. This uses up one download. */
export async function download(id: string, onProgress: Progress = () => {}, signal?: AbortSignal): Promise<Uint8Array> {
  return readBody(await request('GET', filePath(id), { signal }), onProgress);
}

/** Reads a response body; more than max bytes is an error. */
export async function readBody(res: Response, onProgress: Progress = () => {}, max = Infinity): Promise<Uint8Array> {
  if (!res.body) {
    const all = new Uint8Array(await res.arrayBuffer());
    if (all.length > max) throw new RangeError('response too large');
    return all;
  }
  const parts: Uint8Array[] = [];
  let received = 0;
  const reader = res.body.getReader();
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    received += value.length;
    if (received > max) {
      void reader.cancel();
      throw new RangeError('response too large');
    }
    parts.push(value);
    onProgress(received);
  }
  const out = new Uint8Array(received);
  let at = 0;
  for (const p of parts) {
    out.set(p, at);
    at += p.length;
  }
  return out;
}

export async function deleteFile(id: string, deleteToken: string): Promise<void> {
  await request('DELETE', filePath(id), { headers: { Authorization: `Bearer ${deleteToken}` } });
}

/** Whether this server can mail share links. False when unreachable. */
export async function mailAvailable(): Promise<boolean> {
  try {
    const r = (await (await request('GET', '/api/v1/features')).json()) as { mail?: unknown };
    return r.mail === true;
  } catch {
    return false;
  }
}

/**
 * Has the server mail the share link to an address, in a fixed text. Only
 * the sender can: it needs the delete token.
 */
export async function mailLink(id: string, deleteToken: string, email: string, onWork?: Work): Promise<void> {
  await withProof(
    'mail',
    (proof) =>
      request('POST', `${filePath(id)}/notify`, {
        headers: { Authorization: `Bearer ${deleteToken}`, 'Content-Type': 'application/json', ...proof },
        body: new Blob([JSON.stringify({ email })]),
      }),
    undefined,
    onWork,
  );
}

/** Stops (or with block false, allows again) mail to the address behind a block token. */
export async function setMailBlock(token: string, block: boolean): Promise<void> {
  await request(block ? 'POST' : 'DELETE', `/api/v1/mail/block/${encodeURIComponent(token)}`);
}

/** The external services this server offers (the status page). */
export async function storageStatus(): Promise<StorageStatus[]> {
  const r = (await (await request('GET', '/api/v1/storage')).json()) as {
    storage: { name: string; available: boolean; checked_at?: string; max_expiry_seconds: number }[];
  };
  return r.storage.map((s) => ({
    name: s.name,
    available: s.available,
    checkedAt: s.checked_at ? new Date(s.checked_at) : null,
    maxExpirySeconds: s.max_expiry_seconds,
  }));
}

let offered: Promise<StorageStatus[] | null> | null = null;

/** GET /api/v1/storage once, shared by offeredStorage and unavailableStorage. */
function offeredList(): Promise<StorageStatus[] | null> {
  offered ??= storageStatus().catch(() => {
    offered = null;
    return null;
  });
  return offered;
}

/**
 * The names of the services this server stores at through itself, asked
 * once a page shows the choice (never on load), then kept: they only
 * change with the server's configuration. null if the server did not say
 * (offline, or older than GET /api/v1/storage); asked again next time.
 */
export async function offeredStorage(): Promise<ReadonlySet<string> | null> {
  const list = await offeredList();
  return list && new Set(list.map((s) => s.name));
}

/**
 * The names of the services this server offers but that do not work right
 * now (failed health check or repeated failed transfers), as asked with
 * offeredStorage. Only a hint for the choices: the status can change
 * before the upload, and the server's 503 stays the real check.
 */
export async function unavailableStorage(): Promise<ReadonlySet<string> | null> {
  const list = await offeredList();
  return list && new Set(list.filter((s) => !s.available).map((s) => s.name));
}

/** The command-line equivalent of a download, for the gpg instructions. */
export function fileUrl(id: string): string {
  return siteBase() + filePath(id);
}

export type InboxCreated = {
  id: string;
  manageToken: string;
  expiresAt: Date;
  maxUploads: number;
  maxSize: number;
  /** How long each upload is kept after it arrives, in seconds. */
  keepSeconds: number;
  /** The external service uploads go to; undefined for this server. */
  storage?: string;
};

export type InboxInfo = {
  publicKey: string;
  expiresAt: Date;
  uploadsLeft: number;
  bytesLeft: number;
  /** The most the next upload may be; 0 when the link is full. */
  maxFileSize: number;
  /** The external service uploads go to; undefined for this server. */
  storage?: string;
};

/** sha256: of the ciphertext as the server received it; '' for files from before v0.13. */
export type InboxFile = { id: string; size: number; receivedAt: Date; expiresAt: Date; sha256: string };

export type InboxStatus = {
  expiresAt: Date;
  open: boolean;
  uploads: number;
  maxUploads: number;
  bytes: number;
  maxBytes: number;
  files: InboxFile[];
  /** The external service uploads are kept at; undefined for this server. */
  storage?: string;
};

/** Registers an armored public key as an upload link. */
export async function createInbox(
  publicKey: string,
  opts: { expires: string; maxUploads: number; storage?: string },
  onWork?: Work,
): Promise<InboxCreated> {
  const q = new URLSearchParams({ expires: opts.expires, max_uploads: String(opts.maxUploads) });
  if (opts.storage) q.set('storage', opts.storage);
  const res = await withProof(
    'inbox',
    (proof) => request('POST', `/api/v1/inboxes?${q}`, { body: new Blob([publicKey]), headers: proof }),
    undefined,
    onWork,
  );
  const r = (await res.json()) as {
    id: string;
    manage_token: string;
    expires_at: string;
    max_uploads: number;
    max_size: number;
    keep_seconds: number;
    storage?: string;
  };
  return {
    id: r.id,
    manageToken: r.manage_token,
    expiresAt: new Date(r.expires_at),
    maxUploads: r.max_uploads,
    maxSize: r.max_size,
    keepSeconds: r.keep_seconds,
    storage: r.storage,
  };
}

/** The public side of an upload link; null when it is gone or expired. */
export async function inboxInfo(id: string): Promise<InboxInfo | null> {
  try {
    const r = (await (await request('GET', inboxPath(id))).json()) as {
      public_key: string;
      expires_at: string;
      uploads_left: number;
      bytes_left: number;
      max_file_size: number;
      storage?: string;
    };
    return {
      publicKey: r.public_key,
      expiresAt: new Date(r.expires_at),
      uploadsLeft: r.uploads_left,
      bytesLeft: r.bytes_left,
      maxFileSize: r.max_file_size,
      storage: r.storage,
    };
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return null;
    throw err;
  }
}

/** What arrived at an upload link; needs the management token. */
export async function inboxStatus(id: string, token: string): Promise<InboxStatus> {
  const res = await request('GET', `${inboxPath(id)}/files`, { headers: bearer(token) });
  const r = (await res.json()) as {
    expires_at: string;
    open: boolean;
    uploads: number;
    max_uploads: number;
    bytes: number;
    max_bytes: number;
    files: { id: string; size: number; received_at: string; expires_at: string; sha256?: string }[];
    storage?: string;
  };
  return {
    expiresAt: new Date(r.expires_at),
    open: r.open,
    uploads: r.uploads,
    maxUploads: r.max_uploads,
    bytes: r.bytes,
    maxBytes: r.max_bytes,
    files: r.files.map((f) => ({
      id: f.id,
      size: f.size,
      receivedAt: new Date(f.received_at),
      expiresAt: new Date(f.expires_at),
      sha256: f.sha256 ?? '',
    })),
    storage: r.storage,
  };
}

export async function fetchInboxFile(id: string, token: string, fileId: string, onProgress: Progress = () => {}): Promise<Uint8Array> {
  const res = await request('GET', `${inboxPath(id)}/files/${encodeURIComponent(fileId)}`, { headers: bearer(token) });
  return readBody(res, onProgress);
}

export async function deleteInboxFile(id: string, token: string, fileId: string): Promise<void> {
  await request('DELETE', `${inboxPath(id)}/files/${encodeURIComponent(fileId)}`, { headers: bearer(token) });
}

/** Revokes the link and deletes everything it received. */
export async function revokeInbox(id: string, token: string): Promise<void> {
  await request('DELETE', inboxPath(id), { headers: bearer(token) });
}

function inboxPath(id: string): string {
  return `/api/v1/inboxes/${encodeURIComponent(id)}`;
}

function bearer(token: string): Record<string, string> {
  return { Authorization: `Bearer ${token}` };
}

function filePath(id: string): string {
  return `/api/v1/files/${encodeURIComponent(id)}`;
}

function limitsQuery(l: Limits): string {
  const q = new URLSearchParams({ expires: l.expires });
  if (l.maxDownloads > 0) q.set('max_downloads', String(l.maxDownloads));
  if (l.storage) q.set('storage', l.storage);
  return q.toString();
}

async function request(
  method: string,
  path: string,
  init: { headers?: Record<string, string>; body?: Blob; signal?: AbortSignal } = {},
): Promise<Response> {
  const res = await fetch(apiBase + path, {
    method,
    headers: init.body ? { 'Content-Type': 'application/octet-stream', ...init.headers } : init.headers,
    body: init.body,
    signal: init.signal,
    // No cookies, no referrer: the API works with tokens in headers only.
    credentials: 'omit',
    referrerPolicy: 'no-referrer',
    cache: 'no-store',
  });
  if (res.ok) return res;
  let message = `${res.status} ${res.statusText}`;
  let offset: number | undefined;
  if (method !== 'HEAD') {
    try {
      const body = (await res.json()) as { error?: string; offset?: number };
      if (body.error) message = body.error;
      offset = body.offset;
    } catch {
      // Not JSON, e.g. from a proxy in between.
    }
  }
  throw new ApiError(res.status, message, offset);
}

function toUploaded(r: {
  id: string;
  delete_token: string;
  size: number;
  expires_at: string;
  max_downloads?: number;
}): Omit<Uploaded, 'sha256'> {
  return {
    id: r.id,
    deleteToken: r.delete_token,
    size: r.size,
    expiresAt: new Date(r.expires_at),
    maxDownloads: r.max_downloads ?? 0,
  };
}

function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const t = setTimeout(resolve, ms);
    signal?.addEventListener('abort', () => {
      clearTimeout(t);
      reject(signal.reason);
    });
  });
}
