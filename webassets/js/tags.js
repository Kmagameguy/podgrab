// The tag editor dialog on the podcast list.
import htmx from '../vendor/htmx.esm.min.js';
import { $, api, onPage, toast, visit } from './ui.js';

let podcast = '';
let changed = false;
const load = () => htmx.ajax('GET', `/ui/podcasts/${podcast}/tags`, { target: '#tagEditor', swap: 'innerHTML' });

document.addEventListener('click', async (event) => {
  const button = event.target.closest('[data-edit-tags]');
  if (!button) return;
  podcast = button.dataset.editTags;
  await load();
  $('#tagDialog').showModal();
});

onPage('#tagDialog', (dialog) => {
  changed = false;

  dialog.addEventListener('action:done', () => {
    changed = true;
    load();
  });

  dialog.addEventListener('submit', async (event) => {
    if (!event.target.matches('[data-new-tag]')) return;
    event.preventDefault();
    try {
      const tag = await api('POST', '/tags', { label: new FormData(event.target).get('label') });
      await api('POST', `/podcasts/${podcast}/tags/${tag.ID}`);
      changed = true;
      await load();
    } catch (error) {
      toast(error.message, 'error');
    }
  });

  dialog.addEventListener('close', () => changed && visit('/'));
});
