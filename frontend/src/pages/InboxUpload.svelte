<script lang="ts">
  // Sending to an upload link. The key comes from the server, but the link
  // carries its fingerprint: if they differ, nothing is encrypted or sent,
  // so a server (or database) that swapped the key is caught.
  import { onMount, tick } from 'svelte';
  import { revealResult } from '../lib/reveal.ts';
  import { ApiError, inboxInfo, uploadToInbox, type InboxInfo } from '../lib/api.ts';
  import { encrypt, readPublicKeys, unusableText, type KeyInfo } from '../lib/crypto.ts';
  import { linkFingerprint } from '../lib/route.ts';
  import { formatBytes, formatDate } from '../lib/format.ts';
  import { cannotDelete, cannotDeleteNote, storageByName, storageLabel } from '../lib/storage.ts';
  import ErrorMessage from '../components/ErrorMessage.svelte';
  import WorkProgress from '../components/WorkProgress.svelte';
  import Info from '../components/Info.svelte';
  import FingerprintQR from '../components/FingerprintQR.svelte';
  import CameraCapture, { type Photo } from '../components/CameraCapture.svelte';
  import { photoName } from '../lib/camera.ts';
  import AudioCapture, { type Recording } from '../components/AudioCapture.svelte';
  import { audioName } from '../lib/audio.ts';

  let { id, fingerprint }: { id: string; fingerprint: string } = $props();

  let info = $state.raw<InboxInfo | null | undefined>(undefined); // undefined: loading
  let key = $state.raw<KeyInfo | null>(null);
  let keyProblem = $state('');

  let what = $state<'text' | 'file' | 'photo' | 'audio'>('text');
  let text = $state('');
  let file = $state<File | null>(null);
  // Raw: a Blob must not be wrapped in a proxy. Only in memory, see
  // CameraCapture.
  let photo = $state.raw<Photo | null>(null);
  $effect(() => {
    if (what !== 'photo') photo = null;
  });
  // The same for a recording, see AudioCapture; recordingNow while the
  // microphone is on.
  let recording = $state.raw<Recording | null>(null);
  let recordingNow = $state(false);
  $effect(() => {
    if (what !== 'audio') recording = null;
  });
  let busy = $state(false);
  let sent = $state(0);
  /** Progress of the proof of work, null before it starts. */
  let work = $state<number | null>(null);
  let error = $state('');
  let done = $state<{ what: string; size: number } | null>(null);
  let controller: AbortController | null = null;

  onMount(load);

  async function load() {
    try {
      info = await inboxInfo(id);
    } catch {
      error = 'Could not reach the server. Try again later.';
      return;
    }
    if (!info) return;
    try {
      const keys = await readPublicKeys(info.publicKey);
      const match = keys.length === 1 && linkFingerprint(keys[0]!.fingerprint) === fingerprint ? keys[0]! : null;
      if (!match) {
        keyProblem =
          'The key the server sent does not match this link. Do not send anything, and tell the person who gave you the link.';
      } else if (!match.canEncrypt) {
        keyProblem = `The key of this upload link cannot be used: ${unusableText(match.unusable)}.`;
      } else {
        key = match;
      }
    } catch {
      keyProblem = 'The server sent something that is not a valid public key. Do not send anything.';
    }
  }

  const size = $derived(
    what === 'file' ? (file?.size ?? 0) : what === 'photo' ? (photo?.blob.size ?? 0) : what === 'audio' ? (recording?.blob.size ?? 0) : new TextEncoder().encode(text).length,
  );
  // OpenPGP adds a little; the server checks the exact ciphertext size.
  const tooLarge = $derived(info ? size > info.maxFileSize - 1024 : false);
  const ready = $derived(
    key !== null && (what === 'text' ? text.length > 0 : what === 'photo' ? photo !== null : what === 'audio' ? recording !== null && !recordingNow : file !== null) && !tooLarge,
  );
  let tried = $state(false);
  // Too large is shown under the field already.
  const missing = $derived(
    !tried || ready || tooLarge
      ? ''
      : what === 'text'
        ? 'Type a message first.'
        : what === 'photo'
          ? 'Take a photo first.'
          : what === 'audio'
            ? recordingNow
              ? 'Stop the recording first.'
              : 'Record something first.'
          : 'Choose a file first.',
  );

  function pickFile(e: Event & { currentTarget: HTMLInputElement }) {
    file = e.currentTarget.files?.[0] ?? null;
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (busy || !key) return;
    // The button stays enabled and says what is missing.
    if (!ready) {
      tried = true;
      document.getElementById('inbox-content')?.focus();
      return;
    }
    busy = true;
    error = '';
    sent = 0;
    work = null;
    controller = new AbortController();
    // The status shows below the button: on a phone that is often just
    // off the screen.
    tick().then(() => document.getElementById('inbox-busy')?.scrollIntoView({ block: 'nearest' }));
    try {
      const plaintext =
        what === 'text'
          ? { kind: 'text' as const, text }
          : what === 'photo'
            ? { kind: 'file' as const, name: photoName(), data: photo!.blob.stream() }
            : what === 'audio'
              ? { kind: 'file' as const, name: audioName(recording!.ext), data: recording!.blob.stream() }
            : { kind: 'file' as const, name: file!.name, data: file!.stream() };
      const ciphertext = await encrypt(plaintext, { publicKeys: [key.key] });
      const stored = await uploadToInbox(id, ciphertext, (n) => (sent = n), controller.signal, (d) => (work = d));
      done = { what: what === 'file' ? file!.name : what === 'photo' ? 'Your photo' : what === 'audio' ? 'Your recording' : 'Your message', size: stored };
      // Sent: the photo or recording is not needed in this page any more.
      photo = null;
      recording = null;
      await tick();
      revealResult();
    } catch (err) {
      if (controller.signal.aborted) error = 'Upload canceled.';
      else if (err instanceof ApiError && err.status === 409) error = 'This upload link is full.';
      else if (err instanceof ApiError && err.status === 404) error = 'This upload link has expired or was revoked.';
      else if (err instanceof ApiError && err.status === 503) error = 'The storage behind this upload link is not available right now. Try again later.';
      else if (err instanceof ApiError) error = `Upload failed: ${err.message}`;
      else error = 'Encryption or upload failed. Check your connection and try again.';
    } finally {
      busy = false;
      controller = null;
    }
  }

  async function again() {
    done = null;
    tried = false;
    text = '';
    file = null;
    photo = null;
    recording = null;
    info = await inboxInfo(id).catch(() => info);
  }
</script>

<h1>Send to an upload link</h1>

{#if info === undefined && !error}
  <p>Loading…</p>
{:else if info === null}
  <p>This upload link does not exist, has expired or was revoked.</p>
{:else if keyProblem}
  <p class="warning" role="alert">{keyProblem}</p>
{:else if done}
  <p class="ok" role="status">
    {done.what} was encrypted and uploaded ({formatBytes(done.size)}). Only the owner of this upload link can open it,
    with their private key.
  </p>
  <p class="note">FileBunny does not notify the recipient; they see it when they check their upload link.</p>
  <button type="button" onclick={again}>Send something else</button>
{:else if info && key}
  <section class="recipients" aria-labelledby="inbox-recipient">
    <h3 id="inbox-recipient">Encrypted for</h3>
    <div class="key chosen">
      {#each key.userIDs as uid (uid)}<div class="uid">{uid}</div>{/each}
      <code class="fingerprint">{key.fingerprint}</code>
      <FingerprintQR fingerprint={key.fingerprint} />
    </div>
    <p class="note">
      The key matches the fingerprint in this link.
      <Info label="About this check">
        The link you received contains the key's fingerprint. This page computed the fingerprint of the key the server
        sent and compared the two: a changed database or a swapped key is caught, and nothing is sent. If you got the
        link through a channel you trust, the key belongs to whoever gave it to you. The check runs in code from this
        server, so it cannot protect against a fully compromised server; the signed single HTML file (later) can.
      </Info>
    </p>
  </section>

  {#if info.uploadsLeft === 0 || info.maxFileSize === 0}
    <p class="notice">This upload link is full.</p>
  {:else}
    <p class="note">
      Open until {formatDate(info.expiresAt)}; {info.uploadsLeft} {info.uploadsLeft === 1 ? 'upload' : 'uploads'} and
      {formatBytes(info.maxFileSize)} left.{#if info.storage}
        Kept at {storageLabel(info.storage)} through FileBunny: {storageLabel(info.storage)} sees this server, not you.{/if}
    </p>
    {#if cannotDelete(storageByName(info.storage)) && info.storage}
      <p class="note">{cannotDeleteNote(storageByName(info.storage))}</p>
    {/if}
    <form onsubmit={submit}>
      <fieldset disabled={busy}>
        <legend>What do you want to send?</legend>
        <div class="choice">
          <label><input type="radio" bind:group={what} value="text" /> Text</label>
          <label><input type="radio" bind:group={what} value="file" /> File</label>
          <label><input type="radio" bind:group={what} value="photo" /> Photo</label>
          <label><input type="radio" bind:group={what} value="audio" /> Audio</label>
        </div>
        {#if what === 'text'}
          <label class="field">
            <span>Message</span>
            <textarea id="inbox-content" bind:value={text} rows="8" spellcheck="false"></textarea>
          </label>
        {:else if what === 'photo'}
          <CameraCapture id="inbox-content" bind:photo />
        {:else if what === 'audio'}
          <AudioCapture id="inbox-content" bind:recording bind:active={recordingNow} />
        {:else}
          <label class="field">
            <span>File (max {formatBytes(info.maxFileSize)})</span>
            <input id="inbox-content" type="file" onchange={pickFile} />
          </label>
          {#if file}<p class="note">{file.name}, {formatBytes(file.size)}</p>{/if}
        {/if}
        {#if tooLarge}<p class="error">Too large for what this link has left.</p>{/if}
      </fieldset>
      <ErrorMessage error={missing || error} />
      {#if busy}
        <div id="inbox-busy">
          {#if work !== null && work < 1}
            <WorkProgress done={work} />
          {:else}
            {#if sent === 0}<p class="note" role="status">Encrypting and preparing the upload…</p>{/if}
            <progress max={size} value={Math.min(sent, size)}></progress>
          {/if}
          <button type="button" onclick={() => controller?.abort()}>Cancel</button>
        </div>
      {:else}
        <button type="submit" class="primary">Encrypt and send</button>
      {/if}
      <p class="note">Encrypted in this browser before it is sent. The server only gets ciphertext.</p>
    </form>
  {/if}
{/if}
<ErrorMessage error={info === undefined ? error : ''} />
