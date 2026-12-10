// The SHA-256 of a ciphertext in a share link (#/d/<id>/<sum>, and the
// direct Filebin route): the browser decrypts nothing that does not match,
// so neither an external service nor anyone who can change the stored file
// can hand the recipient another message.

/** SHA-256 of the ciphertext as lowercase hex, as it goes into a link. */
export const sumPattern = /^[0-9a-f]{64}$/;

export async function sha256Hex(data: Blob | Uint8Array): Promise<string> {
  // Never a SharedArrayBuffer here (no cross-origin isolation); no copy of
  // up to 100 MiB just for the type.
  const bytes = data instanceof Blob ? await data.arrayBuffer() : (data as Uint8Array<ArrayBuffer>);
  const sum = new Uint8Array(await crypto.subtle.digest('SHA-256', bytes));
  return Array.from(sum, (x) => x.toString(16).padStart(2, '0')).join('');
}

/** Whether data is the file the link was made for. */
export async function matchesSum(data: Uint8Array, sum: string): Promise<boolean> {
  return sumPattern.test(sum) && (await sha256Hex(data)) === sum;
}
