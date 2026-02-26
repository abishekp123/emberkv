'use strict';
const $ = id => document.getElementById(id);
let cursors = [''], nextAfter = '', busy = false, deleting = null;
const money = cents => '$' + (cents / 100).toFixed(2);
const byteCount = value => value.toLocaleString() + ' B';
function notice(message, error = false) {
  $('notice').hidden = !message;
  $('notice').textContent = message;
  $('notice').classList.toggle('error', error);
  $('notice').setAttribute('role', error ? 'alert' : 'status');
}
function setBusy(value) {
  busy = value;
  document.querySelectorAll('button').forEach(button => { button.disabled = value; });
  $('product-fields').disabled = value;
  if (!value) { $('previous').disabled = cursors.length === 1; $('next').disabled = !nextAfter; }
}
async function api(path, options = {}) {
  const response = await fetch(path, options);
  if (response.status === 204) return null;
  const data = await response.json().catch(() => ({error: 'The server returned an unreadable response.'}));
  if (!response.ok) throw new Error(data.error || 'Request failed (' + response.status + ').');
  return data;
}
function jsonRequest(method, data) { return {method, headers: {'Content-Type': 'application/json'}, body: JSON.stringify(data)}; }
function resetEditor(focus = false) {
  $('product-form').reset(); $('product-id').value = '';
  $('editor-title').textContent = 'Add a product'; $('save').textContent = 'Add product'; $('cancel').hidden = true;
  if (focus) $('name').focus();
}
function textElement(tag, className, content) { const node = document.createElement(tag); node.className = className; node.textContent = content; return node; }
function renderProducts(products) {
  $('product-rows').replaceChildren();
  $('empty-state').hidden = products.length > 0;
  $('products-table').hidden = products.length === 0;
  $('empty-title').textContent = cursors.length > 1 ? 'No more products here' : 'Room for your first product';
  $('empty-message').textContent = cursors.length > 1 ? 'Go back or refresh to see the latest catalog.' : 'Add a name, a description, and a price to get started.';
  for (const product of products) {
    const row = document.createElement('tr'), details = document.createElement('td'), price = document.createElement('td'), actionsCell = document.createElement('td');
    details.append(textElement('span', 'product-name', product.name), textElement('span', 'product-description', product.description), textElement('span', 'product-id', product.id));
    price.className = 'price'; price.textContent = money(product.price_cents);
    const actions = document.createElement('div'); actions.className = 'row-actions';
    const edit = textElement('button', 'quiet', 'Edit'); edit.type = 'button'; edit.setAttribute('aria-label', 'Edit ' + product.name); edit.addEventListener('click', () => editProduct(product.id));
    const remove = textElement('button', 'quiet delete', 'Delete'); remove.type = 'button'; remove.setAttribute('aria-label', 'Delete ' + product.name); remove.addEventListener('click', () => { deleting = product; $('delete-name').textContent = product.name; $('delete-dialog').showModal(); });
    actions.append(edit, remove); actionsCell.append(actions); row.append(details, price, actionsCell); $('product-rows').append(row);
  }
  $('page-label').textContent = 'Page ' + cursors.length;
}
async function refresh() {
  $('product-list').setAttribute('aria-busy', 'true');
  try {
    const [page, stats] = await Promise.all([
      api('/api/products?limit=10&after=' + encodeURIComponent(cursors.at(-1))), api('/api/stats')
    ]);
    nextAfter = page.next_after; renderProducts(page.products);
    $('live-keys').textContent = stats.live_keys.toLocaleString(); $('live-bytes').textContent = byteCount(stats.live_bytes); $('log-bytes').textContent = byteCount(stats.log_bytes);
  } finally { $('product-list').setAttribute('aria-busy', 'false'); }
}
async function action(work) {
  if (busy) return;
  setBusy(true);
  try { await work(); }
  catch (error) { notice(error.message || 'Could not connect. Check that the local server is running.', true); }
  finally { setBusy(false); }
}
async function editProduct(id) {
  await action(async () => {
    const product = await api('/api/products/' + id);
    $('product-id').value = product.id; $('name').value = product.name; $('description').value = product.description; $('price').value = product.price_cents;
    $('editor-title').textContent = 'Edit product'; $('save').textContent = 'Save changes'; $('cancel').hidden = false;
  });
  $('name').focus();
}
$('product-form').addEventListener('submit', event => {
  event.preventDefault();
  action(async () => {
    const price = Number($('price').value);
    if (!Number.isSafeInteger(price) || price < 0 || price > 1000000000) throw new Error('Enter a whole number of cents from 0 to 1000000000.');
    const id = $('product-id').value;
    const product = await api('/api/products' + (id ? '/' + id : ''), jsonRequest(id ? 'PUT' : 'POST', {name: $('name').value, description: $('description').value, price_cents: price}));
    resetEditor(); cursors = ['']; notice(product.name + (id ? ' updated.' : ' added.')); await refresh();
  });
});
$('new-product').addEventListener('click', () => resetEditor(true));
$('cancel').addEventListener('click', () => resetEditor(true));
$('refresh').addEventListener('click', () => action(async () => { cursors = ['']; await refresh(); notice('Catalog refreshed.'); }));
$('next').addEventListener('click', () => action(async () => { cursors.push(nextAfter); try { await refresh(); } catch(error) { cursors.pop(); throw error; } }));
$('previous').addEventListener('click', () => action(async () => { const cursor = cursors.pop(); try { await refresh(); } catch(error) { cursors.push(cursor); throw error; } }));
$('confirm-delete').addEventListener('click', () => action(async () => {
  if (!deleting) return;
  const product = deleting; $('delete-dialog').close();
  await api('/api/products/' + product.id, {method: 'DELETE'});
  if ($('product-id').value === product.id) resetEditor();
  deleting = null; cursors = ['']; notice(product.name + ' deleted.'); await refresh();
}));
$('compact').addEventListener('click', () => action(async () => {
  $('compact').textContent = 'Compacting…';
  try {
    const result = await api('/api/compact', {method: 'POST'});
    const change = result.before.log_bytes - result.after.log_bytes;
    $('compact-result').textContent = 'Log: ' + byteCount(result.before.log_bytes) + ' → ' + byteCount(result.after.log_bytes) + '. ' + (change >= 0 ? byteCount(change) + ' reclaimed.' : 'Grew by ' + byteCount(-change) + '.');
    await refresh(); notice('Compaction complete. Your current products are preserved.');
  } finally { $('compact').textContent = 'Compact storage'; }
}));
action(async () => {
  try { await refresh(); }
  catch(error) { $('empty-title').textContent = 'Could not load the catalog'; $('empty-message').textContent = 'Check the server and use Refresh to try again.'; throw error; }
});
