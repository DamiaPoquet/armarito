// Saves shopping check-offs locally when you lose signal in the store and syncs them once you reconnect.
import { apiCall, appURL, idempotencyKey, showShoppingCount, toast, tr } from './app.js?v=4';

const DB_NAME = 'armarito_offline_v1';
const STORE = 'mutations';

function openIDB() {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, 1);
    req.onupgradeneeded = () => {
      if (!req.result.objectStoreNames.contains(STORE)) {
        req.result.createObjectStore(STORE, { keyPath: 'id' });
      }
    };
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

async function enqueueMutation(mut) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(STORE, 'readwrite');
    tx.objectStore(STORE).put(mut);
    tx.oncomplete = () => { db.close(); resolve(); };
    tx.onerror = () => reject(tx.error);
  });
}

async function getAllMutations() {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(STORE, 'readonly');
    const req = tx.objectStore(STORE).getAll();
    req.onsuccess = () => { db.close(); resolve(req.result || []); };
    req.onerror = () => reject(req.error);
  });
}

async function deleteMutation(id) {
  const db = await openIDB();
  return new Promise((resolve, reject) => {
    const tx = db.transaction(STORE, 'readwrite');
    tx.objectStore(STORE).delete(id);
    tx.oncomplete = () => { db.close(); resolve(); };
    tx.onerror = () => reject(tx.error);
  });
}

const storeMode = document.body.classList.contains('shop-mode');
if (storeMode) document.querySelector('.shopping-layout').prepend(document.querySelector('.checklist'));

let checkboxes = [...document.querySelectorAll('input.shop-check')];
let writing = 0;
let queued = false;
let busy = false;

// Keep the checked section and aisles consistent with the server, including
// check-offs restored from IndexedDB. Move the actual controls to keep state.
function groupRows() {
  const panel = document.getElementById('shop-items');
  const groups = new Map(), done = [];
  for (const cb of checkboxes) {
    const row = cb.closest('.shop-row');
    row.classList.toggle('is-done', cb.checked);
    if (cb.checked) { done.push(row); continue; }
    const group = row.dataset.group;
    if (!groups.has(group)) groups.set(group, []);
    groups.get(group).push(row);
  }
  if (!checkboxes.length) return;
  const focused = panel.contains(document.activeElement) && document.activeElement;
  const contents = document.createDocumentFragment();
  function append(label, rows, showGroup) {
    if (label) {
      const title = document.createElement('h3');
      title.className = 'aisle-head';
      title.textContent = label;
      contents.append(title);
    }
    for (const row of rows) {
      const name = row.querySelector('.group-name');
      if (name) name.hidden = !showGroup;
      contents.append(row);
    }
  }
  for (const [group, rows] of groups) {
    append(groups.size > 1 ? group || panel.dataset.other : '', rows, groups.size === 1);
  }
  if (done.length) append(groups.size ? panel.dataset.done : '', done, true);
  panel.replaceChildren(contents);
  if (focused) focused.focus({preventScroll: true});
}

function remainingElsewhere(doc) {
  const total = Number(doc.querySelector('[data-outstanding]')?.dataset.outstanding || 0);
  return Math.max(0, total - checkboxes.filter(cb => !cb.checked).length);
}
let otherLists = remainingElsewhere(document);
function showProgress() {
  const count = checkboxes.filter(cb => cb.checked).length;
  const progress = document.getElementById('shop-progress');
  document.getElementById('shop-total').textContent = count + ' / ' + checkboxes.length;
  showShoppingCount(otherLists + checkboxes.length - count);
  document.getElementById('notes-hint').hidden = !checkboxes.some(cb => cb.checked && !cb.dataset.product);
  progress.hidden = !checkboxes.length;
  progress.max = checkboxes.length || 1;
  progress.value = count;
  document.querySelector('.shop-bottom').hidden = !count;
  document.querySelectorAll('.shop-bottom button').forEach(button => {
    button.disabled = busy || !!writing || queued || !navigator.onLine ||
      (button.dataset.action === 'shop-purchase-checked' && !checkboxes.some(cb => cb.checked && cb.dataset.product));
  });
}

// A successful online check-off also needs to survive a later offline reload.
// Only store mode is cached, and several quick taps can share one refresh.
let saveTimer;
function refreshOfflineCopy() {
  if (!storeMode || !navigator.serviceWorker?.controller) return;
  clearTimeout(saveTimer);
  saveTimer = setTimeout(() => {
    if (navigator.onLine && !writing && !queued && !busy) fetch(location.href, {cache:'no-store'}).catch(() => {});
  }, 250);
}

const retrySync = document.getElementById('retry-sync');
let syncing = false;
let syncFailed = false;
retrySync.addEventListener('click', syncQueue);

async function syncQueue() {
  if (!navigator.onLine || syncing) return;
  syncing = true;
  syncFailed = false;
  retrySync.hidden = true;
  let synced = 0;
  try {
    // Stop at the first unsaved change. Replaying a later toggle for the
    // same row out of order could silently reverse the shopper's choice.
    while (navigator.onLine) {
      const pending = await getAllMutations();
      if (!pending.length) break;
      for (const m of pending.sort((a, b) => a.ts - b.ts)) {
        const res = await fetch(appURL(m.url), {
          method: m.method,
          headers: { 'Content-Type': 'application/json', 'Idempotency-Key': m.id },
          body: JSON.stringify(m.body),
        });
        if (!res.ok && res.status !== 404) throw new Error('sync failed');
        await deleteMutation(m.id);
        synced++;
      }
    }
  } catch {
    syncFailed = true;
  } finally {
    syncing = false;
    await updateOfflineBanner();
  }
  if (synced > 0) {
    refreshOfflineCopy();
    toast(tr('js.offline_synced', { count: synced }));
  }
}

async function updateOfflineBanner() {
  const banner = document.getElementById('offline-banner');
  if (!banner) return;
  const pending = await getAllMutations().catch(() => []);
  queued = pending.length > 0;
  showProgress();
  // Checkmarks can be queued. Other edits need a working connection.
  document.querySelectorAll('[data-action="shop-add-missing"], .shop-edit, .shop-add button[type=submit], [commandfor="new-list"]').forEach(button => {
    button.disabled = !navigator.onLine || busy || !!writing || queued;
  });
  const status = banner.querySelector('span');
  retrySync.hidden = !navigator.onLine || !queued || !syncFailed;
  if (!navigator.onLine) {
    banner.hidden = false;
    status.textContent = tr('js.offline_active', { count: pending.length }) + ' ' + tr('js.reconnect');
  } else if (pending.length > 0) {
    banner.hidden = false;
    status.textContent = tr(syncFailed ? 'js.sync_failed' : 'js.offline_syncing', { count: pending.length });
  } else {
    banner.hidden = true;
  }
}

// Save checkbox toggles immediately and queue them when offline.
document.addEventListener('change', async (e) => {
  const cb = e.target?.closest?.('input.shop-check');
  if (!cb) return;
  const keyboard = cb.matches(':focus-visible');
  const listId = cb.dataset.listId;
  const itemId = cb.dataset.itemId;
  const done = cb.checked;
  groupRows();
  cb.disabled = true;
  writing++;
  showProgress();
  updateOfflineBanner();

  const mut = {
    id: idempotencyKey(),
    ts: Date.now(),
    method: 'PATCH',
    url: `/api/v1/shopping-lists/${listId}/items/${itemId}`,
    body: { done },
  };

  try {
    if (!navigator.onLine || queued) throw new Error('offline');
    const res = await fetch(appURL(mut.url), {
      method: mut.method,
      headers: { 'Content-Type': 'application/json', 'Idempotency-Key': mut.id },
      body: JSON.stringify(mut.body),
    });
    if (!res.ok) throw new Error('sync failed');
  } catch {
    try { await enqueueMutation(mut); } catch {
      cb.checked = !done;
      groupRows();
      toast(tr('js.shop_retry'), {isError: true});
    }
  } finally {
    cb.disabled = false;
    if (keyboard && document.activeElement === document.body) cb.focus();
    writing--;
    await updateOfflineBanner();
    if (queued && navigator.onLine) syncQueue();
    else if (!queued) refreshOfflineCopy();
  }
});

async function restoreCheckmarks() {
  const pending = await getAllMutations().catch(() => []);
  for (const change of pending.sort((a, b) => a.ts - b.ts)) {
    const cb = checkboxes.find(el => change.url === '/api/v1/shopping-lists/' + el.dataset.listId + '/items/' + el.dataset.itemId);
    if (!cb) continue;
    cb.checked = change.body.done;
  }
  if (pending.length) groupRows();
  await updateOfflineBanner();
  if (pending.length) await syncQueue();
}

window.addEventListener('online', async () => { await syncQueue(); updateOfflineBanner(); });
window.addEventListener('offline', updateOfflineBanner);
showProgress();
restoreCheckmarks();

// Type a free-form item or choose a catalog match. Quantity and note stay
// optional, and the next item can be entered without a page navigation.
const entry = document.getElementById('shop-entry');
const query = document.getElementById('shop-query');
const select = document.getElementById('shop-product');
const listbox = document.getElementById('shop-suggestions');
const note = document.getElementById('shop-note');
const quantity = document.getElementById('shop-quantity');
const extras = entry.querySelector('details');
const measured = option => /^(g|gr|gram(s)?|gramos?|m[lL]|millilit(er|re)s?|mililitros?)$/i.test(option?.dataset.unit || '');
let pickedAmount = false;
quantity.addEventListener('input', () => { pickedAmount = true; });
function askQuantity(focus) {
  extras.open = true;
  if (!pickedAmount) quantity.value = '';
  if (focus) { quantity.focus(); quantity.select(); }
}
const hint = document.getElementById('shop-hint');
const endpoint = '/api/v1/shopping-lists/' + entry.dataset.listId + '/items';
const fold = text => text.trim().toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '');
const options = Array.from(select.options).slice(1).map(o => ({o, name: fold(o.text)}));
let activeIndex = -1;
let matches = [];

function hideMatches() {
  listbox.hidden = true;
  activeIndex = -1;
  query.setAttribute('aria-expanded', 'false');
  query.removeAttribute('aria-activedescendant');
}

function matchProduct() {
  const name = fold(query.value);
  const match = name && options.find(row => row.name === name);
  select.value = match ? match.o.value : '';
  const unit = document.getElementById('shop-unit');
  unit.textContent = match?.o?.dataset.unit ? '(' + match.o.dataset.unit + ')' : '';
  const existing = name && [...document.querySelectorAll('.shop-row:not(.is-done)')].some(row => fold(row.dataset.productName) === name);
  hint.textContent = existing ? tr('js.shop_added_more', {name:query.value.trim()}) : '';
}

function suggest() {
  hideMatches();
  matchProduct();
  const q = fold(query.value);
  if (!q || busy || queued || !navigator.onLine) return;
  matches = options.filter(row => row.name.includes(q)).slice(0,6);
  if (!matches.length) return;
  listbox.replaceChildren();
  matches.forEach(({o}, i) => {
    const row = document.createElement('div');
    row.id = 'suggestion-' + i;
    row.className = 'nav-link';
    row.setAttribute('role','option');
    row.setAttribute('aria-selected','false');
    const art = document.createElement('i');
    art.className = 'art ' + o.dataset.art;
    art.setAttribute('aria-hidden','true');
    const label = document.createElement('span');
    label.textContent = o.text;
    const add = document.createElement('b');
    const amount = quantity.value || '1';
    add.textContent = measured(o) && !pickedAmount ? o.dataset.unit + ' ›' : '+ ' + amount + ' ' + o.dataset.unit;
    row.append(art,label,add);
    row.addEventListener('click', () => choose(i));
    listbox.append(row);
  });
  listbox.hidden = false;
  query.setAttribute('aria-expanded','true');
}

function choose(i) {
  query.value = matches[i].o.text;
  hideMatches();
  matchProduct();
  if (measured(matches[i].o) || extras.open) askQuantity(true);
  else entry.requestSubmit();
}

query.addEventListener('input', () => {
  query.setCustomValidity('');
  if (!quantity.value && !pickedAmount) quantity.value = '1';
  suggest();
});
query.addEventListener('click', suggest);
query.addEventListener('keydown', e => {
  if (listbox.hidden) return;
  if (e.key === 'Escape') { e.preventDefault(); hideMatches(); return; }
  if (e.key === 'Enter' && activeIndex >= 0) { e.preventDefault(); choose(activeIndex); return; }
  if (!['ArrowDown','ArrowUp'].includes(e.key)) return;
  e.preventDefault();
  activeIndex = e.key === 'ArrowDown' ? (activeIndex + 1) % matches.length :
    (activeIndex <= 0 ? matches.length : activeIndex) - 1;
  Array.from(listbox.children).forEach((el,i) => el.setAttribute('aria-selected', String(i === activeIndex)));
  const current = listbox.children[activeIndex];
  query.setAttribute('aria-activedescendant',current.id);
  current.scrollIntoView({block:'nearest'});
});
document.addEventListener('pointerdown', e => {
  if (e.target !== query && !listbox.contains(e.target)) hideMatches();
});
query.addEventListener('keydown', e => { if (e.key === 'Tab') hideMatches(); });
document.getElementById('shop-quantity').addEventListener('invalid', () => { entry.querySelector('details').open = true; });

const url = new URL(location.href);
const prefill = url.searchParams.get('product_id');
if (prefill) {
  select.value = prefill;
  query.value = select.selectedOptions[0]?.text || '';
  matchProduct();
  if (measured(select.selectedOptions[0])) askQuantity(false);
  url.searchParams.delete('product_id');
  history.replaceState(history.state,'',url);
}

// Read the authoritative merged quantities and update the offline copy too.
async function updateList() {
  const response = await fetch(location.href, {cache: 'no-store'});
  if (!response.ok || response.redirected) throw new Error();
  const doc = new DOMParser().parseFromString(await response.text(), 'text/html');
  const list = doc.querySelector('.checklist');
  if (!list) throw new Error();
  document.querySelector('.checklist').replaceWith(list);
  if (doc.querySelector('.tabs')) document.querySelector('.tabs')?.replaceWith(doc.querySelector('.tabs'));
  checkboxes = [...document.querySelectorAll('input.shop-check')];
  otherLists = remainingElsewhere(doc);
  showProgress();
}

async function changeList(form, method, path, body, success) {
  if (busy || writing || queued) return;
  const error = form.querySelector('.form-error');
  error.hidden = true;
  if (!navigator.onLine) {
    error.textContent = tr('js.reconnect');
    error.hidden = false;
    return;
  }
  const editing = checkboxes.find(cb => path === endpoint + '/' + cb.dataset.itemId);
  const position = checkboxes.indexOf(editing);
  let restoreFocus;
  busy = true;
  updateOfflineBanner();
  form.setAttribute('aria-busy','true');
  form.querySelectorAll('button,input').forEach(el => {el.disabled = true;});
  checkboxes.forEach(cb => {cb.disabled = true;});
  try {
    await apiCall(method,path,body,{idempotent:method === 'POST'});
    form.closest('dialog')?.close();
    form.reset();
    hint.textContent = '';
    if (form === entry) {
      query.value = '';
      select.value = '';
      pickedAmount = false;
      extras.open = false;
    }
    try {
      await updateList();
      if (editing) {
        const cb = checkboxes.find(el => el.dataset.itemId === editing.dataset.itemId)
          || checkboxes[Math.min(position, checkboxes.length - 1)];
        restoreFocus = cb?.closest('.shop-row').querySelector('.shop-edit') || query;
      }
      toast(success);
    } catch { toast(tr('js.shop_refresh'),{isError:true}); }
  } catch (err) {
    error.textContent = err instanceof TypeError ? tr('js.shop_retry') : err.message;
    error.hidden = false;
  } finally {
    busy = false;
    form.removeAttribute('aria-busy');
    form.querySelectorAll('button,input').forEach(el => {el.disabled = false;});
    checkboxes.forEach(cb => {cb.disabled = false;});
    if (form === entry) {matchProduct(); query.focus({preventScroll:true});}
    await updateOfflineBanner();
    restoreFocus?.focus();
  }
}

entry.addEventListener('submit', e => {
  e.preventDefault();
  const name = query.value.trim();
  if (!name) { query.value = ''; query.reportValidity(); return; }
  hideMatches();
  matchProduct();
  if (measured(select.selectedOptions[0]) && !pickedAmount) {
    askQuantity(true);
    return;
  }
  const body = {amount: Number(quantity.value)};
  if (select.value) {
    body.product_id = Number(select.value);
    body.note = note.value.trim();
  } else body.note = [name,note.value.trim()].filter(Boolean).join(' · ');
  changeList(entry,'POST',endpoint,body,tr('js.shop_added',{name}));
});

const edit = document.getElementById('shop-edit-form');
const editNote = document.getElementById('edit-note');
const editAmount = document.getElementById('edit-amount');
const editTitle = document.getElementById('edit-item-title');
const defaultTitle = editTitle.textContent;
let editPath;
document.addEventListener('click', e => {
  const button = e.target.closest('.shop-edit');
  if (!button) return;
  const row = button.closest('.shop-row');
  editPath = endpoint + '/' + row.querySelector('input').dataset.itemId;
  const {productName,amount,unit,note} = row.dataset;
  editTitle.textContent = productName || defaultTitle;
  edit.querySelector('.form-error').hidden = true;
  const label = document.getElementById('edit-label');
  label.textContent = productName ? label.dataset.product : label.dataset.text;
  editNote.required = !productName;
  editNote.value = note;
  editAmount.value = amount;
  document.getElementById('edit-unit').textContent = unit ? '(' + unit + ')' : '';
});
edit.addEventListener('submit', e => {
  e.preventDefault();
  if (editNote.required && !editNote.value.trim()) {editNote.value = ''; editNote.reportValidity(); return;}
  changeList(edit, 'PATCH', editPath, {note:editNote.value.trim(),amount:Number(editAmount.value)}, tr('js.saved'));
});
document.getElementById('shop-delete').addEventListener('click', e => {
  if (confirm(e.currentTarget.dataset.confirm)) changeList(edit,'DELETE',editPath,null,tr('js.saved'));
});
