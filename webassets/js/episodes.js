// The episode filter form. htmx fetches and this submits/remembers choices for the next visit to /episodes.
import { $ } from './ui.js';

const form = $('#filters');
if (form) {
  const panel = $('#filterPanel');
  const saved = localStorage.getItem('episodesQuery');
  if (location.pathname === '/episodes' && !location.search && saved) {
    location.replace(`/episodes?${saved}`);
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
    if (location.pathname === '/episodes') {
      localStorage.setItem('episodesQuery', new URLSearchParams(new FormData(form)).toString());
    }
  });
  $('#resetFilters').addEventListener('click', () => localStorage.removeItem('episodesQuery'));

  document.addEventListener('change', (event) => {
    if (!event.target.matches('[data-page-select]')) return;
    location.assign(event.target.value);
  });
}
