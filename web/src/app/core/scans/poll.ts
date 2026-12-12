import { DOCUMENT } from '@angular/common';
import { DestroyRef, Signal, effect, inject, signal, untracked } from '@angular/core';

import { SCAN_POLL_MS } from './scans.model';

/**
 * Calls tick every SCAN_POLL_MS while active() is true and the page is
 * visible. Polling pauses while the tab is hidden and ticks at once when it
 * is shown again. Call it in an injection context; it stops with that
 * context's DestroyRef.
 */
export function pollWhile(active: Signal<boolean>, tick: () => void): void {
  const doc = inject(DOCUMENT);
  const visible = signal(doc.visibilityState !== 'hidden');
  let timer: ReturnType<typeof setInterval> | undefined;

  const onVisibility = () => {
    const now = doc.visibilityState !== 'hidden';
    if (now && !visible() && untracked(active)) tick();
    visible.set(now);
  };
  doc.addEventListener('visibilitychange', onVisibility);

  const ref = effect(() => {
    const on = active() && visible();
    if (on && timer === undefined) timer = setInterval(tick, SCAN_POLL_MS);
    else if (!on && timer !== undefined) stop();
  });

  function stop() {
    clearInterval(timer);
    timer = undefined;
  }

  inject(DestroyRef).onDestroy(() => {
    doc.removeEventListener('visibilitychange', onVisibility);
    stop();
    ref.destroy();
  });
}
