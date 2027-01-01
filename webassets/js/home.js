// Sort, tag filter, and layout for the podcast list. Choices persist in localStorage.
import { $, onPage, visit } from './ui.js';

onPage('#podcasts', (list) => {
  const sort      = $('#sort');
  const tag       = $('#tagFilter'); // absent until a tag exists
  const layout    = $('#layout');
  const noResults = $('#noResults');
  const collator  = new Intl.Collator(undefined, { sensitivity: 'base', numeric: true });
  const sortName  = (card) => card.dataset.name.replace(/^(the|a|an)\s+/i, '');
  const compare = {
    name: (a, b) => collator.compare(sortName(a), sortName(b)),
    dateAdded: (a, b) => a.dataset.added - b.dataset.added,
    lastEpisode: (a, b) => a.dataset.latest - b.dataset.latest,
    episodesCount: (a, b) => a.dataset.count - b.dataset.count,
  };

  const apply = () => {
    const [key, direction] = sort.value.split('-');
    const cards = [...list.querySelectorAll('.podcast')];
    cards.sort((a, b) => (direction === 'desc' ? -1 : 1) * compare[key](a, b));
    for (const card of cards) {
      card.hidden = Boolean(tag?.value) && !card.dataset.tags.split(' ').includes(tag.value);
      list.append(card);
    }
    list.className = layout.value;
    noResults.hidden = !cards.length || cards.some((card) => !card.hidden);
  };

  for (const [select, key] of [[sort, 'sortOrder'], [tag, 'filterTag'], [layout, 'layout']]) {
    if (!select) continue;
    const saved = localStorage.getItem(key);
    if ([...select.options].some((option) => option.value === saved)) select.value = saved;
    select.addEventListener('change', () => {
      localStorage.setItem(key, select.value);
      apply();
    });
  }
  apply();
  // A card may have just been removed. Reload to see if we need to show the welcome text.
  list.addEventListener('action:done', () => setTimeout(() => (list.querySelector('.podcast') ? apply() : visit('/'))));
});
