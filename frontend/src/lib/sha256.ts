// SHA-256 (FIPS 180-4), synchronous. For the proof of work (WebCrypto is
// asynchronous per call, far too slow for hundreds of thousands of tiny
// hashes) and, incrementally (Sha256), for the ciphertext of an upload while
// it is sent in chunks (WebCrypto cannot hash in parts). Not for anything
// secret; it makes no constant-time claims.

const K = new Uint32Array([
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5, 0xd807aa98, 0x12835b01,
  0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174, 0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc,
  0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da, 0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147,
  0x06ca6351, 0x14292967, 0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070, 0x19a4c116, 0x1e376c08,
  0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3, 0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208,
  0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
]);
const H0 = new Uint32Array([0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19]);

const w = new Uint32Array(64);
const h = new Uint32Array(8);

function block(data: Uint8Array, off: number, h: Uint32Array): void {
  for (let i = 0; i < 16; i++) {
    const j = off + i * 4;
    w[i] = (data[j]! << 24) | (data[j + 1]! << 16) | (data[j + 2]! << 8) | data[j + 3]!;
  }
  for (let i = 16; i < 64; i++) {
    const a = w[i - 15]!;
    const b = w[i - 2]!;
    const s0 = ((a >>> 7) | (a << 25)) ^ ((a >>> 18) | (a << 14)) ^ (a >>> 3);
    const s1 = ((b >>> 17) | (b << 15)) ^ ((b >>> 19) | (b << 13)) ^ (b >>> 10);
    w[i] = (w[i - 16]! + s0 + w[i - 7]! + s1) | 0;
  }
  let a = h[0]!, b = h[1]!, c = h[2]!, d = h[3]!, e = h[4]!, f = h[5]!, g = h[6]!, k = h[7]!;
  for (let i = 0; i < 64; i++) {
    const S1 = ((e >>> 6) | (e << 26)) ^ ((e >>> 11) | (e << 21)) ^ ((e >>> 25) | (e << 7));
    const t1 = (k + S1 + ((e & f) ^ (~e & g)) + K[i]! + w[i]!) | 0;
    const S0 = ((a >>> 2) | (a << 30)) ^ ((a >>> 13) | (a << 19)) ^ ((a >>> 22) | (a << 10));
    const t2 = (S0 + ((a & b) ^ (a & c) ^ (b & c))) | 0;
    k = g;
    g = f;
    f = e;
    e = (d + t1) | 0;
    d = c;
    c = b;
    b = a;
    a = (t1 + t2) | 0;
  }
  h[0] = (h[0]! + a) | 0;
  h[1] = (h[1]! + b) | 0;
  h[2] = (h[2]! + c) | 0;
  h[3] = (h[3]! + d) | 0;
  h[4] = (h[4]! + e) | 0;
  h[5] = (h[5]! + f) | 0;
  h[6] = (h[6]! + g) | 0;
  h[7] = (h[7]! + k) | 0;
}

/** The SHA-256 of data. */
export function sha256(data: Uint8Array): Uint8Array {
  h.set(H0);
  const full = data.length - (data.length % 64);
  for (let off = 0; off < full; off += 64) block(data, off, h);
  // The rest, 0x80, zeros and the length in bits: one or two blocks.
  const rest = data.length - full;
  const tail = new Uint8Array(rest < 56 ? 64 : 128);
  tail.set(data.subarray(full));
  tail[rest] = 0x80;
  const bits = data.length * 8;
  const n = tail.length;
  tail[n - 5] = (bits / 2 ** 32) & 0xff;
  tail[n - 4] = bits >>> 24;
  tail[n - 3] = (bits >>> 16) & 0xff;
  tail[n - 2] = (bits >>> 8) & 0xff;
  tail[n - 1] = bits & 0xff;
  for (let off = 0; off < n; off += 64) block(tail, off, h);
  return wordsToBytes(h);
}

function wordsToBytes(state: Uint32Array): Uint8Array {
  const out = new Uint8Array(32);
  for (let i = 0; i < 8; i++) {
    const v = state[i]!;
    out[i * 4] = v >>> 24;
    out[i * 4 + 1] = (v >>> 16) & 0xff;
    out[i * 4 + 2] = (v >>> 8) & 0xff;
    out[i * 4 + 3] = v & 0xff;
  }
  return out;
}

/** SHA-256 over data given in parts: update() as often as needed, then hex(). */
export class Sha256 {
  private readonly state = new Uint32Array(H0);
  private readonly buf = new Uint8Array(64);
  private buffered = 0;
  private length = 0;

  update(data: Uint8Array): this {
    let off = 0;
    this.length += data.length;
    if (this.buffered > 0) {
      const take = Math.min(64 - this.buffered, data.length);
      this.buf.set(data.subarray(0, take), this.buffered);
      this.buffered += take;
      off = take;
      if (this.buffered < 64) return this;
      block(this.buf, 0, this.state);
      this.buffered = 0;
    }
    for (; off + 64 <= data.length; off += 64) block(data, off, this.state);
    this.buf.set(data.subarray(off));
    this.buffered = data.length - off;
    return this;
  }

  /** The hash as lowercase hex; the object must not be used after. */
  hex(): string {
    const rest = this.buffered;
    const tail = new Uint8Array(rest < 56 ? 64 : 128);
    tail.set(this.buf.subarray(0, rest));
    tail[rest] = 0x80;
    const bits = this.length * 8;
    const n = tail.length;
    tail[n - 5] = (bits / 2 ** 32) & 0xff;
    tail[n - 4] = bits >>> 24;
    tail[n - 3] = (bits >>> 16) & 0xff;
    tail[n - 2] = (bits >>> 8) & 0xff;
    tail[n - 1] = bits & 0xff;
    for (let off = 0; off < n; off += 64) block(tail, off, this.state);
    return Array.from(wordsToBytes(this.state), (x) => x.toString(16).padStart(2, '0')).join('');
  }
}

/** The number of zero bits at the start of a hash. */
export function leadingZeroBits(hash: Uint8Array): number {
  let n = 0;
  for (const b of hash) {
    if (b !== 0) return n + Math.clz32(b) - 24;
    n += 8;
  }
  return n;
}
