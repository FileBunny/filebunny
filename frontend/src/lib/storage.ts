// The places a share link's ciphertext can be kept (docs/storage/). The
// pages build their choices from this list, so a new adapter is one entry
// here plus its own module, like filebin.ts.
import { filebinKeepsDays } from './filebin.ts';

export type Storage = {
  /** The name the API uses; 'local' is this server. */
  name: string;
  /** For choices: the service and its site. */
  label: string;
  /** For sentences. */
  short: string;
  /** Whether the browser can upload there itself, without FileBunny. */
  direct: boolean;
  /** The longest expiry through FileBunny, in hours. */
  maxExpiryHours: number;
  /** Whether upload links may store there. */
  uploadLinks: boolean;
  /** About how long the service keeps a direct upload, in days. */
  keepsDays?: number;
  /**
   * For a service that cannot delete: how long it keeps a file after the
   * upload, in hours, whatever FileBunny's expiry or download limit.
   */
  keepsHours?: number;
  /** For a service that keeps every file for good and cannot delete it. */
  permanent?: boolean;
};

export const storages: Storage[] = [
  { name: 'local', label: 'FileBunny', short: 'FileBunny', direct: false, maxExpiryHours: 168, uploadLinks: true },
  // The server allows a day less than Filebin keeps a bin.
  {
    name: 'filebin', label: 'Filebin (filebin.net)', short: 'Filebin', direct: true, maxExpiryHours: 144, uploadLinks: true,
    keepsDays: filebinKeepsDays,
  },
  // Uguu keeps every file for 3 hours and cannot delete it; the server
  // allows 2 hours. No CORS, so never directly; too short for upload links.
  {
    name: 'uguu', label: 'Uguu (uguu.se)', short: 'Uguu', direct: false, maxExpiryHours: 2, uploadLinks: false,
    keepsHours: 3,
  },
  // tmpfiles.org, temp.sh and qu.ax cannot delete either; the server
  // allows a little less than they keep a file. No CORS (qu.ax and temp.sh
  // not even for the download), so never directly. Upload links only where
  // a file stays a week, as an owner may look later.
  {
    name: 'tmpfiles', label: 'tmpfiles.org', short: 'tmpfiles.org', direct: false, maxExpiryHours: 47,
    uploadLinks: false, keepsHours: 48,
  },
  {
    name: 'tempsh', label: 'temp.sh', short: 'temp.sh', direct: false, maxExpiryHours: 48, uploadLinks: false,
    keepsHours: 72,
  },
  { name: 'quax', label: 'qu.ax', short: 'qu.ax', direct: false, maxExpiryHours: 144, uploadLinks: true, keepsHours: 168 },
  // pomf2.lain.la keeps every file for good: FileBunny's own expiry only.
  {
    name: 'pomf2', label: 'Pomf (pomf2.lain.la)', short: 'pomf2.lain.la', direct: false,
    maxExpiryHours: 168, uploadLinks: true, permanent: true,
  },
];

export function storageByName(name: string | undefined): Storage | undefined {
  return storages.find((s) => s.name === (name || 'local'));
}

/** A name from the API for sentences; unknown names as they are. */
export function storageLabel(name: string): string {
  return storageByName(name)?.short ?? name;
}

/**
 * Whether the server stores at name itself: always for 'local', for a
 * service only when GET /api/v1/storage lists it (its adapter is on).
 * offered is null while that is not known; the choice stays open then,
 * and the server refuses with 400 if it does not offer it.
 */
export function throughServer(name: string, offered: ReadonlySet<string> | null): boolean {
  return name === 'local' || offered === null || offered.has(name);
}

/**
 * The choices of a page: what the server stores at, and with withDirect
 * also the services the browser can upload to itself.
 */
export function storageChoices(offered: ReadonlySet<string> | null, withDirect: boolean): Storage[] {
  return storages.filter((s) => throughServer(s.name, offered) || (withDirect && s.direct));
}

/** The choices for an upload link: through this server, and only where links may store. */
export function uploadLinkChoices(offered: ReadonlySet<string> | null): Storage[] {
  return storageChoices(offered, false).filter((s) => s.uploadLinks);
}

const expiryOptions = [1, 2, 24, 72];

/** "1 hour", "2 hours", "47 hours", "1 day", "6 days". */
export function hoursLabel(hours: number): string {
  if (hours < 24 || hours % 24 !== 0) return hours === 1 ? '1 hour' : `${hours} hours`;
  const days = hours / 24;
  return days === 1 ? '1 day' : `${days} days`;
}

/** The expiries to choose from at s: the usual ones up to its maximum, and the maximum. */
export function expiryChoices(s: Storage): { value: string; label: string }[] {
  const hours = expiryOptions.filter((h) => h < s.maxExpiryHours && (h !== 2 || s.maxExpiryHours < 24));
  return [...hours, s.maxExpiryHours].map((h) => ({ value: `${h}h`, label: hoursLabel(h) }));
}

/** Whether s keeps a copy after FileBunny stops handing a file out. */
export function cannotDelete(s: Storage | undefined): boolean {
  return Boolean(s?.keepsHours || s?.permanent);
}

/** How long s keeps that copy: "until 3 hours after the upload", "permanently". */
export function keptUntil(s: Storage): string {
  return s.permanent ? 'permanently' : `until ${hoursLabel(s.keepsHours ?? 0)} after the upload`;
}

/**
 * The label in a list of choices: services that cannot delete say so
 * there already, before anyone picks them; with notNow, that the service
 * does not work right now.
 */
export function choiceLabel(s: Storage, notNow = false): string {
  const label = cannotDelete(s)
    ? `${s.label}: cannot delete, keeps files ${s.permanent ? 'permanently' : `for ${hoursLabel(s.keepsHours ?? 0)}`}`
    : s.label;
  return notNow ? `${label}, not available right now` : label;
}

/**
 * Whether this server cannot store at name now: it offers the service, but
 * the service does not work (unavailable from unavailableStorage, null
 * while not known). This server itself is always available.
 */
export function unavailableNow(name: string, unavailable: ReadonlySet<string> | null): boolean {
  return name !== 'local' && Boolean(unavailable?.has(name));
}

/**
 * Whether a choice is shown but cannot be picked: the service does not
 * work through this server, and (with withDirect) the browser cannot
 * upload there itself either.
 */
export function choiceDisabled(s: Storage, unavailable: ReadonlySet<string> | null, withDirect: boolean): boolean {
  return unavailableNow(s.name, unavailable) && !(withDirect && s.direct);
}

/**
 * What deleting a file (or revoking an upload link) does where s keeps it.
 * FileBunny stops handing a file out at once everywhere; the copy at the
 * service goes only where the service can delete.
 */
export function deleteNote(s: Storage): string {
  if (s.name === 'local') return 'The files are kept on this FileBunny server: deleting removes them there at once.';
  if (cannotDelete(s)) {
    return `The files are kept at ${s.short}, which cannot delete them: the encrypted copies stay there ${keptUntil(s)}; only this server knows where.`;
  }
  return `The files are kept at ${s.short}: FileBunny asks ${s.short} to delete them as well.`;
}

/**
 * The sentences for a choice of s, when it cannot delete; empty otherwise.
 * Permanent storage also warns about passwords: a copy that never goes
 * away can be attacked for as long as anyone likes.
 */
export function cannotDeleteNote(s: Storage | undefined): string {
  if (!s || !cannotDelete(s)) return '';
  const keeps = s.permanent
    ? `${s.short} keeps every file permanently and cannot delete it.`
    : `${s.short} keeps every file for ${hoursLabel(s.keepsHours ?? 0)} after the upload and cannot delete it earlier.`;
  const after = `After the expiry, the last download or deleting, FileBunny no longer hands it out, but the encrypted copy stays at ${s.short} ${s.permanent ? 'for good' : 'until then'}; only this server knows where.`;
  const password = s.permanent
    ? ' With a password, whoever gets that copy can keep guessing it: use a long password or a public key, or choose other storage.'
    : '';
  return `${keeps} ${after}${password}`;
}
