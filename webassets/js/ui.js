// Behaviour shared by every page. Templates opt in with data-* attributes, and
// everything is delegated from document so swapped-in content just works.
import htmx from '../vendor/htmx.esm.min.js';

export const $ = (selector, root = document) => root.querySelector(selector);

export function onPage(selector, init) {
  const seen = new WeakSet();
  const run = () => {
    const element = $(selector);
    if (!element || seen.has(element)) return;
    seen.add(element);
    init(element);
  };
  document.addEventListener('htmx:after:process', run);
  run();
}

export const visit = (url, options) =>
  htmx.ajax('GET', url, { target: '#content', select: '#content', swap: 'outerHTML', ...options });

export function toast(message, type = 'info') {
  let box = $('#toasts');
  if (!box) {
    box = document.createElement('div');
    box.id = 'toasts';
    box.setAttribute('role', 'status');
    document.body.append(box);
  }
  const item = document.createElement('div');
  item.className = `toast ${type}`;
  item.textContent = message;
  box.append(item);
  setTimeout(() => item.remove(), 5000);
}

export async function api(method, url, body) {
  const init = { method };
  if (body instanceof FormData || body instanceof URLSearchParams) {
    init.body = body;
  } else if (body) {
    init.headers = { 'Content-Type': 'application/json' };
    init.body = JSON.stringify(body);
  }
  const response = await fetch(url, init);
  const data = await response.json().catch(() => null);
  if (!response.ok) throw new Error(data?.message || `Request failed (${response.status}).`);
  return data;
}

/*
 * <button data-post="/url"> or data-delete="/url", with optional:
 *   data-confirm="Question?"  data-done="Toast"  data-remove="selector (closest match)"
 *   data-toggle-paused        data-refresh-row   data-refresh="selector (hx-get fragment)"
 * data-refresh re-fetches the fragment so computed values on the page stay current.
 * Creates a bubbling "action:done" event.
 */
async function runAction(button) {
  const { post, delete: del, confirm: question, done, remove } = button.dataset;
  if (question && !window.confirm(question)) return;
  button.disabled = true;
  try {
    await api(post ? 'POST' : 'DELETE', post || del);
  } catch (error) {
    toast(error.message, 'error');
    return;
  } finally {
    button.disabled = false;
  }
  if (done) toast(done, 'success');
  button.closest('details.menu')?.removeAttribute('open');
  button.dispatchEvent(new CustomEvent('action:done', { bubbles: true }));
  if (remove) button.closest(remove)?.remove();
  if ('togglePaused' in button.dataset) button.closest('.podcast').classList.toggle('paused');
  if ('refresh' in button.dataset) {
    const fragment = $(button.dataset.refresh);
    const url = fragment?.getAttribute('hx-get');
    if (fragment && url) await visit(url, { target: fragment, select: button.dataset.refresh });
  }
  if ('refreshRow' in button.dataset) {
    const row = button.closest('[data-episode]');
    await htmx.ajax('GET', `/ui/episodes/${row.dataset.episode}`, { target: row, swap: 'outerHTML' });
  }
}

document.addEventListener('click', (event) => {
  const target = event.target.closest('[data-post], [data-delete], [data-menu], [data-more], [data-dialog], [data-close]');
  if (!target) return;

  const data = target.dataset;

  if (data.post || data.delete) {
    runAction(target);
  } else if ('menu' in data) {
    document.documentElement.classList.toggle('menu-open');
  } else if ('more' in data) {
    const clamped = target.previousElementSibling.classList.toggle('clamp');
    target.textContent = clamped ? 'show more' : 'show less';
  } else if (data.dialog) {
    document.getElementById(data.dialog).showModal();
  } else if ('close' in data) {
    target.closest('dialog').close();
  }
});

const placeholder = '/webassets/blank.png';
function usePlaceholder(img) {
  if (img.getAttribute('src') && img.getAttribute('src') !== placeholder) img.src = placeholder;
}
document.addEventListener('error', (event) => {
  if (event.target instanceof HTMLImageElement) usePlaceholder(event.target);
}, true);
for (const img of document.images) {
  if (img.complete && !img.naturalWidth) usePlaceholder(img);
}
