import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { test } from 'node:test';
import { leadingZeroBits, Sha256, sha256 } from '../src/lib/sha256.ts';
import { solve } from '../src/lib/pow.ts';

const hex = (b: Uint8Array) => Buffer.from(b).toString('hex');

test('sha256 matches node for every length around the block boundaries', () => {
  for (let len = 0; len < 200; len++) {
    const data = new Uint8Array(len).map((_, i) => (i * 31 + len) & 0xff);
    assert.equal(hex(sha256(data)), createHash('sha256').update(data).digest('hex'), `length ${len}`);
  }
  assert.equal(hex(sha256(new TextEncoder().encode('abc'))), 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
});

test('leading zero bits', () => {
  assert.equal(leadingZeroBits(new Uint8Array(32)), 256);
  assert.equal(leadingZeroBits(new Uint8Array([0x80])), 0);
  assert.equal(leadingZeroBits(new Uint8Array([0x01])), 7);
  assert.equal(leadingZeroBits(new Uint8Array([0, 0x10])), 11);
});

test('solve finds a proof the server accepts: ascending counters, each with enough zero bits', async () => {
  const seen: number[] = [];
  const proof = await solve({ challenge: 'abc-DEF_123', bits: 8, proofs: 16 }, undefined, (d) => seen.push(d));
  const [challenge, ...counters] = proof.split('.');
  assert.equal(challenge, 'abc-DEF_123');
  assert.equal(counters.length, 16);
  counters.forEach((c, i) => {
    assert.equal(c, String(Number(c)));
    if (i > 0) assert.ok(Number(c) > Number(counters[i - 1]));
    const digest = createHash('sha256').update(`${challenge}.${c}`).digest();
    assert.ok(leadingZeroBits(new Uint8Array(digest)) >= 8);
  });
  assert.equal(seen[0], 0);
  assert.equal(seen.at(-1), 1);
  assert.ok(seen.every((d, i) => i === 0 || d >= seen[i - 1]));
});

test('solve without proofs (one puzzle) gives one counter', async () => {
  const proof = await solve({ challenge: 'x', bits: 4 });
  assert.match(proof, /^x\.\d+$/);
});

test('solve can be canceled', async () => {
  const c = new AbortController();
  c.abort();
  await assert.rejects(solve({ challenge: 'x', bits: 40 }, c.signal));
});

test('Sha256 in parts matches node for any split', () => {
  const data = new Uint8Array(300_000);
  for (let i = 0; i < data.length; i++) data[i] = (i * 2654435761) >>> 24;
  const want = createHash('sha256').update(data).digest('hex');
  for (const sizes of [[data.length], [1, 63, 64, 65], [55, 56, 57], [100_000, 7], [4096]]) {
    const h = new Sha256();
    let off = 0;
    for (let i = 0; off < data.length; i++) {
      const n = Math.min(sizes[i % sizes.length]!, data.length - off);
      h.update(data.subarray(off, off + n));
      off += n;
    }
    assert.equal(h.hex(), want, `parts ${sizes}`);
  }
  for (let len = 0; len < 200; len++) {
    const d = data.subarray(0, len);
    assert.equal(new Sha256().update(d).hex(), createHash('sha256').update(d).digest('hex'), `length ${len}`);
  }
  assert.equal(new Sha256().update(new Uint8Array(0)).hex(), createHash('sha256').digest('hex'));
});
