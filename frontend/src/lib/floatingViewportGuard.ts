/**
 * App-wide Viewport Collision Guard for Floating Menus, Popovers & Select Portals.
 *
 * Craft UI floating overlays render via createPortal into document.body with
 * position:fixed, and default bottom placement can clip below the bottom edge
 * of short/scrolled viewports. This guard measures the actual rendered portal
 * rect on open/scroll/resize and flips upward above the open trigger (or clamps
 * cleanly inside the viewport with overflow-y:auto), covering every UiDropdownMenu,
 * UiPopover, UiSelect(portal), UiPopconfirm, and UiCombobox app-wide.
 */

const FLOATING_SELECTOR = [
  '.ui-menu',
  '.ui-popover',
  '.ui-select-menu',
  '.ui-select-listbox',
  '.ui-combobox-menu',
  '.ui-popconfirm',
  '[role="menu"]',
  '[role="listbox"]',
].join(', ');

const EDGE_MARGIN = 12;
const TRIGGER_GAP = 6;

function findFixedWrapper(panel: HTMLElement): HTMLElement | null {
  let cur: HTMLElement | null = panel.parentElement;
  while (cur && cur !== document.body) {
    if (cur.style.position === 'fixed' || getComputedStyle(cur).position === 'fixed') {
      return cur;
    }
    cur = cur.parentElement;
  }
  return null;
}

function findMatchingOpenTrigger(panelRect: DOMRect): DOMRect | null {
  const candidates = Array.from(
    document.querySelectorAll<HTMLElement>('[aria-expanded="true"]'),
  );
  if (candidates.length === 0) return null;

  let best: DOMRect | null = null;
  let bestScore = Number.POSITIVE_INFINITY;
  const panelCx = panelRect.left + panelRect.width / 2;

  for (const el of candidates) {
    if (el.closest('.ui-menu, .ui-popover, .ui-select-menu')) continue;
    const r = el.getBoundingClientRect();
    if (r.width === 0 && r.height === 0) continue;
    const horizDist = Math.abs(r.left + r.width / 2 - panelCx);
    const vertDist = Math.min(Math.abs(panelRect.top - r.bottom), Math.abs(r.top - panelRect.bottom));
    const isMenuTrigger = el.getAttribute('aria-haspopup') === 'menu' || el.getAttribute('aria-haspopup') === 'listbox';
    const score = vertDist * 2 + horizDist - (isMenuTrigger ? 80 : 0);
    if (score < bestScore) {
      bestScore = score;
      best = r;
    }
  }
  return best;
}

function adjustFloatingPanel(panel: HTMLElement): void {
  if (!panel.isConnected) return;
  const wrapper = findFixedWrapper(panel);
  if (!wrapper) return;

  const vw = window.innerWidth;
  const vh = window.innerHeight;
  if (vw <= 0 || vh <= 0) return;

  // Allow tall menus to stay scrollable inside short windows
  const maxAllowedH = Math.max(120, vh - EDGE_MARGIN * 2);
  panel.style.maxHeight = `${maxAllowedH}px`;
  if (!panel.style.overflowY) {
    panel.style.overflowY = 'auto';
  }

  const rect = panel.getBoundingClientRect();
  if (rect.width === 0 || rect.height === 0) return;

  let deltaY = 0;
  let deltaX = 0;

  if (rect.bottom > vh - EDGE_MARGIN) {
    const triggerRect = findMatchingOpenTrigger(rect);
    if (triggerRect && triggerRect.top - EDGE_MARGIN >= Math.min(rect.height, maxAllowedH) + TRIGGER_GAP) {
      // Cleanly flip above the trigger button
      const desiredTop = triggerRect.top - rect.height - TRIGGER_GAP;
      deltaY = desiredTop - rect.top;
    } else if (triggerRect && triggerRect.top > vh - triggerRect.bottom) {
      // More space above than below: flip upward and clamp to top margin
      const desiredTop = Math.max(EDGE_MARGIN, triggerRect.top - rect.height - TRIGGER_GAP);
      deltaY = desiredTop - rect.top;
    } else {
      // Clamp cleanly inside bottom edge
      deltaY = vh - EDGE_MARGIN - rect.bottom;
    }
  }

  if (rect.top + deltaY < EDGE_MARGIN) {
    deltaY = EDGE_MARGIN - rect.top;
  }

  if (rect.right > vw - EDGE_MARGIN) {
    deltaX = vw - EDGE_MARGIN - rect.right;
  }
  if (rect.left + deltaX < EDGE_MARGIN) {
    deltaX = EDGE_MARGIN - rect.left;
  }

  if (Math.abs(deltaY) >= 1) {
    const curTop = parseFloat(wrapper.style.top || '0');
    if (Number.isFinite(curTop)) {
      wrapper.style.top = `${Math.round(curTop + deltaY)}px`;
    }
  }
  if (Math.abs(deltaX) >= 1) {
    const curLeft = parseFloat(wrapper.style.left || '0');
    if (Number.isFinite(curLeft)) {
      wrapper.style.left = `${Math.round(curLeft + deltaX)}px`;
    }
  }
}

export function installFloatingViewportGuard(): () => void {
  if (typeof window === 'undefined' || typeof document === 'undefined') {
    return () => {};
  }

  let rafId = 0;
  const runAdjust = () => {
    rafId = 0;
    const directPortals = Array.from(document.body.children) as HTMLElement[];
    for (const child of directPortals) {
      if (child.id === 'root') continue;
      const panels = child.querySelectorAll<HTMLElement>(FLOATING_SELECTOR);
      panels.forEach((p) => adjustFloatingPanel(p));
    }
  };

  const scheduleAdjust = () => {
    if (!rafId) {
      rafId = requestAnimationFrame(() => {
        rafId = requestAnimationFrame(runAdjust);
      });
    }
  };

  const observer = new MutationObserver((mutations) => {
    for (const m of mutations) {
      if (m.addedNodes.length > 0) {
        scheduleAdjust();
        break;
      }
    }
  });
  observer.observe(document.body, { childList: true });

  window.addEventListener('resize', scheduleAdjust, { passive: true });
  window.addEventListener('scroll', scheduleAdjust, { capture: true, passive: true });

  return () => {
    if (rafId) cancelAnimationFrame(rafId);
    observer.disconnect();
    window.removeEventListener('resize', scheduleAdjust);
    window.removeEventListener('scroll', scheduleAdjust, true);
  };
}
