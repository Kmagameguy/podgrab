// Adding podcasts by URL, by OPML upload, or from search results.
import { $, api, onPage, toast } from './ui.js';

onPage('#addPodcast', (page) => {
  const source = $('select[name="searchSource"]', page);
  const saved = localStorage.getItem('searchSource');
  if (!location.search && [...source.options].some((option) => option.value === saved)) source.value = saved;
  source.addEventListener('change', () => localStorage.setItem('searchSource', source.value));

  async function add(button, url) {
    button.disabled = true;
    try {
      await api('POST', '/podcasts', { url });
      toast('Podcast added successfully.', 'success');
      return true;
    } catch (error) {
      toast(error.message, 'error');
      button.disabled = false;
      return false;
    }
  }

  page.addEventListener('click', async (event) => {
    const button = event.target.closest('[data-add]');
    if (button && (await add(button, button.dataset.add))) button.textContent = 'Already Added';
  });

  $('#addByUrl').addEventListener('submit', async (event) => {
    event.preventDefault();
    const form = event.target;
    const button = $('[type="submit"]', form);
    if (await add(button, form.elements.url.value)) {
      form.reset();
      button.disabled = false;
    }
  });

  $('#addByOpml').addEventListener('submit', async (event) => {
    event.preventDefault();
    const form = event.target;
    const button = $('[type="submit"]', form);
    button.disabled = true;
    try {
      await api('POST', '/opml', new FormData(form));
      toast('File uploaded successfully.', 'success');
      form.reset();
    } catch (error) {
      toast(error.message, 'error');
    }
    button.disabled = false;
  });
});
