// Rapid Scan Mode handler and session scan log.
export function initScan({ appURL, apiCall, tr, toast, escapeHTML, PlainDate }) {
  const scanForm = document.getElementById('scan-form');
  if (!scanForm) return;
  const scanResultBox = document.getElementById('scan-result');
  const scanModeHint = document.getElementById('scan-mode-hint');
  const scanHistorySection = document.getElementById('scan-history');
  const scanHistoryList = document.getElementById('scan-history-list');
  const scannerEl = document.querySelector('armarito-scanner');
  const scanInput = document.getElementById('scan-code-input');
  const scanLogKey = 'armarito-scan-log:' + (document.querySelector('meta[name="armarito-base"]')?.content || '').replace(/\/+$/, '');
  let activeScanMode = 'purchase';
  let pending = Promise.resolve();
  let latestScan = 0;

  function loadScanLog() {
    try { return JSON.parse(sessionStorage.getItem(scanLogKey) || '[]'); } catch { return []; }
  }
  function renderScanLog() {
    if (!scanHistorySection || !scanHistoryList) return;
    const log = loadScanLog();
    scanHistorySection.hidden = log.length === 0;
    scanHistoryList.innerHTML = log.map(item => `
      <li>
        <div>
          <a href="${appURL(`/products/${item.id}`)}">${escapeHTML(item.name)}</a>
          <small class="muted"> · ${escapeHTML(item.time)}</small>
        </div>
        <span class="badge ${escapeHTML(item.tone)}">${escapeHTML(item.label)}</span>
      </li>
    `).join('');
  }
  function recordScanLog(entry) {
    const log = loadScanLog();
    log.unshift(entry);
    try { sessionStorage.setItem(scanLogKey, JSON.stringify(log.slice(0, 8))); } catch {}
    renderScanLog();
  }
  function showResult(content, { busy = false } = {}) {
    scanResultBox.classList.remove('is-error');
    scanResultBox.replaceChildren();
    if (content) scanResultBox.append(content);
    scanResultBox.setAttribute('aria-busy', String(busy));
  }
  function paragraph(text, className = '') {
    const p = document.createElement('p');
    if (className) p.className = className;
    p.textContent = text;
    return p;
  }
  function catalogLink(code) {
    const link = document.createElement('a');
    link.href = appURL(`/catalog?new_barcode=${encodeURIComponent(code)}`);
    link.textContent = tr('js.scan_create_manually');
    return link;
  }
  function showFailure(code, err, product) {
    const wrap = document.createElement('div');
    wrap.className = 'stack';
    const codeLine = document.createElement('p');
    codeLine.append(document.createTextNode(tr('js.scan_failed', { code }) + ' '));
    if (product?.id) {
      const link = document.createElement('a');
      link.href = appURL(`/products/${product.id}`);
      link.textContent = tr('js.scan_open_product');
      codeLine.append(link);
    } else {
      codeLine.append(catalogLink(code));
    }
    wrap.append(codeLine);
    if (err?.message) wrap.append(paragraph(err.message, 'muted'));
    showResult(wrap);
    scanResultBox.classList.add('is-error');
  }

  renderScanLog();
  document.getElementById('scan-clear-log')?.addEventListener('click', () => {
    try { sessionStorage.removeItem(scanLogKey); } catch {}
    renderScanLog();
  });

  document.querySelectorAll('[data-scan-mode]').forEach((btn) => {
    btn.addEventListener('click', () => {
      activeScanMode = btn.dataset.scanMode;
      document.querySelectorAll('[data-scan-mode]').forEach((b) => {
        b.setAttribute('aria-pressed', String(b === btn));
      });
      if (scanModeHint && btn.dataset.hint) scanModeHint.textContent = btn.dataset.hint;
    });
  });

  async function handleScannedCode(rawCode, mode, scanNumber) {
    const code = String(rawCode || '').trim();
    if (!code) return;
    const nowTime = new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    let productForError = null;
    showResult(paragraph(tr('js.scan_checking', { code })), { busy: true });
    try {
      const { data } = await apiCall('GET', `/api/v1/barcodes/resolve/${encodeURIComponent(code)}`);
      if (data.kind === 'unknown') {
        showResult(paragraph(tr('js.scan_checking', { code }), 'muted'), { busy: true });
        const ext = await apiCall('GET', `/api/v1/barcodes/lookup/${encodeURIComponent(code)}`);
        if (ext.data.found) {
          const params = new URLSearchParams({ new_name: ext.data.name || '', new_barcode: code });
          if (ext.data.calories_100g > 0) params.set('new_calories', String(ext.data.calories_100g));
          const wrap = document.createElement('div');
          wrap.className = 'stack';
          const title = document.createElement('strong');
          title.textContent = tr('js.scan_off_match', { name: ext.data.name });
          const detail = document.createElement('p');
          detail.className = 'muted';
          detail.textContent = `${ext.data.brand || ''} ${ext.data.quantity || ''} · ${ext.data.calories_100g || 0} kcal/100g`;
          const link = document.createElement('a');
          link.className = 'btn btn-primary';
          link.href = appURL(`/catalog?${params.toString()}`);
          link.textContent = tr('js.scan_create_with_barcode');
          wrap.append(title, detail, link);
          showResult(wrap);
        } else {
          const p = document.createElement('p');
          p.append(document.createTextNode(tr('js.scan_no_match', { code }) + ' '), catalogLink(code), document.createTextNode('.'));
          showResult(p);
        }
        return;
      }

      if (data.kind === 'grocycode_recipe' && data.recipe_id) {
        window.location.href = appURL(`/recipes/${data.recipe_id}/cook`);
        return;
      }

      const p = data.product;
      productForError = p;
      const defaults = { consume: p.quick_consume_amount, open: p.quick_open_amount };
      const amt = data.barcode?.amount || defaults[mode] || 1;
      const quId = (data.barcode?.amount || mode === 'purchase') ? data.barcode?.qu_id : null;
      if (mode === 'lookup') {
        const wrap = document.createElement('div');
        wrap.className = 'row-between';
        const detail = document.createElement('div');
        const name = document.createElement('strong');
        name.textContent = p.name;
        const codeText = document.createElement('div');
        codeText.className = 'muted';
        codeText.textContent = tr('js.scan_code', { code });
        detail.append(name, codeText);
        const link = document.createElement('a');
        link.className = 'btn btn-primary';
        link.href = appURL(`/products/${p.id}`);
        link.textContent = tr('js.scan_open_product');
        wrap.append(detail, link);
        showResult(wrap);
        recordScanLog({ id: p.id, name: p.name, time: nowTime, label: tr('js.badge_barcode'), tone: 'badge-muted' });
        return;
      }

      const body = { amount: amt, exact_amount: true, barcode: code };
      if (quId) body.qu_id = quId;
      if (data.lot_uid) body.specific_lot_uid = data.lot_uid;
      // Do not automatically replay mutations. A failed response may still mean the server applied it.
      const { data: mut } = await apiCall('POST', `/api/v1/stock/products/${p.id}/${mode}`, body, { idempotent: true });
      const modeLabel = tr(`js.mode_${mode}`);
      const tone = mode === 'purchase' ? 'badge-fresh' : mode === 'consume' ? 'badge-due_soon' : 'badge-info';
      const wrap = document.createElement('div');
      wrap.className = 'row-between';
      const detail = document.createElement('div');
      const name = document.createElement('strong');
      name.textContent = p.name;
      const summary = document.createElement('div');
      summary.className = 'muted';
      summary.textContent = tr('js.scan_recorded', { mode: modeLabel, amount: amt, date: PlainDate.today() });
      detail.append(name, summary);
      const link = document.createElement('a');
      link.className = 'btn btn-sm';
      link.href = appURL(`/products/${p.id}`);
      link.textContent = tr('js.scan_inspect');
      wrap.append(detail, link);
      showResult(wrap);
      recordScanLog({ id: p.id, name: p.name, time: nowTime, label: `${modeLabel} ×${amt}`, tone });
      toast(`${modeLabel}: ${p.name} (×${amt})`, { undoTxId: mut.transaction_id });
    } catch (err) {
      showFailure(code, err, productForError);
      if (scanNumber === latestScan && !scanInput.value && !productForError) {
        scanInput.value = code;
        scanInput.select();
      }
    }
  }

  if (scannerEl) {
    if (matchMedia('(pointer: fine)').matches) scanInput?.focus();
    window.addEventListener('pagehide', () => scannerEl.stopCamera());
  }
  // A handheld scanner can send the next code before the previous request
  // returns. Keep its original action and never replay a failed request.
  function queueScan(code) {
    const mode = activeScanMode;
    const scanNumber = ++latestScan;
    pending = pending.then(() => handleScannedCode(code, mode, scanNumber));
  }
  scanForm.addEventListener('submit', (e) => {
    e.preventDefault();
    const code = scanInput.value;
    scanForm.reset();
    queueScan(code);
    scanInput.focus();
  });
  scannerEl?.addEventListener('barcode-detected', (e) => queueScan(e.detail.code));
}
