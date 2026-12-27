// Browser compatibility helpers so modals, buttons, animations, and calendar dates work cleanly everywhere.

let supportsDisplayTransition;
function canTransitionDisplay() {
  if (supportsDisplayTransition !== undefined) return supportsDisplayTransition;
  if (!window.CSS?.supports?.('transition-behavior', 'allow-discrete') || !document.body) {
    return false;
  }
  const probe = document.createElement('div');
  probe.style.cssText = 'transition: display 1s allow-discrete !important; display: block;';
  document.body.appendChild(probe);
  getComputedStyle(probe).display;
  probe.style.display = 'none';
  supportsDisplayTransition = getComputedStyle(probe).display === 'block';
  probe.remove();
  return supportsDisplayTransition;
}

function supportsTopLayerExit() {
  return Boolean(window.CSS?.supports?.('overlay', 'auto') && canTransitionDisplay());
}

// Smoothly animate modal exits on browsers lacking native overlay/discrete display transitions.
export async function closeDialogSmoothly(dialog) {
  if (!dialog?.open) return;
  const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
  if (!reduced && !supportsTopLayerExit()) {
    dialog.setAttribute('data-closing', '');
    const anims = dialog.getAnimations?.({ subtree: false }) || [];
    if (anims.length > 0) {
      await Promise.race([
        Promise.allSettled(anims.map((a) => a.finished)),
        new Promise((r) => setTimeout(r, 260)),
      ]);
    }
    if (!dialog.hasAttribute('data-closing')) return;
    dialog.removeAttribute('data-closing');
  }
  dialog.close();
}

// Close modal dialogs when tapping outside them on browsers without built-in closedby support.
export function initDialogLightDismissFallback() {
  if ('closedBy' in HTMLDialogElement.prototype) return;
  const outside = (e, dialog) => {
    const r = dialog.getBoundingClientRect();
    return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
  };
  const bind = (dialog) => {
    if (dialog.__armLightDismiss) return;
    dialog.__armLightDismiss = true;
    let pressedOutside = false;
    dialog.addEventListener('pointerdown', (e) => { pressedOutside = outside(e, dialog); });
    dialog.addEventListener('pointerup', (e) => {
      if (pressedOutside && outside(e, dialog)) closeDialogSmoothly(dialog);
      pressedOutside = false;
    });
  };
  document.querySelectorAll('dialog[closedby="any"]').forEach(bind);
}

// Slide mobile bottom-sheet dialogs downward to dismiss, matching native iOS sheet physics.
export function initBottomSheetSwipeDismiss() {
  const sheetQuery = window.matchMedia('(max-width: 735px)');
  const reducedMotion = () => window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
  const resetSheet = (dialog) => {
    delete dialog.dataset.dragging;
    dialog.style.removeProperty('transform');
    dialog.style.removeProperty('--backdrop-alpha');
  };

  const finishDrag = (dialog, dy, vy) => {
    const height = dialog.getBoundingClientRect().height || 300;
    const shouldClose = dy > Math.min(110, height * 0.28) || (dy > 28 && vy > 0.42);
    delete dialog.dataset.dragging;
    if (!shouldClose) {
      dialog.style.removeProperty('transform');
      dialog.style.removeProperty('--backdrop-alpha');
      return;
    }
    if (reducedMotion()) {
      resetSheet(dialog);
      dialog.close();
      return;
    }
    dialog.style.transform = 'translateY(100%)';
    dialog.style.setProperty('--backdrop-alpha', '0');
    let closed = false;
    const done = () => {
      if (closed) return;
      closed = true;
      resetSheet(dialog);
      if (dialog.open) dialog.close();
    };
    dialog.addEventListener('transitionend', done, { once: true });
    setTimeout(done, 230);
  };

  const bind = (dialog) => {
    if (dialog.__armSheetSwipe) return;
    dialog.__armSheetSwipe = true;
    dialog.addEventListener('close', () => resetSheet(dialog));

    let tracking = false;
    let dragging = false;
    let fromHeader = false;
    let startX = 0;
    let startY = 0;
    let currentY = 0;
    let lastY = 0;
    let lastT = 0;
    let prevY = 0;
    let prevT = 0;
    let activePointerId = null;

    const canStart = (target, clientY) => {
      if (!dialog.open || !sheetQuery.matches) return false;
      const rect = dialog.getBoundingClientRect();
      if (clientY < rect.top || clientY > rect.bottom) return false;
      const inCloseBtn = target?.closest?.('button[command="close"]');
      if (inCloseBtn) return false;
      const inInput = target?.closest?.('input, select, textarea');
      if (inInput) return false;
      const headerZone = Boolean(target?.closest?.('.dialog-head')) || (clientY - rect.top) <= 56;
      fromHeader = headerZone;
      return headerZone || dialog.scrollTop <= 0;
    };

    const onMove = (clientX, clientY, preventDefault) => {
      if (!tracking) return;
      const dx = clientX - startX;
      const dy = clientY - startY;
      if (!dragging) {
        if (Math.abs(dx) > 10 && Math.abs(dx) > Math.abs(dy)) {
          tracking = false;
          return;
        }
        if (dy < -8 && !fromHeader) {
          tracking = false;
          return;
        }
        if (dy > 8 && (fromHeader || dialog.scrollTop <= 0)) {
          dragging = true;
          dialog.dataset.dragging = 'true';
        } else {
          return;
        }
      }
      if (preventDefault) preventDefault();
      currentY = clientY;
      const clamped = Math.max(0, dy);
      const height = Math.max(dialog.getBoundingClientRect().height, 240);
      dialog.style.transform = `translateY(${clamped}px)`;
      dialog.style.setProperty('--backdrop-alpha', String(Math.max(0, 0.44 * (1 - clamped / height))));
      const now = performance.now();
      if (now - lastT > 16) {
        prevY = lastY;
        prevT = lastT;
        lastY = clientY;
        lastT = now;
      }
    };

    const onEnd = () => {
      if (!tracking) return;
      tracking = false;
      if (!dragging) return;
      dragging = false;
      const dy = Math.max(0, currentY - startY);
      const dt = Math.max(1, performance.now() - prevT);
      const vy = (currentY - prevY) / dt;
      finishDrag(dialog, dy, vy);
    };

    // Touch events (iOS Safari requires non-passive touchmove preventDefault to stop rubber-band scrolling).
    dialog.addEventListener('touchstart', (e) => {
      if (e.touches.length !== 1) return;
      const t = e.touches[0];
      if (!canStart(e.target, t.clientY)) return;
      tracking = true;
      dragging = false;
      startX = t.clientX;
      startY = currentY = lastY = prevY = t.clientY;
      lastT = prevT = performance.now();
    }, { passive: true });

    dialog.addEventListener('touchmove', (e) => {
      if (!tracking || e.touches.length !== 1) return;
      const t = e.touches[0];
      onMove(t.clientX, t.clientY, () => { if (e.cancelable) e.preventDefault(); });
    }, { passive: false });

    dialog.addEventListener('touchend', onEnd, { passive: true });
    dialog.addEventListener('touchcancel', () => {
      if (!tracking) return;
      tracking = false;
      dragging = false;
      resetSheet(dialog);
    }, { passive: true });

    // Mouse/pen header drag support for desktop narrow windows and touch emulation.
    dialog.addEventListener('pointerdown', (e) => {
      if (e.pointerType === 'touch' || e.button !== 0) return;
      if (!canStart(e.target, e.clientY) || !fromHeader) return;
      tracking = true;
      dragging = false;
      activePointerId = e.pointerId;
      startX = e.clientX;
      startY = currentY = lastY = prevY = e.clientY;
      lastT = prevT = performance.now();
      try { dialog.setPointerCapture(e.pointerId); } catch {}
    });

    dialog.addEventListener('pointermove', (e) => {
      if (e.pointerId !== activePointerId) return;
      onMove(e.clientX, e.clientY, null);
    });

    const endPointer = (e) => {
      if (e.pointerId !== activePointerId) return;
      activePointerId = null;
      onEnd();
    };
    dialog.addEventListener('pointerup', endPointer);
    dialog.addEventListener('pointercancel', (e) => {
      if (e.pointerId !== activePointerId) return;
      activePointerId = null;
      tracking = false;
      dragging = false;
      resetSheet(dialog);
    });
  };

  document.querySelectorAll('dialog[closedby="any"]').forEach(bind);
}

// Lift mobile bottom-sheet dialogs above the virtual keyboard on iOS Safari via visualViewport.
export function initBottomSheetKeyboardAvoidance() {
  const vv = window.visualViewport;
  if (!vv) return;
  const sheetQuery = window.matchMedia('(max-width: 735px)');
  const root = document.documentElement;
  let raf = 0;

  const clear = () => {
    root.style.removeProperty('--kb');
    root.style.removeProperty('--vvh');
    root.removeAttribute('data-kb-open');
  };

  const sync = () => {
    raf = 0;
    const openDialog = document.querySelector('dialog[open]');
    if (!openDialog || !sheetQuery.matches) {
      clear();
      return;
    }
    const kb = Math.max(0, Math.round(window.innerHeight - (vv.offsetTop + vv.height)));
    if (kb > 80) {
      root.style.setProperty('--kb', `${kb}px`);
      root.style.setProperty('--vvh', `${Math.round(vv.height)}px`);
      root.dataset.kbOpen = 'true';
      const active = document.activeElement;
      if (active && openDialog.contains(active) && active.matches?.('input, select, textarea')) {
        active.scrollIntoView({ block: 'nearest' });
      }
    } else {
      clear();
    }
  };

  const schedule = () => { if (!raf) raf = requestAnimationFrame(sync); };
  vv.addEventListener('resize', schedule);
  vv.addEventListener('scroll', schedule);
  document.addEventListener('focusin', (e) => {
    if (e.target?.closest?.('dialog[open]')) {
      schedule();
      setTimeout(schedule, 120);
    }
  });
  document.addEventListener('focusout', () => setTimeout(schedule, 80));
  document.querySelectorAll('dialog').forEach((d) => d.addEventListener('close', schedule));
}

// Support declarative open/close buttons on older browsers.
export function initInvokerCommandsFallback() {
  if ('commandForElement' in HTMLButtonElement.prototype) return;
  document.addEventListener('click', (e) => {
    const btn = e.target?.closest?.('button[commandfor][command]');
    if (!btn) return;
    const target = document.getElementById(btn.getAttribute('commandfor'));
    if (!target) return;
    const cmd = btn.getAttribute('command');
    if (cmd === 'show-modal' && typeof target.showModal === 'function') {
      if (!target.open) target.showModal();
    } else if (cmd === 'close' && typeof target.close === 'function') {
      closeDialogSmoothly(target);
    } else if (cmd === 'request-close' && typeof target.close === 'function') {
      const cancelEv = new Event('cancel', { cancelable: true });
      if (target.dispatchEvent(cancelEv)) closeDialogSmoothly(target);
    } else if (cmd === 'toggle-popover' && typeof target.togglePopover === 'function') {
      target.togglePopover();
    } else if (cmd === 'show-popover' && typeof target.showPopover === 'function') {
      target.showPopover();
    } else if (cmd === 'hide-popover' && typeof target.hidePopover === 'function') {
      target.hidePopover();
    }
  });
}

// Calendar date helper that avoids timezone day-shift bugs on expiry and meal dates.
export const PlainDate = {
  today() {
    if (typeof Temporal !== 'undefined') {
      return Temporal.Now.plainDateISO().toString();
    }
    const d = new Date();
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${y}-${m}-${day}`;
  },
  addDays(isoDate, days) {
    if (typeof Temporal !== 'undefined') {
      return Temporal.PlainDate.from(isoDate).add({ days }).toString();
    }
    const [y, m, d] = isoDate.split('-').map(Number);
    const utc = new Date(Date.UTC(y, m - 1, d + days));
    return `${utc.getUTCFullYear()}-${String(utc.getUTCMonth() + 1).padStart(2, '0')}-${String(utc.getUTCDate()).padStart(2, '0')}`;
  },
  daysUntil(fromIso, toIso) {
    if (typeof Temporal !== 'undefined') {
      return Temporal.PlainDate.from(fromIso).until(Temporal.PlainDate.from(toIso), { largestUnit: 'days' }).days;
    }
    const [fy, fm, fd] = fromIso.split('-').map(Number);
    const [ty, tm, td] = toIso.split('-').map(Number);
    return Math.round((Date.UTC(ty, tm - 1, td) - Date.UTC(fy, fm - 1, fd)) / 86400000);
  },
};
