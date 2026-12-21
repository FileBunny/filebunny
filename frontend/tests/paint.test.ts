import { test } from 'node:test';
import assert from 'node:assert/strict';
import { nextPaint } from '../src/lib/paint.ts';

test('nextPaint resolves only after the frame and a task after it', async () => {
  const order: string[] = [];
  const frames: (() => void)[] = [];
  const g = globalThis as unknown as { requestAnimationFrame?: (cb: () => void) => number };
  const saved = g.requestAnimationFrame;
  g.requestAnimationFrame = (cb) => {
    frames.push(cb);
    return frames.length;
  };
  try {
    const done = nextPaint().then(() => order.push('resolved'));
    await Promise.resolve();
    await new Promise((r) => setTimeout(r, 0));
    assert.deepEqual(order, [], 'must wait for the frame');
    order.push('frame');
    frames.shift()!();
    await done;
    assert.deepEqual(order, ['frame', 'resolved']);
  } finally {
    g.requestAnimationFrame = saved;
  }
});
