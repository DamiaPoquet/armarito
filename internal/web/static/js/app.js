import { initScan } from './scan.js?v=4';
import { closeDialogSmoothly, initBottomSheetKeyboardAvoidance, initBottomSheetSwipeDismiss, initDialogLightDismissFallback, initInvokerCommandsFallback, PlainDate } from './fallbacks.js';
import { initAccessibleFormValidation } from './forms.js';
import { initPantry } from './pantry.js?v=4';
import { registerWebComponents } from './components.js?v=4';

registerWebComponents();
initDialogLightDismissFallback();
initBottomSheetSwipeDismiss();
initBottomSheetKeyboardAvoidance();
initInvokerCommandsFallback();
initAccessibleFormValidation();

// Prefix links and API paths when Armarito runs inside a sub-path (such as Home Assistant's sidebar).
export const BASE_PATH = (document.querySelector('meta[name="armarito-base"]')?.content || '').replace(/\/+$/, '');

export function appURL(path) {
  if (!path || /^https?:\/\//i.test(path)) return path;
  if (!BASE_PATH) return path;
  if (path === '/') return `${BASE_PATH}/`;
  return path.startsWith('/') ? `${BASE_PATH}${path}` : `${BASE_PATH}/${path}`;
}

// Read localized UI strings embedded by the server.
const I18N = (() => {
  try {
    return JSON.parse(document.getElementById('armarito-i18n')?.textContent || '{}');
  } catch {
    return {};
  }
})();

export function tr(key, vars = {}) {
  const singular = vars.count === 1 && I18N[key + '_one'];
  let msg = singular || I18N[key] || key;
  for (const [k, v] of Object.entries(vars)) {
    msg = msg.replaceAll(`{${k}}`, String(v));
  }
  return msg;
}

// Expose global toast helper
export function toast(msg, opts = {}) {
  document.getElementById('toast-host')?.show?.(msg, opts);
}

const reconcilePantry = initPantry({appURL, tr, PlainDate});
document.addEventListener('stock-undone', () => refresh(tr('js.stock_undone')));

function applyType(type) {
  const size = type === 'large' ? 'large' : 'normal';
  document.documentElement.dataset.type = size;
  document.querySelectorAll('[data-size-toggle]').forEach(btn => btn.setAttribute('aria-pressed', String(size === 'large')));
  document.querySelectorAll('[name="type-pref"]').forEach(r => { r.checked = r.value === size; });
}
applyType(document.documentElement.dataset.type);
document.querySelectorAll('[name="type-pref"]').forEach(r => r.addEventListener('change', () => {
  applyType(r.value);
  try { localStorage.setItem('armarito-type', r.value); } catch {}
}));
document.querySelectorAll('[data-size-toggle]').forEach(btn => btn.addEventListener('click', () => {
  const size = document.documentElement.dataset.type === 'large' ? 'normal' : 'large';
  applyType(size);
  try { localStorage.setItem('armarito-type', size); } catch {}
}));
window.addEventListener('storage', e => {
  if (e.key === 'armarito-type') applyType(e.newValue);
});

// Preserve feedback and the undo window across server-rendered page refreshes.
const feedbackKey = 'armarito-feedback:' + BASE_PATH;
function refresh(message, undoTxId = '', redirect = '') {
  if (reconcilePantry && !redirect) {
    toast(message, { undoTxId });
    return reconcilePantry().catch(() => toast(tr('js.saved_refresh'), { isError: true }));
  }
  try {
    sessionStorage.setItem(feedbackKey, JSON.stringify({ message, undoTxId, at: Date.now() }));
  } catch {
    toast(message, { undoTxId });
    setTimeout(() => location.reload(), undoTxId ? 10000 : 1000);
    if (!redirect) return;
  }
  if (redirect) location.assign(appURL(redirect));
  else location.reload();
}
try {
  const saved = JSON.parse(sessionStorage.getItem(feedbackKey));
  sessionStorage.removeItem(feedbackKey);
  if (saved && Date.now() - saved.at < 30000) toast(saved.message, { undoTxId: saved.undoTxId });
} catch {}

function reportError(container, message) {
  if (!container || container.closest('dialog:not([open])')) return toast(message, { isError: true });
  let box = container.querySelector('.form-error');
  if (!box) {
    box = document.createElement('div');
    box.className = 'form-error';
    box.dataset.transient = 'true';
    box.setAttribute('role', 'alert');
    container.append(box);
  }
  box.textContent = message;
  box.scrollIntoView({ block: 'nearest' });
}
document.addEventListener('close', e => {
  if (e.target instanceof HTMLDialogElement) e.target.querySelector('.form-error[data-transient]')?.remove();
}, true);
document.addEventListener('error', e => {
  if (e.target.matches?.('.art img')) e.target.remove();
}, true);

// Generate a unique request key so retries never apply the same change twice.
export function idempotencyKey() {
  return (crypto?.randomUUID?.() || (Date.now().toString(36) + '-' + Math.random().toString(36).slice(2)));
}

export async function apiCall(method, url, body = null, { idempotent = false } = {}) {
  const headers = { Accept: 'application/json' };
  if (body !== null) headers['Content-Type'] = 'application/json';
  if (idempotent && method !== 'GET') headers['Idempotency-Key'] = idempotencyKey();
  const res = await fetch(appURL(url), {
    method,
    headers,
    body: body !== null ? JSON.stringify(body) : undefined,
  });
  if (res.status === 204) return { ok: true, data: null };
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    throw new Error(data.detail || data.title || `HTTP ${res.status}`);
  }
  return { ok: true, data };
}

// Accessible Show/Hide password toggle on auth/setup pages.
const togglePassBtn = document.getElementById('toggle-password');
const authPassInput = document.getElementById('auth-pass');
if (togglePassBtn && authPassInput) {
  togglePassBtn.addEventListener('click', () => {
    const shown = authPassInput.type === 'text';
    authPassInput.type = shown ? 'password' : 'text';
    togglePassBtn.setAttribute('aria-pressed', String(!shown));
    togglePassBtn.textContent = tr(shown ? 'auth.show' : 'auth.hide');
    togglePassBtn.setAttribute('aria-label', tr(shown ? 'auth.show_password' : 'auth.hide_password'));
    authPassInput.focus();
  });
}

// Keep date shortcuts in sync with manual edits, including clearing the form.
document.querySelectorAll('.preset-row').forEach(group => {
  const buttons = [...group.querySelectorAll('[data-date-target]')];
  const input = document.getElementById(buttons[0]?.dataset.dateTarget);
  if (!input) return;
  const value = days => days != null && Number(days) >= 0 ? PlainDate.addDays(group.dataset.today, Number(days)) : '';
  const update = () => buttons.forEach(btn => {
    const active = btn.dataset.dateDays === '' ? input.hasAttribute('data-default-date') :
      !input.hasAttribute('data-default-date') && input.value === value(btn.dataset.dateDays);
    btn.setAttribute('aria-pressed', String(active));
  });
  const useDefault = () => {
    input.setAttribute('data-default-date', '');
    input.value = value(input.dataset.days);
    update();
  };
  buttons.forEach(btn => btn.addEventListener('click', () => {
    if (!btn.dataset.dateDays) return useDefault();
    input.value = value(btn.dataset.dateDays);
    input.dispatchEvent(new Event('input', {bubbles:true}));
    input.dispatchEvent(new Event('change', {bubbles:true}));
  }));
  input.addEventListener('input', () => {
    input.toggleAttribute('data-default-date', !input.value);
    update();
  });
  input.addEventListener('shelf-life', () => {
    if (input.hasAttribute('data-default-date')) useDefault();
  });
  input.addEventListener('blur', () => { if (!input.value) useDefault(); });
  input.form.addEventListener('reset', () => queueMicrotask(useDefault));
  useDefault();
});

document.querySelectorAll('[data-discard]').forEach(spoiled => {
  const submit = spoiled.form.querySelector('[type=submit]');
  const label = submit.textContent;
  const update = () => {
    submit.textContent = spoiled.checked ? spoiled.dataset.discard : label;
    submit.classList.toggle('discard', spoiled.checked);
  };
  spoiled.addEventListener('change', update);
  spoiled.form.addEventListener('reset', () => queueMicrotask(update));
});

// Use a single click for a household with one list. Ask for the destination
// when there is a real choice, with no side effects on Escape or light dismiss.
const chooser = document.getElementById('choose-list');
function shoppingDestination() {
  const main = document.querySelector('.app-shell').dataset;
  if (!chooser) return Promise.resolve({id: Number(main.mainId), name: main.mainList});
  return new Promise(resolve => {
    const pick = e => {
      const button = e.target.closest('[data-destination]');
      if (button) chooser.close(button.dataset.destination);
    };
    chooser.returnValue = '';
    chooser.addEventListener('click', pick);
    chooser.addEventListener('close', () => {
      chooser.removeEventListener('click', pick);
      const button = [...chooser.querySelectorAll('[data-destination]')].find(btn => btn.dataset.destination === chooser.returnValue);
      resolve(button ? {id:Number(button.dataset.destination), name:button.textContent.trim()} : null);
    }, {once:true});
    chooser.showModal();
  });
}

if (chooser) document.querySelectorAll('[data-list-link]').forEach(link => link.addEventListener('click', async event => {
  if (event.ctrlKey || event.metaKey || event.shiftKey) return;
  event.preventDefault();
  const destination = await shoppingDestination();
  if (destination) location.assign(appURL('/shopping/' + destination.id) + link.search);
}));

export function showShoppingCount(count) {
  document.querySelectorAll('[data-outstanding]').forEach(el => {
    el.hidden = !count;
    el.textContent = count;
  });
}
async function refreshShoppingCount() {
  const {data} = await apiCall('GET','/api/v1/shopping-lists');
  showShoppingCount((data.items || []).reduce((n,list) => n + (list.item_count || 0) - (list.done_count || 0), 0));
}

// Handle quick-action buttons across pages.
document.addEventListener('click', async (e) => {
  const btn = e.target?.closest?.('[data-action]');
  if (!btn) return;
  const action = btn.dataset.action;
  if (btn.disabled || btn.hasAttribute('aria-busy') || (btn.dataset.confirm && !window.confirm(btn.dataset.confirm))) return;
  let destination;
  if (action === 'recipe-add-missing' || action === 'meal-add-missing') {
    if (cookServings && !cookServings.reportValidity()) return;
    destination = await shoppingDestination();
    if (!destination) return;
  }
  btn.setAttribute('aria-busy', 'true');
  try {
    if (action === 'quick-consume' || action === 'quick-open') {
      const { productId, name, amount, unit, locationId } = btn.dataset;
      const use = action === 'quick-consume';
      const body = { amount: Number(amount) };
      if (locationId) body.location_id = Number(locationId);
      if (use) Object.assign(body, { allow_subproduct_substitution: true, exact_amount: true });
      const { data } = await apiCall('POST', '/api/v1/stock/products/' + productId + (use ? '/consume' : '/open'), body, { idempotent: true });
      const dlg = btn.closest('dialog');
      if (dlg?.open) dlg.close();
      await refresh(tr(use ? 'js.consumed' : 'js.opened', { amount: [amount, unit].filter(Boolean).join(' '), name }), data.transaction_id);
    } else if (action === 'open-lot') {
      const { productId, lotUid, amount, name } = btn.dataset;
      const { data } = await apiCall('POST', `/api/v1/stock/products/${productId}/open`, {
        amount: Number(amount),
        specific_lot_uid: lotUid,
      }, { idempotent: true });
      refresh(tr('js.opened', { name }), data.transaction_id);
    } else if (action === 'delete-barcode') {
      await apiCall('DELETE', `/api/v1/barcodes/${btn.dataset.barcodeId}`);
      refresh(tr('product.barcode_removed'));
    } else if (action === 'undo-tx') {
      const txId = btn.dataset.txId;
      await apiCall('POST', `/api/v1/stock/transactions/${encodeURIComponent(txId)}/undo`);
      const status = btn.closest('#repeat-status');
      if (status) {
        status.querySelector('span').textContent = tr('js.action_undone');
        btn.hidden = true;
        document.getElementById('p-prod').focus();
        await reconcilePantry().catch(() => reportError(status.closest('dialog'), tr('js.saved_refresh')));
      } else refresh(tr('js.action_undone'));
    } else if (action === 'cook-recipe') {
      const rid = btn.dataset.recipeId;
      const servInput = document.getElementById('cook-servings');
      if (servInput && !servInput.reportValidity()) return;
      const servings = servInput ? Number(servInput.value) : undefined;
      if (btn.dataset.entryId) {
        const { data } = await apiCall('POST', '/api/v1/meal-plan/entries/' + btn.dataset.entryId + '/cook', { servings }, { idempotent: true });
        refresh(tr('js.meal_cooked'), data.transaction_id, '/meal-plan?from=' + btn.dataset.from);
        return;
      }
      const { data } = await apiCall('POST', `/api/v1/recipes/${rid}/cook`, servings ? { servings } : {}, { idempotent: true });
      refresh(tr('js.cooked_recipe', { count: data.consumed_items }), data.transaction_id);
    } else if (destination) {
      const meal = action === 'meal-add-missing';
      const target = meal ? 'meal-plan' : 'recipes/' + btn.dataset.recipeId;
      const body = meal ? {from: btn.dataset.from, to: btn.dataset.to} : {servings: cookServings ? Number(cookServings.value) : undefined};
      const {data} = await apiCall('POST', '/api/v1/' + target + '/add-missing-to-shopping-list', {...body, shopping_list_id: destination.id});
      const message = data.added_count ? tr('js.list_result', {list:destination.name, count:data.added_count}) : tr('js.already_covered');
      toast(message, { listID: destination.id, duration: 8000 });
      const link = document.createElement('a');
      link.href = appURL('/shopping/' + destination.id);
      link.textContent = destination.name;
      link.className = 'text-btn';
      const wasFocused = document.activeElement === btn;
      if (meal) btn.closest('.meal-needs').replaceChildren(link);
      else if (!cookServings) {
        btn.replaceWith(link);
        const status = link.closest('.recipe-card')?.querySelector('.recipe-status .over');
        if (status && !status.querySelector('svg')) {
          status.className = 'low';
          status.textContent = tr('js.already_listed');
        }
      } else {
        btn.hidden = true;
        btn.after(link);
        cookServings.addEventListener('input', () => link.remove(), {once:true});
      }
      if (wasFocused) link.focus({preventScroll:true});
      refreshShoppingCount().catch(() => {});
    } else if (action === 'delete-recipe') {
      await apiCall('DELETE', `/api/v1/recipes/${btn.dataset.recipeId}`);
      refresh(tr('cook.recipe_deleted'), '', '/recipes');
    } else if (action === 'delete-ingredient') {
      await apiCall('DELETE', `/api/v1/recipes/${btn.dataset.recipeId}/ingredients/${btn.dataset.ingredientId}`);
      refresh(tr('cook.ingredient_removed'));
    } else if (action === 'shop-add-missing') {
      const lid = btn.dataset.listId || 1;
      const { data } = await apiCall('POST', `/api/v1/shopping-lists/${lid}/add-missing`, {});
      refresh(tr('js.added_low_stock', { count: data.added_count }));
    } else if (action === 'shop-purchase-checked') {
      const lid = btn.dataset.listId || 1;
      const { data } = await apiCall('POST', `/api/v1/shopping-lists/${lid}/purchase-checked`, {}, { idempotent: true });
      refresh(tr('js.stocked_items', { count: data.stocked_count }), data.transaction_id);
    } else if (action === 'shop-clear-done') {
      const lid = btn.dataset.listId || 1;
      const { data } = await apiCall('POST', `/api/v1/shopping-lists/${lid}/clear`, { done_only: true });
      refresh(tr('js.cleared_checked', { count: data.removed_count }));
    } else if (action === 'shop-delete-list') {
      const lid = btn.dataset.listId;
      await apiCall('DELETE', `/api/v1/shopping-lists/${lid}`);
      refresh(tr('js.saved'), '', '/shopping');
    } else if (action === 'meal-cook') {
      const eid = btn.dataset.entryId;
      const { data } = await apiCall('POST', `/api/v1/meal-plan/entries/${eid}/cook`, {}, { idempotent: true });
      refresh(tr('js.meal_cooked'), data.transaction_id);
    } else if (action === 'meal-delete') {
      const eid = btn.dataset.entryId;
      await apiCall('DELETE', `/api/v1/meal-plan/entries/${eid}`);
      refresh(tr('js.meal_removed'));
    } else if (action === 'delete-api-key') {
      await apiCall('DELETE', `/api/v1/api-keys/${btn.dataset.keyId}`);
      refresh(tr('js.key_revoked'));
    } else if (action === 'logout') {
      await apiCall('POST', '/api/v1/auth/logout');
      if (!BASE_PATH && 'caches' in window) await caches.delete('armarito-shopping').catch(() => {});
      window.location.href = appURL('/login');
    }
  } catch (err) {
    reportError(btn.closest('dialog'), err.message);
  } finally {
    btn.removeAttribute('aria-busy');
  }
});

// Submit modal and settings forms as JSON.
document.addEventListener('submit', async (e) => {
  const form = e.target?.closest?.('form[data-api-form]');
  if (!form) return;
  e.preventDefault();
  if (!form.reportValidity()) return;
  if (form.getAttribute('aria-busy') === 'true') return;
  form.setAttribute('aria-busy', 'true');
  form.querySelector('.form-error')?.remove();

  const [method, urlTemplate] = form.dataset.apiForm.split(' ');
  const fd = new FormData(form);
  const payload = {};
  for (const [k, v] of fd.entries()) {
    if (v === '' && !(method === 'PATCH' && k === 'description')) continue;
    const input = form.elements[k];
    // Let the server calculate an untouched default at the time of purchase.
    if (input?.hasAttribute('data-default-date')) continue;
    if (form.dataset.strings) payload[k] = v;
    else if (input?.type === 'number' || input?.dataset?.type === 'int') payload[k] = Number(v);
    else if (input?.type === 'checkbox') payload[k] = input.checked;
    else payload[k] = v;
  }
  form.querySelectorAll('input[type="checkbox"][name]').forEach((cb) => {
    payload[cb.name] = cb.checked;
  });

  const url = urlTemplate.replace(/\{(\w+)\}/g, (_, key) => encodeURIComponent(payload[key] ?? form.dataset[key] ?? ''));
  const submits = [...form.querySelectorAll('[type=submit]')];
  const setBusy = busy => submits.forEach(btn => { btn.disabled = busy; });
  setBusy(true);
  try {
    if (form.dataset.mergeProduct) {
      const { data: { id, created_at, updated_at, ...product } } = await apiCall('GET', url);
      if (updated_at !== form.dataset.mergeProduct) throw new Error(tr('js.edit_conflict'));
      Object.assign(payload, { ...product, ...payload });
    }
    const { data } = await apiCall(method, url, payload, { idempotent: form.dataset.idempotent === 'true' });
    if (form.dataset.secretOut && data?.secret) {
      const box = document.getElementById(form.dataset.secretOut);
      if (box) {
        box.hidden = false;
        box.querySelector('code').textContent = data.secret;
        box.focus();
      }
      toast(tr('js.key_created'));
      form.reset();
      setBusy(false);
      return;
    }
    const dlg = form.closest('dialog');
    let message = form.dataset.successMsg || tr('js.saved');
    if (reconcilePantry && form.elements.product_id) {
      const option = form.elements.product_id.selectedOptions[0];
      const key = payload.spoiled ? 'js.wasted' : dlg.id === 'dlg-purchase' ? 'js.added_to_pantry' : 'js.consumed';
      const unit = payload.amount === 1 ? option.dataset.unit : option.dataset.plural || option.dataset.unit;
      message = tr(key, { name: option.text, amount: [payload.amount, unit].filter(Boolean).join(' ') });
    }
    if (e.submitter?.hasAttribute('data-repeat') && dlg?.open) {
      const status = document.getElementById('repeat-status');
      status.querySelector('span').textContent = message;
      const undo = status.querySelector('button');
      undo.dataset.txId = data?.transaction_id || '';
      undo.hidden = !undo.dataset.txId;
      status.hidden = false;
      dlg.dispatchEvent(new Event('next-purchase'));
      await reconcilePantry().catch(() => reportError(form, tr('js.saved_refresh')));
      setBusy(false);
      return;
    }
    let redirect = (e.submitter?.dataset.redirect || form.dataset.redirect)?.replace('{id}', encodeURIComponent(data?.id)) || '';
    if (dlg?.open) await closeDialogSmoothly(dlg);
    if (redirect === '/meal-plan' && payload.day) redirect += '?from=' + encodeURIComponent(payload.day);
    await refresh(message, data?.transaction_id, redirect);
    if (reconcilePantry) setBusy(false);
  } catch (err) {
    setBusy(false);
    reportError(form, err.message);
  } finally {
    form.removeAttribute('aria-busy');
  }
});

// One-click copy for newly generated API keys.
const copyNewKeyBtn = document.getElementById('copy-new-key');
if (copyNewKeyBtn) {
  copyNewKeyBtn.addEventListener('click', async () => {
    const code = document.querySelector('#new-key-box code')?.textContent?.trim();
    if (!code) return;
    try {
      await navigator.clipboard.writeText(code);
      toast(tr('js.copied'));
    } catch {
      toast(tr('js.copy_manual'));
    }
  });
}

// Quick search shortcut (Cmd/Ctrl+K or /) with quick actions and arrow navigation.
const cmdDialog = document.getElementById('cmd-palette');
const shortcut = document.querySelector('.search-launch kbd');
if (shortcut && !/Mac|iPhone|iPad/.test(navigator.platform)) shortcut.textContent = 'Ctrl K';
const cmdInput = document.getElementById('cmd-search-input');
const cmdQuick = document.getElementById('cmd-quick');
const cmdResults = document.getElementById('cmd-search-results');

document.querySelector('.search-launch')?.addEventListener('click', () => {
  if (matchMedia('(pointer: fine)').matches) requestAnimationFrame(() => cmdInput?.focus());
});

document.addEventListener('keydown', (e) => {
  if (!cmdDialog || e.isComposing || document.querySelector('dialog[open]')) return;
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault();
    cmdDialog?.showModal?.();
    cmdInput?.focus();
  } else if (e.key === '/' && !/INPUT|TEXTAREA|SELECT/.test(document.activeElement?.tagName || '')) {
    e.preventDefault();
    cmdDialog?.showModal?.();
    cmdInput?.focus();
  }
});

let searchTimer, openSearchResult = false;
cmdDialog?.addEventListener('close', () => {
  openSearchResult = false;
  clearTimeout(searchTimer);
  if (cmdInput) cmdInput.value = '';
  if (cmdQuick) cmdQuick.hidden = false;
  if (cmdResults) {
    cmdResults.hidden = true;
    cmdResults.replaceChildren();
  }
});

cmdDialog?.addEventListener('keydown', e => {
  if (e.isComposing) return;
  const activePanel = cmdResults && !cmdResults.hidden ? cmdResults : cmdQuick;
  const links = activePanel ? [...activePanel.querySelectorAll('a')] : [];
  if (e.key === 'Enter' && e.target === cmdInput && cmdInput.value.trim()) {
    e.preventDefault();
    if (links.length) links[0].click();
    else openSearchResult = true;
    return;
  }
  if (!links.length || (e.target !== cmdInput && !links.includes(e.target))) return;
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    const next = e.target === cmdInput && e.key === 'ArrowUp' ? links.length - 1 : links.indexOf(e.target) + (e.key === 'ArrowDown' ? 1 : -1);
    (links[next] || cmdInput).focus();
  }
});

cmdInput?.addEventListener('input', () => {
  openSearchResult = false;
  clearTimeout(searchTimer);
  const q = cmdInput.value.trim();
  if (!q) {
    if (cmdQuick) cmdQuick.hidden = false;
    if (cmdResults) {
      cmdResults.hidden = true;
      cmdResults.replaceChildren();
    }
    return;
  }
  if (cmdQuick) cmdQuick.hidden = true;
  if (cmdResults) {
    cmdResults.hidden = false;
    cmdResults.textContent = tr('js.searching');
  }
  searchTimer = setTimeout(async () => {
    try {
      const { data } = await apiCall('GET', `/api/v1/search?q=${encodeURIComponent(q)}&limit=8`);
      if (q !== cmdInput.value.trim() || !cmdDialog.open) return;
      const parts = [];
      for (const p of data.products || []) {
        parts.push(`<a class="nav-link" href="${appURL(`/products/${p.id}`)}"><span class="badge badge-muted">${escapeHTML(tr('js.badge_product'))}</span><span>${escapeHTML(p.name)}</span></a>`);
      }
      for (const r of data.recipes || []) {
        parts.push(`<a class="nav-link" href="${appURL(`/recipes/${r.id}/cook`)}"><span class="badge badge-info">${escapeHTML(tr('js.badge_recipe'))}</span><span>${escapeHTML(r.name)}</span></a>`);
      }
      for (const b of data.barcodes || []) {
        parts.push(`<a class="nav-link" href="${appURL(`/products/${b.product_id}`)}"><span class="badge badge-muted">${escapeHTML(tr('js.badge_barcode'))}</span><span class="mono">${escapeHTML(b.barcode)}</span></a>`);
      }
      cmdResults.innerHTML = parts.length ? parts.join('') : `<p class="muted">${escapeHTML(tr('js.no_matches'))}</p>`;
      if (openSearchResult && document.activeElement === cmdInput) cmdResults.querySelector('a')?.click();
      openSearchResult = false;
    } catch {
      if (q === cmdInput.value.trim()) cmdResults.textContent = tr('js.search_error');
    }
  }, 130);
});

function escapeHTML(s) {
  return String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

// Theme selector in Settings (kept in sync across open tabs).
const themeRadios = document.querySelectorAll('input[name="theme-pref"]');
const preference = window.matchMedia('(prefers-color-scheme: dark)');
function applyScheme(value) {
  const scheme = value === 'dark' || value === 'light' ? value : 'system';
  document.documentElement.dataset.scheme = scheme;
  const dark = scheme === 'system' ? preference.matches : scheme === 'dark';
  document.querySelector('meta[name="theme-color"]').content = dark ? '#111915' : '#fffefa';
  themeRadios.forEach(r => { r.checked = r.value === scheme; });
  const osLabel = document.getElementById('os-scheme-label');
  if (osLabel) osLabel.textContent = tr(preference.matches ? 'js.os_dark' : 'js.os_light');
}
applyScheme(document.documentElement.dataset.scheme);
themeRadios.forEach(r => r.addEventListener('change', () => {
  applyScheme(r.value);
  try {
    if (r.value === 'system') localStorage.removeItem('color-scheme');
    else localStorage.setItem('color-scheme', r.value);
  } catch {}
}));
window.addEventListener('storage', ev => {
  if (ev.key === 'color-scheme') applyScheme(ev.newValue);
});
preference.addEventListener('change', () => applyScheme(document.documentElement.dataset.scheme));

// Cook Mode live servings scaler + Wake Lock toggle
const cookServings = document.getElementById('cook-servings');
if (cookServings) {
  const base = Number(cookServings.dataset.base || 1);
  const cost = document.getElementById('recipe-cost');
  const missing = document.getElementById('cook-missing');
  const fmt = n => String(Math.round(n * 10000) / 10000);
  document.querySelector('[commandfor="dlg-plan-recipe"]').addEventListener('click', () => {
    if (cookServings.validity.valid) document.getElementById('pr-serv').value = cookServings.value;
  });
  cookServings.addEventListener('input', () => {
    if (!cookServings.validity.valid) return;
    const ratio = Number(cookServings.value) / base;
    let count = 0;
    document.querySelectorAll('.ingredient').forEach(row => {
      const amount = row.querySelector('[data-base-qty]');
      const required = Number(amount.dataset.baseQty) * ratio;
      amount.textContent = fmt(required);
      const stock = Number(row.dataset.stock);
      const shortfall = Math.max(0, required - stock);
      const enough = row.hasAttribute('data-ignore') || (row.hasAttribute('data-single') ? stock > 0 : shortfall <= 1e-6);
      if (!enough) count++;
      row.querySelector('.badge-fresh').hidden = !enough;
      row.querySelector('.badge-overdue').hidden = enough;
      row.querySelector('.badge-overdue span').textContent = fmt(shortfall);
    });
    document.querySelectorAll('[data-base-servings]').forEach(el => {
      el.textContent = fmt(Number(el.dataset.baseServings) * ratio);
    });
    const formattedCost = (Number(cost.dataset.cost) * ratio).toFixed(2);
    cost.textContent = cost.dataset.lang === 'es' ? formattedCost.replace('.', ',') : formattedCost;
    missing.hidden = count === 0;
    missing.textContent = missing.dataset.label.replace('%d', String(count));
    const hasIngredients = !!document.querySelector('.ingredient');
    document.getElementById('cook-ready').hidden = count > 0 || !hasIngredients || !!document.getElementById('cook-warning');
    if (!document.querySelector('[data-action="cook-recipe"]')) return;
    document.querySelector('[data-action="recipe-add-missing"]').hidden = count === 0;
    document.querySelector('[data-action="cook-recipe"]').disabled = count > 0 || !hasIngredients;
  });
}

const ingredientProduct = document.getElementById('ing-prod');
ingredientProduct?.addEventListener('change', () => {
  const unit = ingredientProduct.selectedOptions[0]?.dataset.unit;
  if (unit) document.getElementById('ing-unit').value = unit;
});

// A cook can tick off directions without recording any stock movement.
const directions = [...document.querySelectorAll('.cook-step')];
const resetSteps = document.getElementById('reset-steps');
directions.forEach(step => step.addEventListener('click', () => {
  step.setAttribute('aria-pressed', String(step.getAttribute('aria-pressed') !== 'true'));
  resetSteps.hidden = !directions.some(btn => btn.getAttribute('aria-pressed') === 'true');
}));
resetSteps?.addEventListener('click', () => {
  directions.forEach(step => step.setAttribute('aria-pressed', 'false'));
  resetSteps.hidden = true;
  directions[0]?.focus({preventScroll:true});
});

const wakeButton = document.getElementById('wake-lock-btn');
if (wakeButton) {
  wakeButton.hidden = !navigator.wakeLock;
  let wakeLock;
  wakeButton.addEventListener('click', async () => {
    wakeButton.disabled = true;
    try {
      if (wakeLock) {
        await wakeLock.release();
      } else {
        wakeLock = await navigator.wakeLock.request('screen');
        wakeButton.setAttribute('aria-pressed', 'true');
        wakeLock.addEventListener('release', () => {
          wakeLock = null;
          wakeButton.setAttribute('aria-pressed', 'false');
        }, { once: true });
      }
    } catch (err) {
      toast(tr('js.wakelock_failed', { error: err.message }), { isError: true });
    } finally {
      wakeButton.disabled = false;
    }
  });
}

initScan({ appURL, apiCall, tr, toast, escapeHTML, PlainDate });

// Live updates when another device or assistant changes your pantry.
if (!window.location.pathname.endsWith('/login') && !window.location.pathname.endsWith('/setup')) {
  let es;
  function connection(online) {
    document.querySelectorAll('.sync').forEach(el => {
      el.classList.toggle('online', online);
      el.textContent = online ? el.dataset.live : el.dataset.retry;
    });
  }
  function connect() {
    es = new EventSource(appURL('/api/v1/events'));
    es.addEventListener('sync', () => connection(true));
    es.addEventListener('error', () => connection(false));
  }
  connect();
  window.addEventListener('pagehide', () => es.close());
  window.addEventListener('pageshow', event => { if (event.persisted) connect(); });
}

// Keep meal plan form focused on the selected entry type.
const mealType = document.getElementById('mp-type');
function updateMealType() {
  document.querySelectorAll('[data-entry-type]').forEach(field => {
    field.hidden = mealType.value !== field.dataset.entryType;
    field.querySelectorAll('input,select').forEach(input => { input.disabled = field.hidden; });
  });
  document.getElementById('mp-note').required = mealType.value === 'note';
}
if (mealType) {
  mealType.addEventListener('change', updateMealType);
  updateMealType();
  const mpRecipe = document.getElementById('mp-rec');
  mpRecipe.addEventListener('change', () => {
    document.getElementById('mp-serv').value = mpRecipe.selectedOptions[0]?.dataset.servings || 2;
  });
  const mpProduct = document.getElementById('mp-prod');
  const mpUnit = document.getElementById('mp-unit');
  mpProduct.addEventListener('change', () => {
    document.getElementById('mp-unit-id').value = mpProduct.selectedOptions[0].dataset.unitId || '';
    mpUnit.textContent = mpProduct.value ? '(' + mpProduct.selectedOptions[0].dataset.unit + ')' : '';
  });
  document.querySelectorAll('[data-day]').forEach(btn => btn.addEventListener('click', () => {
    mealType.form.reset();
    updateMealType();
    mpUnit.textContent = '';
    document.getElementById('mp-day').value = btn.dataset.day;
  }));
}
document.querySelectorAll('[data-fill]').forEach(button => button.addEventListener('click', () => {
  const input = document.getElementById(button.dataset.fill);
  input.value = button.dataset.value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
}));
const pantryBack = document.querySelector('[data-pantry-back]');
if (pantryBack && document.referrer) {
  const ref = new URL(document.referrer);
  if (ref.origin === location.origin && ref.pathname === appURL('/')) pantryBack.href = ref.href;
}
const recipeBack = document.querySelector('[data-recipe-back]');
if (recipeBack && document.referrer) {
  const ref = new URL(document.referrer);
  if (ref.origin === location.origin && ref.pathname === appURL('/recipes')) recipeBack.href = ref.href;
}
const fromLocation = document.getElementById('pt-from');
if (fromLocation) {
  const to = document.getElementById('pt-to');
  if (fromLocation.dataset.preferred) fromLocation.value = fromLocation.dataset.preferred;
  function syncDestination() {
    for (const opt of to.options) opt.disabled = opt.value === fromLocation.value;
    if (to.value === fromLocation.value) to.value = [...to.options].find(opt => !opt.disabled)?.value || '';
  }
  fromLocation.addEventListener('change', syncDestination);
  syncDestination();
}

// Search + unified filter tabs on Recipes and Catalog.
const find = document.querySelector('[data-find]');
if (find) {
  const clean = text => text.trim().toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '');
  const rows = [...document.querySelectorAll(find.dataset.find)].map(row => [row, clean(row.dataset.name)]);
  const recipeTabs = [...document.querySelectorAll('[data-recipe-filter]')];
  const category = document.getElementById('cat-group');
  let url = new URL(location.href);
  const filterKey = recipeTabs.length ? 'filter' : 'group';
  let active = url.searchParams.get(filterKey) || '';
  if (category) {
    category.value = active;
    active = category.value;
  } else if (!recipeTabs.some(tab => tab.dataset.recipeFilter === active)) active = '';
  const token = document.getElementById('ingredient-filter');
  const selectedProduct = [...document.querySelectorAll('[data-ingredient-name]')].find(o => o.value === url.searchParams.get('ingredient'));
  let product = selectedProduct?.value;
  if (product && token) token.querySelector('span').textContent = selectedProduct.text;
  find.value = url.searchParams.get('q') || '';
  const setParam = (key, value) => value ? url.searchParams.set(key, value) : url.searchParams.delete(key);

  function update() {
    const q = clean(find.value);
    const counts = { '': 0, ready: 0, soon: 0 };
    for (const [row, label] of rows) {
      const match = label.includes(q) && (!product || row.dataset.ingredients.split(' ').includes(product));
      const inGroup = !active || (recipeTabs.length ? row.hasAttribute('data-' + active) : row.dataset.group === active);
      row.hidden = !(match && inGroup);
      if (match) {
        counts['']++;
        if (row.hasAttribute('data-ready')) counts.ready++;
        if (row.hasAttribute('data-soon')) counts.soon++;
      }
    }
    recipeTabs.forEach(tab => {
      tab.setAttribute('aria-pressed', String(tab.dataset.recipeFilter === active));
      tab.querySelector('strong').textContent = counts[tab.dataset.recipeFilter];
    });
    const emptyEl = document.getElementById('find-empty');
    if (emptyEl) emptyEl.hidden = rows.some(([row]) => !row.hidden);
    if (token) token.hidden = !product;
    url = new URL(location.href);
    setParam('ingredient', product);
    setParam('q', find.value.trim());
    setParam(filterKey, active);
    if (location.href !== url.href) {
      try { history.replaceState(history.state,'',url); } catch {}
    }
  }

  find.addEventListener('input', update);
  category?.addEventListener('change', () => {
    active = category.value;
    update();
  });
  recipeTabs.forEach(tab => tab.addEventListener('click', () => {
    active = active === tab.dataset.recipeFilter ? '' : tab.dataset.recipeFilter;
    update();
  }));
  document.querySelector('[data-clear-ingredient]')?.addEventListener('click', () => {
    product = '';
    update();
    find.focus();
  });
  document.querySelector('[data-reset-find]')?.addEventListener('click', () => {
    active = product = find.value = '';
    if (category) category.value = '';
    update();
    find.focus();
  });
  update();
}

// Cook Mode ingredient checklist counter
const ingredients = [...document.querySelectorAll('.ingredient input[type=checkbox]')];
function showPrep() {
  const progress = document.getElementById('ingredients-complete');
  if (progress) progress.textContent = ingredients.filter(el => el.checked).length + ' / ' + ingredients.length;
}
ingredients.forEach(el => el.addEventListener('change', showPrep));
showPrep();

// Calendar category filter (hides date group headers when all events in that day are filtered out)
const agenda = document.querySelectorAll('[data-agenda]');
agenda.forEach(button => button.addEventListener('click', () => {
  agenda.forEach(el => el.setAttribute('aria-pressed', String(el === button)));
  const kind = button.dataset.agenda;
  document.querySelectorAll('.event').forEach(row => {
    row.hidden = !!kind && kind !== row.dataset.kind;
  });
  document.querySelectorAll('.agenda-day').forEach(day => {
    day.hidden = !day.querySelector('.event:not([hidden])');
  });
  document.getElementById('agenda-empty').hidden = !!document.querySelector('.event:not([hidden])');
}));

const calendarLink = document.getElementById('calendar-url');
if (calendarLink) {
  calendarLink.value = new URL(calendarLink.value, location.origin).href;
  calendarLink.addEventListener('click', () => calendarLink.select());
  document.getElementById('calendar-copy').addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(calendarLink.value);
      toast(tr('js.copied'));
    } catch {
      calendarLink.focus();
      calendarLink.select();
      toast(tr('js.copy_manual'));
    }
  });
}

// A fresh household needs a place and unit before creating its first product.
// If a later request fails, a retry must skip any choice already saved.
document.getElementById('setup-catalog')?.addEventListener('submit', async event => {
  event.preventDefault();
  const form = event.currentTarget;
  if (form.hasAttribute('aria-busy')) return;
  form.setAttribute('aria-busy', 'true');
  form.querySelector('button').disabled = true;
  form.querySelector('.form-error')?.remove();
  try {
    for (const fields of form.querySelectorAll('fieldset:enabled')) {
      const body = {};
      for (const input of fields.elements) {
        body[input.name] = input.type === 'checkbox' ? input.checked : input.value.trim();
      }
      await apiCall('POST', '/api/v1/' + fields.dataset.create, body);
      fields.disabled = true;
    }
    const url = new URL(location.href);
    url.hash = 'new-product';
    history.replaceState(history.state, '', url);
    location.reload();
  } catch (error) {
    reportError(form, error.message);
    form.removeAttribute('aria-busy');
    form.querySelector('button').disabled = false;
  }
});

const newProduct = document.querySelector('#new-product[data-ready]');
if (newProduct) {
  function openProductForm() {
    const url = new URL(location.href);
    if (url.hash !== '#new-product' && !url.searchParams.has('new_barcode') && !url.searchParams.has('new_name')) return;
    if (cmdDialog?.open) cmdDialog.close();
    if (!newProduct.open) newProduct.showModal();
    url.hash = '';
    for (const key of ['new_barcode', 'new_name', 'new_calories']) url.searchParams.delete(key);
    history.replaceState(history.state, '', url);
  }
  openProductForm();
  window.addEventListener('hashchange', openProductForm);
  document.querySelector('[data-create-match]')?.addEventListener('click', () => {
    document.getElementById('np-name').value = find.value.trim();
  });
  const stockUnit = document.getElementById('np-qus');
  const purchaseUnit = document.getElementById('np-qup');
  const defaultOption = (select, names) => [...select.options].find(opt => names.includes(opt.text.toLowerCase()));
  const piece = defaultOption(stockUnit, ['piece', 'unidad', 'unit', 'each', 'ud']);
  if (piece) stockUnit.value = purchaseUnit.value = piece.value;
  const place = document.getElementById('np-loc');
  const pantry = defaultOption(place, ['pantry', 'despensa']);
  if (pantry) place.value = pantry.value;
  let linked = true;
  purchaseUnit.addEventListener('change', () => { linked = purchaseUnit.value === stockUnit.value; });
  stockUnit.addEventListener('change', () => { if (linked) purchaseUnit.value = stockUnit.value; });
}

const addStock = document.getElementById('dlg-p-buy');
if (addStock && new URLSearchParams(location.search).get('add') === '1') {
  const cleanURL = new URL(location.href);
  cleanURL.searchParams.delete('add');
  history.replaceState(history.state, '', cleanURL);
  addStock.querySelector('form').dataset.redirect = '/';
  addStock.addEventListener('close', () => { delete addStock.querySelector('form').dataset.redirect; }, {once: true});
  addStock.showModal();
}

// Enable offline caching for In-Store Shopping Mode when running at the root address.
if ('serviceWorker' in navigator && !BASE_PATH) {
  navigator.serviceWorker.register('/static/sw.js', { scope: '/shopping', updateViaCache: 'none' }).catch(() => {});
}
