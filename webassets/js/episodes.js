// The episode filter form. htmx fetches and this submits/remembers choices for the next visit to /episodes.
import { $, onPage, visit } from './ui.js';

onPage('#filters', (form) => {
  const panel    = $('#filterPanel');
  const remember = form.getAttribute('action') === '/episodes';
  const saved    = localStorage.getItem('episodesQuery');
  if (remember && !location.search && saved) {
    visit(`/episodes?${saved}`, { replace: 'true' });
  }

  panel.open = localStorage.getItem('showFilters') === 'true';
  panel.addEventListener('toggle', () => localStorage.setItem('showFilters', panel.open));

  let timer;
  form.addEventListener('input', (event) => {
    if (event.target.type !== 'search') return;
    clearTimeout(timer);
    timer = setTimeout(() => form.requestSubmit(), 600);
  });
  form.addEventListener('change', (event) => {
    if (event.target.type !== 'search') form.requestSubmit();
    for (const group of form.querySelectorAll('.checklist')) {
      const count = group.querySelectorAll(':checked').length;
      $('.count', group).textContent = count ? `(${count})` : '';
    }
  });
  form.addEventListener('submit', () => {
    clearTimeout(timer);
    if (remember) {
      localStorage.setItem('episodesQuery', new URLSearchParams(new FormData(form)).toString());
    }
  });
  $('#resetFilters').addEventListener('click', () => localStorage.removeItem('episodesQuery'));
});

document.addEventListener('change', (event) => {
  if (event.target.matches('[data-page-select]')) visit(event.target.value, { push: 'true' });
});
