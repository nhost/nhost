// Animates a collapsible body (Prompt, CodeCollapse) between its collapsed
// height and its full height. CSS can't transition to or from an automatic
// height in every browser, so the current height is pinned inline, the
// max-height is transitioned to the target, and the inline styles are removed
// when it ends. The body hides overflow while it moves.

const duration = 320;
// Ease-out (quartic): a quick start that slows gradually into place.
const easing = 'cubic-bezier(0.25, 1, 0.5, 1)';

const reduceMotion = () =>
  window.matchMedia('(prefers-reduced-motion: reduce)').matches;

function animate(
  body: HTMLElement,
  from: number,
  to: number,
  onFrame: () => void,
  done: () => void,
) {
  if (reduceMotion() || from === to) {
    // expand and collapse pin the start height inline; with nothing to animate,
    // drop it so the component's own CSS height applies. onFrame still runs
    // once: collapse's scroll correction is an instant jump, not motion, so
    // the toggle stays in place with reduced motion too.
    body.style.removeProperty('max-height');
    onFrame();
    done();
    return;
  }
  body.style.maxHeight = `${from}px`;
  body.style.overflow = 'hidden';
  body.getBoundingClientRect(); // Commit the start height before transitioning.
  body.style.transition = `max-height ${duration}ms ${easing}`;
  body.style.maxHeight = `${to}px`;

  let finished = false;
  const frame = () => {
    if (finished) return;
    onFrame();
    requestAnimationFrame(frame);
  };
  const onEnd = (e: TransitionEvent) => {
    if (e.target === body) finish();
  };
  const finish = () => {
    if (finished) return;
    finished = true;
    body.removeEventListener('transitionend', onEnd);
    body.style.removeProperty('max-height');
    body.style.removeProperty('overflow');
    body.style.removeProperty('transition');
    onFrame();
    done();
  };
  body.addEventListener('transitionend', onEnd);
  requestAnimationFrame(frame);
  // In case the transition is cancelled or never starts.
  setTimeout(finish, duration + 100);
}

// Expands: `apply` switches the component to its expanded state (removing the
// CSS height limit) while the inline max-height holds the collapsed height.
export function expand(body: HTMLElement, apply: () => void) {
  const from = body.clientHeight;
  body.style.maxHeight = `${from}px`;
  apply();
  animate(
    body,
    from,
    body.scrollHeight,
    () => {},
    () => {},
  );
}

// Collapses to `collapsedHeight`: `apply` switches the component back to its
// collapsed state while the inline max-height holds the full height.
//
// When the body's top is above the visible area (the reader is partway down
// it), the page scrolls along so `anchor`, the toggle, stays where it was on
// screen: the box shrinks up into view under the pointer, and nothing has to
// scroll back once it ends.
export function collapse(
  body: HTMLElement,
  collapsedHeight: number,
  apply: () => void,
  anchor: HTMLElement,
  done = () => {},
) {
  const from = body.clientHeight;
  const visibleTop =
    Number.parseFloat(
      getComputedStyle(document.documentElement).scrollPaddingTop,
    ) || 0;
  const keepAnchor = body.getBoundingClientRect().top < visibleTop;
  const anchorTop = anchor.getBoundingClientRect().top;
  const follow = () => {
    if (!keepAnchor) return;
    const moved = anchor.getBoundingClientRect().top - anchorTop;
    if (moved) window.scrollBy({ top: moved, behavior: 'instant' });
  };
  body.style.maxHeight = `${from}px`;
  apply();
  animate(body, from, collapsedHeight, follow, done);
}
