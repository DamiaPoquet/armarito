// The server scopes quantities to the selected location and product group.
// Search, attention filters and layout changes stay local to the current set.
export function initPantry({appURL, tr, PlainDate}) {
  const list = document.getElementById('stock-list');
  if (!list) return;
  const search = document.getElementById('stock-search');
  const state = document.getElementById('stock-state');
  const filters = document.getElementById('stock-filters');
  const locationID = document.getElementById('loc-filter').value;
  const groupID = document.getElementById('group-filter').value;
  const tiles = [...document.querySelectorAll('[data-filter]')];
  const active = document.getElementById('active-state');
  let rows = [...list.children];
  const url = new URL(location.href);
  const create = document.getElementById('create-search');
  const restock = document.getElementById('restock-search');
  const clear = document.getElementById('clear-query');
  const reset = document.getElementById('reset-filters');
  const recipes = document.getElementById('soon-recipes');
  const catalog = Array.from(document.getElementById('p-prod').options).slice(1);
  const sort = document.getElementById('stock-sort');
  sort.value = url.searchParams.get('sort') || '';
  const direction = document.getElementById('sort-direction');
  let sortKey = sort.value;
  let descending = url.searchParams.get('direction') === 'desc';
  const arrow = document.querySelector('.sort-label .icon');
  const headers = document.querySelectorAll('[data-sort]');
  const collator = new Intl.Collator(document.documentElement.lang, { numeric: true, sensitivity: 'base' });
  function order() {
    sort.value = sortKey;
    direction.value = descending ? 'desc' : '';
    // Original server order is the stock service's expiry priority.
    const sorted = rows.slice();
    if (sortKey === 'quantity') sorted.sort((a,b) => Number(a.dataset.quantity) - Number(b.dataset.quantity));
    else if (sortKey) sorted.sort((a,b) => collator.compare(a.dataset[sortKey], b.dataset[sortKey]));
    if (descending) sorted.reverse();
    if (sorted.length !== list.children.length || sorted.some((row, i) => row !== list.children[i])) list.replaceChildren(...sorted);
    headers.forEach(btn => {
      const current = btn.dataset.sort === sortKey;
      btn.classList.toggle('sort-label', current);
      btn.setAttribute('aria-pressed', String(current));
      const labels = btn.parentElement.dataset;
      const label = btn.textContent.trim();
      btn.setAttribute('aria-label', current ? label + ', ' + (descending ? labels.sortDown : labels.sortUp) : label);
      if (current) btn.append(arrow);
    });
    arrow.classList.toggle('reversed', descending);
  }
  order();
  headers.forEach(btn => btn.addEventListener('click', () => {
    descending = sortKey === btn.dataset.sort && !descending;
    sortKey = btn.dataset.sort;
    order();
    filter(state.value);
  }));
  sort.addEventListener('change', () => { direction.value = ''; });
  filters.closest('dialog').addEventListener('close', () => {
    document.getElementById('loc-filter').value = locationID;
    document.getElementById('group-filter').value = groupID;
    sort.value = sortKey;
    state.value = url.searchParams.get('status') || '';
    direction.value = descending ? 'desc' : '';
  });
  const normalize = s => s.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '');
  const indexRows = () => rows.map(row => ({
    name: normalize(row.dataset.name + ' ' + row.dataset.description + ' ' + row.dataset.location),
    states: row.dataset.states.trim().split(/\s+/).filter(Boolean)
  }));
  let index = indexRows();
  const setParam = (key, value) => value ? url.searchParams.set(key, value) : url.searchParams.delete(key);
  function filter(value) {
    const tile = tiles.find(el => el.dataset.filter === value) || tiles[0];
    state.value = tile.dataset.filter;
    active.hidden = state.value !== 'stocked';
    active.querySelector('span').textContent = tile.querySelector('span').textContent;
    const q = normalize(search.value.trim());
    const counts = { '': 0, soon: 0, stocked: 0, past: 0, low: 0 };
    let total = 0;
    rows.forEach((row, i) => {
      const match = index[i].name.includes(q);
      if (match) {
        counts['']++;
        for (const key of index[i].states) counts[key]++;
      }
      const show = match && (!state.value || index[i].states.includes(state.value));
      if (row.hidden === show) row.hidden = !show;
      if (show) total++;
    });
    tiles.forEach(el => {
      el.setAttribute('aria-pressed', String(el === tile));
      el.querySelector('strong').textContent = counts[el.dataset.filter];
    });
    document.getElementById('stock-count').textContent = total;
    const scoped = locationID || groupID;
    clear.hidden = !search.value;
    reset.hidden = !(scoped || state.value === 'stocked' || sortKey || descending || (q && state.value)) || !total;
    recipes.hidden = state.value !== 'soon' || !total;
    document.getElementById('stock-empty').hidden = total > 0;
    const filtered = !!(q || state.value || scoped);
    document.getElementById('no-matches').hidden = !filtered;
    document.getElementById('no-stock').hidden = filtered;
    // A product can still be in the catalog after the last batch is used.
    const missing = q && !counts[''] && !scoped;
    const match = missing && catalog.find(o => normalize(o.text) === q);
    create.hidden = !missing || !!match;
    restock.hidden = !match;
    if (match) {
      restock.dataset.productId = match.value;
      restock.textContent = tr('js.pantry_empty_match', {name: match.text});
    } else if (missing) {
      create.href = appURL('/catalog?new_name=' + encodeURIComponent(search.value.trim()));
    }
    setParam('sort', sortKey);
    setParam('direction', descending ? 'desc' : '');
    setParam('status', state.value);
    setParam('q', search.value.trim());
    if (location.href !== url.href) {
      // Some embedded browsers rate-limit history changes while typing.
      try { history.replaceState(history.state, '', url); } catch {}
    }
  }

  function returnToResults() {
    // When the toolbar is pinned, show the first match instead of staying
    // halfway down a newly shortened list.
    if (list.getBoundingClientRect().top < 0) list.parentElement.scrollIntoView({block:'start'});
  }
  clear.addEventListener('click', () => {
    search.value = '';
    filter(state.value);
    search.focus();
    returnToResults();
  });
  search.addEventListener('input', () => {
    filter(state.value);
    returnToResults();
  });
  document.querySelectorAll('[data-clear-scope]').forEach(button => button.addEventListener('click', () => {
    url.searchParams.delete(button.dataset.clearScope);
    location.assign(url);
  }));
  function resetResults(event) {
    if (locationID || groupID || event.metaKey || event.ctrlKey) return;
    event.preventDefault();
    filters.closest('dialog').close();
    search.value = '';
    sortKey = '';
    descending = false;
    order();
    filter('');
    tiles[0].focus({preventScroll: true});
    returnToResults();
  }
  reset.addEventListener('click', resetResults);
  document.querySelectorAll('[data-reset]').forEach(link => link.addEventListener('click', resetResults));
  filters.addEventListener('submit', event => {
    if (document.getElementById('loc-filter').value !== locationID || document.getElementById('group-filter').value !== groupID) return;
    event.preventDefault();
    sortKey = sort.value;
    descending = direction.value === 'desc';
    order();
    filter(state.value);
    filters.closest('dialog').close();
    returnToResults();
  });
  search.addEventListener('keydown', e => {
    if (e.key === 'Enter') { e.preventDefault(); search.blur(); }
  });
  tiles.forEach(el => el.addEventListener('click', () => {
    filter(state.value === el.dataset.filter ? '' : el.dataset.filter);
    returnToResults();
  }));
  active.addEventListener('click', () => {
    filter('');
    if (matchMedia('(pointer: fine)').matches) search.focus();
  });
  filter(url.searchParams.get('status'));

  const views = document.querySelectorAll('button[data-view]');
  function setView(view) {
    document.documentElement.dataset.view = view;
    views.forEach(btn => btn.setAttribute('aria-pressed', String(btn.dataset.view === view)));
  }
  views.forEach(btn => btn.addEventListener('click', () => {
    const focused = document.activeElement === btn;
    setView(btn.dataset.view);
    if (focused && !btn.getClientRects().length) [...views].find(b => b !== btn)?.focus();
    try { localStorage.setItem('pantry-view', btn.dataset.view); } catch {}
  }));
  setView(document.documentElement.dataset.view || 'list');

  // Set a sensible default in the selected product's purchase or consumption unit.
  const item = document.getElementById('dlg-item');
  const purchase = document.getElementById('dlg-purchase');
  const consume = document.getElementById('dlg-consume');
  const product = dialog => dialog.querySelector('[name="product_id"]');
  function setAvailableProducts() {
    const stocked = new Set(rows.filter(row => row.dataset.states.includes('stocked')).map(row => row.dataset.productId));
    for (const opt of product(consume).options) opt.disabled = !!opt.value && !stocked.has(opt.value);
  }
  setAvailableProducts();
  const dueLabel = purchase.querySelector('[for="p-due"]');
  const dueHint = document.getElementById('p-due-hint');
  const defaultLabel = dueLabel.textContent;
  const defaultHint = dueHint.textContent;
  const purchaseLoc = document.getElementById('p-loc');
  const dateFormat = new Intl.DateTimeFormat(document.documentElement.lang, {dateStyle:'medium',timeZone:'UTC'});
  const useTitle = document.getElementById('dlg-consume-title');
  const useDefault = useTitle.textContent;
  const checkDate = document.getElementById('check-date');
  const useError = document.getElementById('c-amt-err');
  const amountError = useError.textContent;
  function showAmountError() {
    const input = document.getElementById('c-amt');
    const unit = product(consume).selectedOptions[0]?.dataset.unit;
    useError.textContent = input.validity.rangeOverflow ?
      tr('js.too_much', {amount: input.max + ' ' + unit}) : amountError;
  }
  document.getElementById('c-amt').addEventListener('input', showAmountError);
  function showShelfLife(option) {
    const due = document.getElementById('p-due');
    dueLabel.textContent = defaultLabel;
    dueHint.textContent = defaultHint;
    if (!option?.value) {
      delete due.dataset.days;
      due.dispatchEvent(new Event('shelf-life'));
      return;
    }
    dueLabel.textContent = option.dataset.dueType === 'expiration' ? dueLabel.dataset.use : dueLabel.dataset.best;
    const where = purchaseLoc.value || option.dataset.location;
    const freezer = [...purchaseLoc.options].some(o => o.value === where && o.hasAttribute('data-freezer'));
    const days = (freezer && Number(option.dataset.freezerDays)) || Number(option.dataset.days);
    due.dataset.days = days;
    due.dispatchEvent(new Event('shelf-life'));
    dueHint.textContent = days >= 0 ? dueHint.dataset.template.replace('{date}',
      dateFormat.format(new Date(PlainDate.addDays(dueHint.dataset.today, days)))) : dueHint.dataset.none;
  }
  purchaseLoc.addEventListener('change', () => showShelfLife(product(purchase).selectedOptions[0]));
  function configure(dialog) {
    const option = product(dialog).selectedOptions[0];
    const unit = option?.dataset.unit;
    dialog.querySelector(dialog === purchase ? '#p-unit' : '#c-unit').textContent = unit ? '(' + unit + ')' : '';
    if (dialog === purchase) showShelfLife(option);
    if (dialog === consume) {
      const row = rows.find(row => row.dataset.productId === option?.value);
      const date = row?.querySelector('.stock-date');
      const past = row?.dataset.states.includes('past');
      useTitle.textContent = past ? useTitle.dataset.review : useDefault;
      checkDate.hidden = !past;
      if (past) checkDate.querySelector('strong').textContent = date.dataset.dateType + ' · ' + date.querySelector('time').textContent;
      const amount = document.getElementById('c-amt');
      const available = Number(row?.dataset.available);
      const quick = Number(option?.dataset.quick);
      amount.value = past || !quick || row?.dataset.ask === 'true' ? '' : Math.min(quick, available || quick);
      amount.max = available > 0 ? available : '';
      showAmountError();
      const hint = document.getElementById('c-left');
      hint.textContent = available > 0 ? hint.dataset.label + ' ' + available + ' ' + unit : '';
      const last = document.getElementById('c-last');
      last.hidden = !available;
      last.onclick = () => { amount.value = available; amount.dispatchEvent(new Event('input',{bubbles:true})); };
    }
  }
  [purchase, consume].forEach(dialog => {
    product(dialog).addEventListener('change', () => configure(dialog));
    dialog.addEventListener('close', () => {
      document.getElementById('repeat-status').hidden = true;
      dialog.querySelector('form').reset();
      dialog.querySelector('details').open = false;
      configure(dialog);
    });
  });
  const openPurchase = id => {
    product(purchase).value = id || '';
    configure(purchase);
    if (!purchase.open) purchase.showModal();
    if (matchMedia('(pointer: fine)').matches) {
      const field = id ? document.getElementById('p-amt') : product(purchase);
      field.focus();
      field.select?.();
    }
  };
  restock.addEventListener('click', () => openPurchase(restock.dataset.productId));
  document.getElementById('start-purchase')?.addEventListener('click', event => {
    event.preventDefault();
    const q = normalize(search.value.trim());
    const match = catalog.find(o => q && normalize(o.text) === q);
    openPurchase(match?.value);
  });
  purchase.addEventListener('next-purchase', () => {
    purchase.querySelector('form').reset();
    purchase.querySelector('details').open = false;
    openPurchase('');
    purchase.scrollTop = 0;
  });
  let selected;
  list.addEventListener('click', e => {
    const row = e.target.closest('.stock-row');
    if (!row || !e.target.closest('.item-more')) return;
    selected = row;
    const {name, productId, states, consume: qty, unit, open} = row.dataset;
    const stocked = states.includes('stocked');
    document.getElementById('item-title').textContent = name;
    const art = row.querySelector('.art').cloneNode(true);
    art.id = 'item-art';
    document.getElementById('item-art').replaceWith(art);
    const due = row.querySelector('.stock-date');
    const time = due.querySelector('time');
    document.getElementById('item-info').textContent = [
      row.querySelector('.quantity').textContent.trim(), row.dataset.location,
      time && due.dataset.dateType + ' ' + time.textContent
    ].filter(Boolean).join(' · ');
    const useBtn = item.querySelector('[data-action="quick-consume"]');
    const openBtn = item.querySelector('[data-action="quick-open"]');
    item.querySelector('[data-adjust="consume"]').hidden = !stocked;
    useBtn.hidden = !stocked || !Number(qty);
    useBtn.querySelector('strong').textContent = qty + ' ' + unit;
    openBtn.hidden = !stocked || !Number(open);
    Object.assign(useBtn.dataset, { name, productId, amount: qty, unit, locationId: locationID });
    Object.assign(openBtn.dataset, { name, productId, amount: open, locationId: locationID });
    document.getElementById('item-recipes').href = appURL('/recipes?ingredient=' + productId);
    document.getElementById('item-list').href = appURL('/shopping?product_id=' + productId);
    document.getElementById('item-details').href = appURL('/products/' + productId);
    document.getElementById('item-print').href = appURL('/api/v1/labels/grocycode/p/' + productId);
  });
  document.addEventListener('click', e => {
    const btn = e.target.closest('[data-adjust]');
    if (!btn) return;
    const row = btn.closest('.stock-row') || selected;
    if (item.open) item.close();
    const dialog = btn.dataset.adjust === 'purchase' ? purchase : consume;
    product(dialog).value = row.dataset.productId;
    if (dialog === purchase) purchaseLoc.value = locationID;
    configure(dialog);
    dialog.showModal();
    if (matchMedia('(pointer: fine)').matches) {
      const amount = dialog.querySelector('[name="amount"]');
      amount.focus();
      amount.select();
    }
  });

  // The server owns conversions, lots and shelf life. Reconcile only the list,
  // keeping focus, filters, order and the rest of the document in place.
  let version = 0;
  return async function reconcile() {
    const current = ++version;
    const params = new URLSearchParams();
    if (locationID) params.set('location_id', locationID);
    if (groupID) params.set('product_group_id', groupID);
    const response = await fetch(appURL('/pantry/rows?' + params), {cache: 'no-store'});
    if (response.redirected || !response.ok) throw new Error('Pantry refresh failed');
    const fragment = document.createElement('template');
    fragment.innerHTML = await response.text();
    if (current !== version) return;
    const previous = new Map(rows.map(row => [row.dataset.productId, row]));
    const focused = document.activeElement;
    const origin = focused?.closest('.stock-row');
    const action = focused?.matches('.quick, .item-more, .buy') ? '.' + [...focused.classList].find(c => ['quick','item-more','buy'].includes(c)) : '';
    const next = [...fragment.content.children].map(row => {
      const old = previous.get(row.dataset.productId);
      if (old) {
        row.hidden = old.hidden;
        if (row.isEqualNode(old)) return old;
      }
      return row;
    });
    rows = next;
    setAvailableProducts();
    index = indexRows();
    order();
    filter(url.searchParams.get('status'));
    if (origin && (focused !== document.activeElement || origin.hidden)) {
      const replacement = rows.find(row => row.dataset.productId === origin.dataset.productId && !row.hidden);
      (action && replacement?.querySelector(action) || replacement?.querySelector('.stock-identity') || tiles.find(t => t.ariaPressed === 'true') || search).focus({preventScroll:true});
    }
  };
}
