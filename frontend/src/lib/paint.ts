// Decrypting a large file keeps the main thread busy until it is done
// (no workers: the single HTML file has no extra assets). A status set
// just before it is in the DOM, but the browser only paints when the
// thread is free, so it never shows. This waits for that paint.

/** Resolves after the browser has painted the current DOM. */
export function nextPaint(): Promise<void> {
  // A requestAnimationFrame callback runs just before a paint; a timeout
  // set there runs after it.
  return new Promise((resolve) => requestAnimationFrame(() => setTimeout(resolve, 0)));
}
