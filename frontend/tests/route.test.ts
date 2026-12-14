import assert from 'node:assert/strict';
import { test } from 'node:test';
import { generatePassword } from '../src/lib/format.ts';
import { deleteLink, filebinLink, manageLink, parseRoute, shareLink, uploadLink } from '../src/lib/route.ts';

const id = 'bXqU3xr4yS2NwJ0qkJ8W4A';
const token = 'OQaeFws2C8_yPR0PH6IIJP0vrUBbycKlesYhrODkODM';
const sum = '2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881';

test('routes', () => {
  assert.deepEqual(parseRoute(''), { page: 'send' });
  assert.deepEqual(parseRoute('#/'), { page: 'send' });
  // Links from before v0.13 have no SHA-256.
  assert.deepEqual(parseRoute(`#/d/${id}`), { page: 'download', id, sum: '' });
  assert.deepEqual(parseRoute(`#/d/${id}/${sum}`), { page: 'download', id, sum });
  assert.deepEqual(parseRoute(`#/delete/${id}/${token}`), { page: 'delete', id, token });
  for (const bad of [`#/d/${id}x`, '#/d/../../etc', `#/delete/${id}`, '#/other']) {
    assert.deepEqual(parseRoute(bad), { page: 'not-found' }, bad);
  }
  // A damaged check code is reported as such, and never opened without it.
  for (const damaged of [`#/d/${id}/`, `#/d/${id}/${sum.toUpperCase()}`, `#/d/${id}/${sum}0`, `#/d/${id}/${sum.slice(1)}`, `#/d/${id}/${sum}/`]) {
    assert.deepEqual(parseRoute(damaged), { page: 'damaged-link' }, damaged);
  }
});

test('links round trip', () => {
  const base = 'https://filebunny.eu';
  assert.equal(shareLink(base, id, sum), `https://filebunny.eu/#/d/${id}/${sum}`);
  assert.deepEqual(parseRoute(new URL(shareLink(base, id, sum)).hash), { page: 'download', id, sum });
  assert.deepEqual(parseRoute(new URL(deleteLink(base, id, token)).hash), { page: 'delete', id, token });
});

test('generated passwords', () => {
  const seen = new Set<string>();
  for (let i = 0; i < 100; i++) {
    const p = generatePassword();
    assert.match(p, /^[a-km-z2-9]{5}(-[a-km-z2-9]{5}){3}$/);
    seen.add(p);
  }
  assert.equal(seen.size, 100);
});

test('upload link routes', () => {
  const fp = '90e62dd27af917d60d24641b896e0850a8fc4bff';
  const base = 'https://filebunny.eu';
  assert.deepEqual(parseRoute('#/receive'), { page: 'receive' });
  assert.deepEqual(parseRoute('#/key'), { page: 'key' });
  const up = uploadLink(base, id, '90E6 2DD2 7AF9 17D6 0D24  641B 896E 0850 A8FC 4BFF');
  assert.equal(up, `${base}/#/u/${id}/${fp}`);
  assert.deepEqual(parseRoute(new URL(up).hash), { page: 'inbox-upload', id, fingerprint: fp });
  assert.deepEqual(parseRoute(new URL(manageLink(base, id, token)).hash), { page: 'inbox-manage', id, token });
  for (const bad of [`#/u/${id}`, `#/u/${id}/${fp.slice(1)}`, `#/u/${id}/${fp.toUpperCase()}`, `#/m/${id}/short`, `#/u/${id}/${fp}/`]) {
    assert.deepEqual(parseRoute(bad), { page: 'not-found' }, bad);
  }
});

test('external storage routes', () => {
  const bin = '0123456789abcdef0123456789abcdef';
  const base = 'https://filebunny.eu';
  const sum = 'ab'.repeat(32);
  assert.deepEqual(parseRoute(new URL(filebinLink(base, bin, sum)).hash), { page: 'external', service: 'filebin', bin, sum });
  assert.deepEqual(parseRoute('#/status'), { page: 'status' });
  // Without the SHA-256 (as the first direct links were) or with a damaged
  // one: refused, with a page that says why.
  for (const damaged of [
    `#/x/filebin/${bin}`,
    `#/x/filebin/${bin}/${sum.toUpperCase()}`,
    `#/x/filebin/${bin}/${sum.slice(1)}`,
    `#/x/filebin/${bin}/${sum}/`,
  ]) {
    assert.deepEqual(parseRoute(damaged), { page: 'damaged-link' }, damaged);
  }
  for (const bad of [
    `#/x/filebin/${bin.toUpperCase()}/${sum}`,
    `#/x/filebin/${bin}0/${sum}`,
    '#/x/filebin/../api',
    `#/x/other/${bin}/${sum}`,
  ]) {
    assert.deepEqual(parseRoute(bad), { page: 'not-found' }, bad);
  }
});

test('mail block route', () => {
  const token = 'A'.repeat(42) + '_';
  assert.deepEqual(parseRoute(`#/block/${token}`), { page: 'block', token });
  for (const bad of ['#/block/short', `#/block/${token}x`, `#/block/${'!'.repeat(43)}`]) {
    assert.deepEqual(parseRoute(bad), { page: 'not-found' }, bad);
  }
});

test('information pages', () => {
  for (const page of ['about', 'terms', 'privacy', 'contact'] as const) {
    assert.deepEqual(parseRoute(`#/${page}`), { page });
  }
  assert.deepEqual(parseRoute('#/terms/x'), { page: 'not-found' });
});
