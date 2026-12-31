// The tag editor dialog on the podcast list.
import htmx from '../vendor/htmx.esm.min.js';
import { $, api, toast } from './ui.js';

const dialog = $('#tagDialog');
if (dialog) {
  let podcast = '';
  let changed = false;
  const load = () => htmx.ajax('GET', `/ui/podcasts/${podcast}/tags`, { target: '#tagEditor', swap: 'innerHTML' });

  document.addEventListener('click', async (event) => {
    const button = event.target.closest('[data-edit-tags]');
    if (!button) return;
    podcast = button.dataset.editTags;
    await load();
    dialog.showModal();
  });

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

  // Reload so the cards and the tag filter show the new tags.
  dialog.addEventListener('close', () => changed && location.reload());
}
