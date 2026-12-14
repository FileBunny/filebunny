import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
  cannotDelete, cannotDeleteNote, choiceDisabled, choiceLabel, deleteNote, expiryChoices, hoursLabel, keptUntil, storageByName, storageChoices, storageLabel,
  storages, throughServer, unavailableNow, uploadLinkChoices,
} from '../src/lib/storage.ts';

test('storage catalog', () => {
  assert.equal(storages[0].name, 'local');
  assert.equal(storageByName(undefined)?.name, 'local');
  assert.equal(storageByName('filebin')?.direct, true);
  assert.equal(storageByName('nope'), undefined);
  assert.equal(storageLabel('filebin'), 'Filebin');
  assert.equal(storageLabel('other'), 'other');
});

test('choices follow what the server offers', () => {
  const names = (list: { name: string }[]) => list.map((s) => s.name);
  // Not known yet: everything, the server still refuses what it lacks.
  assert.equal(throughServer('filebin', null), true);
  assert.deepEqual(names(storageChoices(null, false)), ['local', 'filebin', 'uguu', 'tmpfiles', 'tempsh', 'quax', 'pomf2']);
  // Adapter off: Filebin only directly, never for upload links.
  const none = new Set<string>();
  assert.equal(throughServer('local', none), true);
  assert.equal(throughServer('filebin', none), false);
  assert.deepEqual(names(storageChoices(none, true)), ['local', 'filebin']);
  assert.deepEqual(names(storageChoices(none, false)), ['local']);
  // Adapter on.
  const on = new Set(['filebin']);
  assert.equal(throughServer('filebin', on), true);
  assert.deepEqual(names(storageChoices(on, false)), ['local', 'filebin']);
  // Uguu only through the server, never directly.
  assert.deepEqual(names(storageChoices(new Set(['uguu']), true)), ['local', 'filebin', 'uguu']);
  assert.deepEqual(names(storageChoices(none, true)).includes('uguu'), false);
});

test('upload links only store where a file stays a week', () => {
  const names = (list: { name: string }[]) => list.map((s) => s.name);
  assert.deepEqual(names(uploadLinkChoices(null)), ['local', 'filebin', 'quax', 'pomf2']);
  assert.deepEqual(names(uploadLinkChoices(new Set(['uguu', 'tmpfiles', 'tempsh']))), ['local']);
  assert.deepEqual(names(uploadLinkChoices(new Set(['pomf2']))), ['local', 'pomf2']);
});

test('the new services are only through the server', () => {
  for (const name of ['tmpfiles', 'tempsh', 'quax', 'pomf2']) {
    assert.equal(storageByName(name)?.direct, false, name);
    assert.equal(names(storageChoices(new Set<string>(), true)).includes(name), false, name);
  }
  function names(list: { name: string }[]) {
    return list.map((s) => s.name);
  }
});

test('services that cannot delete say so', () => {
  assert.equal(cannotDelete(storageByName('local')), false);
  assert.equal(cannotDelete(storageByName('filebin')), false);
  assert.equal(cannotDeleteNote(storageByName('filebin')), '');
  assert.equal(cannotDeleteNote(undefined), '');
  for (const name of ['uguu', 'tmpfiles', 'tempsh', 'quax', 'pomf2']) assert.equal(cannotDelete(storageByName(name)), true, name);
  assert.equal(keptUntil(storageByName('tempsh')!), 'until 3 days after the upload');
  assert.equal(keptUntil(storageByName('tmpfiles')!), 'until 2 days after the upload');
  assert.equal(keptUntil(storageByName('uguu')!), 'until 3 hours after the upload');
  assert.match(cannotDeleteNote(storageByName('quax')), /^qu\.ax keeps every file for 7 days after the upload/);
  // Permanent storage: said plainly, in the label too, with the password warning.
  const pomf = storageByName('pomf2')!;
  assert.equal(keptUntil(pomf), 'permanently');
  assert.match(choiceLabel(pomf), /^Pomf \(pomf2\.lain\.la\): cannot delete, keeps files permanently$/);
  assert.match(cannotDeleteNote(pomf), /keeps every file permanently/);
  assert.match(cannotDeleteNote(pomf), /for good/);
  assert.match(cannotDeleteNote(pomf), /password/);
  assert.doesNotMatch(cannotDeleteNote(storageByName('quax')), /password/);
});

test('expiry choices stop at the maximum of the storage', () => {
  const values = (name: string) => expiryChoices(storageByName(name)!).map((o) => `${o.value}=${o.label}`);
  assert.deepEqual(values('local'), ['1h=1 hour', '24h=1 day', '72h=3 days', '168h=7 days']);
  assert.deepEqual(values('filebin'), ['1h=1 hour', '24h=1 day', '72h=3 days', '144h=6 days']);
  assert.deepEqual(values('uguu'), ['1h=1 hour', '2h=2 hours']);
  assert.deepEqual(values('tmpfiles'), ['1h=1 hour', '24h=1 day', '47h=47 hours']);
  assert.deepEqual(values('tempsh'), ['1h=1 hour', '24h=1 day', '48h=2 days']);
  assert.deepEqual(values('quax'), ['1h=1 hour', '24h=1 day', '72h=3 days', '144h=6 days']);
  assert.deepEqual(values('pomf2'), ['1h=1 hour', '24h=1 day', '72h=3 days', '168h=7 days']);
  assert.equal(hoursLabel(47), '47 hours');
  assert.equal(hoursLabel(2), '2 hours');
  assert.equal(hoursLabel(24), '1 day');
});

test('every choice and the management page say what deleting does at the service', () => {
  assert.equal(choiceLabel(storageByName('local')!), 'FileBunny');
  assert.equal(choiceLabel(storageByName('filebin')!), 'Filebin (filebin.net)');
  assert.equal(choiceLabel(storageByName('tmpfiles')!), 'tmpfiles.org: cannot delete, keeps files for 2 days');
  assert.equal(choiceLabel(storageByName('quax')!), 'qu.ax: cannot delete, keeps files for 7 days');
  assert.match(deleteNote(storageByName('local')!), /removes them there at once/);
  assert.match(deleteNote(storageByName('filebin')!), /asks Filebin to delete them/);
  assert.match(deleteNote(storageByName('quax')!), /qu\.ax, which cannot delete them: the encrypted copies stay there until 7 days after/);
  assert.match(deleteNote(storageByName('pomf2')!), /stay there permanently/);
  for (const s of storages) assert.notEqual(deleteNote(s), '', s.name);
});

test('services that do not work right now are shown but cannot be picked', () => {
  const filebin = storageByName('filebin')!;
  const quax = storageByName('quax')!;
  const local = storageByName('local')!;
  const down = new Set(['filebin', 'quax']);
  assert.equal(unavailableNow('quax', down), true);
  assert.equal(unavailableNow('quax', null), false);
  assert.equal(unavailableNow('pomf2', down), false);
  assert.equal(unavailableNow('local', new Set(['local'])), false);
  // Only through the server: cannot be picked.
  assert.equal(choiceDisabled(quax, down, true), true);
  assert.equal(choiceDisabled(quax, down, false), true);
  // Filebin still works directly from the browser on the send page.
  assert.equal(choiceDisabled(filebin, down, true), false);
  assert.equal(choiceDisabled(filebin, down, false), true);
  assert.equal(choiceDisabled(local, down, true), false);
  assert.equal(choiceDisabled(quax, null, true), false);
  assert.equal(choiceLabel(filebin, true), 'Filebin (filebin.net), not available right now');
  assert.equal(choiceLabel(quax, true), 'qu.ax: cannot delete, keeps files for 7 days, not available right now');
  assert.equal(choiceLabel(quax), 'qu.ax: cannot delete, keeps files for 7 days');
});
