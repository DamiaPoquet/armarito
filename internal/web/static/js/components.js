// Custom interactive elements (toast messages, quantity steppers, and camera barcode scanner).

function trComp(key, vars = {}) {
  let dict = {};
  try { dict = JSON.parse(document.getElementById('armarito-i18n')?.textContent || '{}'); } catch {}
  let msg = dict[key] || key;
  for (const [k, v] of Object.entries(vars)) {
    msg = msg.replaceAll(`{${k}}`, String(v));
  }
  return msg;
}

const toastTemplate = document.createElement('template');
toastTemplate.innerHTML = `
<style>
  *, *::before, *::after { box-sizing: border-box; }
  :host {
    position: fixed; bottom: calc(var(--dock) + var(--safe) + .85rem); right: min(4vw, 1.35rem);
    pointer-events: none; z-index: 25;
  }
  #stack { display: grid; gap: .5rem; justify-items: end; }
  .toast {
    pointer-events: auto; display: flex; align-items: center; gap: .45rem;
    padding: .38rem .35rem .38rem .95rem; max-width: min(440px, calc(100vw - 1.5rem));
    background: var(--text); color: var(--surface); box-shadow: var(--shadow-md, 0 8px 28px #172a2029);
    border-radius: 14px; font-size: .92rem; font-weight: 540; line-height: 1.3;
  }
  @media (max-width: 600px) {
    :host { left: max(.75rem, env(safe-area-inset-left)); right: max(.75rem, env(safe-area-inset-right)); }
    #stack { justify-items: stretch; }
    .toast { max-width: none; width: 100%; }
  }
  @media (prefers-reduced-motion: no-preference) {
    .toast { animation: toast-in .18s cubic-bezier(.22, 1, .36, 1); }
    @keyframes toast-in { from { opacity: 0; transform: translateY(10px) scale(.97); } }
  }
  .toast span { flex: 1; min-width: 0; overflow-wrap: break-word; }
  button, a {
    text-decoration: none; display: inline-flex; align-items: center; justify-content: center;
    font: inherit; font-size: .9rem; font-weight: 700; line-height: 1; border: 0; border-radius: 10px;
    color: var(--fresh-fg); background: var(--fresh-bg); cursor: pointer;
    min-height: 44px; padding: .35rem .85rem;
    flex: none; white-space: nowrap; overflow-wrap: normal;
  }
  .toast button:not(.dismiss), .toast a { max-width: 46%; white-space: normal; text-align: center; line-height: 1.15; }
  button.dismiss { font-size: 1.35rem; width: 44px; min-width: 44px; padding: 0; background: transparent; color: inherit; }
  .toast.error { background: var(--expired-bg); color: var(--expired-fg); border: 1px solid currentColor; }
  button:focus-visible { outline: 3px solid var(--ring); outline-offset: 2px; }
</style>
<div id="stack" role="status" aria-live="polite"></div>
`;

class ArmaritoToastHost extends HTMLElement {
  constructor() {
    super();
    if (!this.shadowRoot) {
      this.attachShadow({ mode: 'open' });
      this.shadowRoot.append(toastTemplate.content.cloneNode(true));
    }
  }

  show(message, { undoTxId = '', listID = 0, isError = false, duration = undoTxId ? 10000 : 4500 } = {}) {
    const stack = this.shadowRoot.getElementById('stack');
    if (!stack) return;
    const item = document.createElement('div');
    item.className = 'toast' + (isError ? ' error' : '');
    const text = document.createElement('span');
    text.textContent = message;
    item.append(text);

    if (listID) {
      const link = document.createElement('a');
      const base = document.querySelector('meta[name="armarito-base"]')?.content || '';
      link.href = base + '/shopping/' + listID;
      link.textContent = trComp('js.open_list');
      item.append(link);
    }
    if (undoTxId) {
      const btn = document.createElement('button');
      btn.type = 'button';
      // Reversing stock does not recreate a deleted list item or reopen a meal.
      btn.textContent = trComp(document.querySelector('.checklist,.week') ? 'js.undo_stock' : 'js.undo');
      btn.addEventListener('click', async () => {
        btn.disabled = true;
        try {
          const base = document.querySelector('meta[name="armarito-base"]')?.content || '';
          const r = await fetch(base + '/api/v1/stock/transactions/' + encodeURIComponent(undoTxId) + '/undo', { method: 'POST' });
          if (!r.ok) {
            const problem = await r.json().catch(() => ({}));
            throw new Error(problem.detail || trComp('js.undo_failed'));
          }
          document.dispatchEvent(new Event('stock-undone'));
          item.remove();
        } catch (error) {
          this.show(error.message, { isError: true });
          btn.disabled = false;
        }
      });
      item.append(btn);
    }

    const close = document.createElement('button');
    close.className = 'dismiss';
    close.setAttribute('aria-label', trComp('js.close'));
    close.textContent = '×';
    close.onclick = () => item.remove();
    item.append(close);
    stack.append(item);
    // Keep rapid batch entry from hiding the list behind a stack of notices.
    while (stack.childElementCount > 2) stack.firstElementChild.remove();
    const dismiss = () => {
      if (item.isConnected && item.matches(':focus-within,:hover')) setTimeout(dismiss, 1500);
      else item.remove();
    };
    setTimeout(dismiss, duration);
  }
}

const stepperTemplate = document.createElement('template');
stepperTemplate.innerHTML = `
<style>
  *, *::before, *::after { box-sizing: border-box; }
  :host { display: inline-flex; align-items: center; gap: .3rem; }
  button { inline-size: 44px; block-size: 44px; border-radius: 9px; border: 1px solid var(--border-strong, #7d9083); background: var(--surface, #fff); color: var(--text, #1a2820); font-size: 1.15rem; font-weight: 700; cursor: pointer; transition: background-color .14s, border-color .14s, scale .12s; }
  button:hover { background: var(--hover, #f2f5eb); border-color: var(--accent, #145b43); color: var(--accent, #145b43); }
  button:active { scale: .96; }
  ::slotted(input) { text-align: center; inline-size: 3.8rem !important; padding-inline: .35rem !important; }
</style>
<button type="button" id="dec" aria-label="Decrease">−</button>
<slot></slot>
<button type="button" id="inc" aria-label="Increase">+</button>
`;

class ArmaritoQtyStepper extends HTMLElement {
  constructor() {
    super();
    if (!this.shadowRoot) {
      this.attachShadow({ mode: 'open' });
      this.shadowRoot.append(stepperTemplate.content.cloneNode(true));
      this.shadowRoot.getElementById('dec').setAttribute('aria-label', trComp('js.decrease'));
      this.shadowRoot.getElementById('inc').setAttribute('aria-label', trComp('js.increase'));
    }
    const step = () => Number(this.getAttribute('step') || 1);
    const input = () => this.querySelector('input');
    this.shadowRoot.getElementById('dec')?.addEventListener('click', () => {
      const el = input();
      if (!el) return;
      const min = el.min !== '' ? Number(el.min) : 0;
      const next = Math.max(min, Number(el.value || 0) - step());
      el.value = String(Math.round(next * 10000) / 10000);
      el.dispatchEvent(new Event('input', { bubbles: true }));
      el.dispatchEvent(new Event('change', { bubbles: true }));
    });
    this.shadowRoot.getElementById('inc')?.addEventListener('click', () => {
      const el = input();
      if (!el) return;
      const next = Number(el.value || 0) + step();
      el.value = String(Math.round(next * 10000) / 10000);
      el.dispatchEvent(new Event('input', { bubbles: true }));
      el.dispatchEvent(new Event('change', { bubbles: true }));
    });
  }
}

class ArmaritoScanner extends HTMLElement {
  constructor() {
    super();
    if (!this.shadowRoot) {
      this.attachShadow({ mode: 'open' });
    }
    this._stream = null;
    this._raf = 0;
    this._timer = 0;
    this._skipped = false;
    this._lastCode = '';
    this._lastTs = 0;
    this._onVisibility = () => {
      if (this._stream && !document.hidden && !this._skipped && !this._raf && !this._timer) {
        this._scheduleNext?.();
      }
    };
  }

  connectedCallback() {
    const startBtn = this.shadowRoot?.getElementById('start-cam');
    const stopBtn = this.shadowRoot?.getElementById('stop-cam');
    const torchBtn = this.shadowRoot?.getElementById('torch-btn');
    const status = this.shadowRoot?.getElementById('cam-status');
    const video = this.shadowRoot?.getElementById('cam-video');

    if (!startBtn) return;
    if (!window.isSecureContext || !navigator.mediaDevices?.getUserMedia) {
      this.shadowRoot.querySelector('.cam-box').classList.add('compact');
      startBtn.hidden = true;
      status.textContent = trComp(window.isSecureContext ? 'js.cam_unsupported' : 'js.cam_insecure');
      return;
    }
    if (!startBtn.__bound) {
      startBtn.__bound = true;
      startBtn.addEventListener('click', () => this.startCamera(video, status, torchBtn));
    }
    if (stopBtn && !stopBtn.__bound) {
      stopBtn.__bound = true;
      stopBtn.addEventListener('click', () => this.stopCamera(status));
    }
    if (torchBtn && !torchBtn.__bound) {
      torchBtn.__bound = true;
      torchBtn.addEventListener('click', () => this.toggleTorch(torchBtn));
    }
    if (!this.__visBound) {
      this.__visBound = true;
      document.addEventListener('visibilitychange', this._onVisibility);
      this.addEventListener('contentvisibilityautostatechange', (e) => {
        this._skipped = !!e.skipped;
        if (!this._skipped) this._onVisibility();
      });
    }
  }

  disconnectedCallback() {
    this.stopCamera();
    if (this.__visBound) {
      document.removeEventListener('visibilitychange', this._onVisibility);
      this.__visBound = false;
    }
  }

  async _createDetector() {
    const wanted = ['ean_13', 'ean_8', 'upc_a', 'upc_e', 'code_128', 'qr_code', 'data_matrix'];
    if (typeof window.BarcodeDetector === 'function') {
      try {
        const supported = typeof window.BarcodeDetector.getSupportedFormats === 'function'
          ? await window.BarcodeDetector.getSupportedFormats()
          : wanted;
        const formats = wanted.filter((f) => supported.includes(f));
        if (formats.length > 0) {
          return { detector: new window.BarcodeDetector({ formats }), native: true };
        }
      } catch {}
    }
    const { FallbackBarcodeDetector } = await import('./barcode1d.js?v=4');
    return {
      detector: new FallbackBarcodeDetector({ formats: ['ean_13', 'ean_8', 'upc_a', 'upc_e', 'code_128'] }),
      native: false,
    };
  }

  async startCamera(video, status, torchBtn) {
    const start = this.shadowRoot.getElementById('start-cam');
    const box = this.shadowRoot.querySelector('.cam-box');
    start.disabled = true;
    status?.setAttribute('aria-busy', 'true');
    let stream = null;
    try {
      // Invoke getUserMedia first inside the user-gesture turn (required by iOS Safari).
      const streamPromise = navigator.mediaDevices.getUserMedia({
        video: {
          facingMode: { ideal: 'environment' },
          width: { ideal: 1280 },
          height: { ideal: 720 },
        },
        audio: false,
      });
      const detectorPromise = this._createDetector();
      stream = await streamPromise;
      const { detector, native } = await detectorPromise;
      if (!this.isConnected) {
        stream.getTracks().forEach((t) => t.stop());
        return;
      }
      this._stream = stream;
      video.hidden = false;
      video.srcObject = this._stream;
      await video.play();
      box?.classList.add('live');
      start.hidden = true;
      this.shadowRoot.getElementById('stop-cam').hidden = false;
      this.shadowRoot.getElementById('code-art').style.display = 'none';
      if (status) status.textContent = trComp('js.cam_ready');

      const track = this._stream.getVideoTracks()[0];
      const caps = track?.getCapabilities?.();
      if (torchBtn && caps?.torch) torchBtn.hidden = false;
      if (caps?.focusMode?.includes?.('continuous')) {
        track.applyConstraints({ advanced: [{ focusMode: 'continuous' }] }).catch(() => {});
      }

      const intervalMs = native ? 0 : 110;
      const schedule = () => {
        if (this._stream !== stream || document.hidden || this._skipped) return;
        if (intervalMs > 0) {
          this._timer = setTimeout(() => {
            this._timer = 0;
            this._raf = requestAnimationFrame(tick);
          }, intervalMs);
        } else {
          this._raf = requestAnimationFrame(tick);
        }
      };
      this._scheduleNext = schedule;

      const tick = async () => {
        this._raf = 0;
        if (this._stream !== stream || document.hidden || this._skipped) return;
        try {
          if (video.readyState >= 2) {
            const codes = await detector.detect(video);
            if (this._stream !== stream) return;
            if (!codes.length && Date.now() - this._lastTs > 1200) this._lastCode = '';
            if (codes.length > 0) {
              const raw = codes[0].rawValue;
              this._lastTs = Date.now();
              if (raw && raw !== this._lastCode) {
                this._lastCode = raw;
                navigator.vibrate?.(40);
                this.dispatchEvent(new CustomEvent('barcode-detected', { detail: { code: raw }, bubbles: true, composed: true }));
              }
            }
          }
        } catch {}
        schedule();
      };
      this._raf = requestAnimationFrame(tick);
    } catch (err) {
      if (stream && this._stream !== stream) {
        stream.getTracks().forEach((t) => t.stop());
      }
      this.stopCamera();
      if (status) {
        status.textContent = err?.name === 'NotAllowedError' || err?.name === 'SecurityError'
          ? trComp('js.cam_permission_denied')
          : trComp('js.cam_unavailable', { error: err?.message || '' });
      }
    } finally {
      start.disabled = false;
      status?.removeAttribute('aria-busy');
    }
  }

  async toggleTorch(btn) {
    const track = this._stream?.getVideoTracks?.()[0];
    if (!track) return;
    const next = btn.getAttribute('aria-pressed') !== 'true';
    try {
      await track.applyConstraints({ advanced: [{ torch: next }] });
      btn.setAttribute('aria-pressed', String(next));
    } catch {}
  }

  stopCamera(status) {
    if (this._raf) cancelAnimationFrame(this._raf);
    if (this._timer) clearTimeout(this._timer);
    this._raf = 0;
    this._timer = 0;
    this._scheduleNext = null;
    if (this._stream) {
      this._stream.getTracks().forEach((t) => t.stop());
      this._stream = null;
    }
    this._lastCode = '';
    this.shadowRoot?.querySelector('.cam-box')?.classList.remove('live');
    if (!this.shadowRoot?.getElementById('start-cam')) return;
    this.shadowRoot.getElementById('start-cam').hidden = false;
    this.shadowRoot.getElementById('stop-cam').hidden = true;
    const torch = this.shadowRoot.getElementById('torch-btn');
    torch.hidden = true;
    torch.setAttribute('aria-pressed', 'false');
    this.shadowRoot.getElementById('code-art').style.display = '';
    const video = this.shadowRoot.getElementById('cam-video');
    video.hidden = true;
    video.srcObject = null;
    if (status) status.textContent = trComp('js.cam_stopped');
  }
}

export function registerWebComponents() {
  if (!customElements.get('armarito-toast-host')) customElements.define('armarito-toast-host', ArmaritoToastHost);
  if (!customElements.get('armarito-qty-stepper')) customElements.define('armarito-qty-stepper', ArmaritoQtyStepper);
  if (!customElements.get('armarito-scanner')) customElements.define('armarito-scanner', ArmaritoScanner);
}
