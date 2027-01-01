import htmx from '../vendor/htmx.esm.min.js';
import { toast } from './ui.js';
import './home.js';
import './tags.js';
import './episodes.js';
import './add.js';
import './settings.js';
import './player.js';

htmx.config.noSwap = [204, 304, '4xx', '5xx'];

document.addEventListener('htmx:response:error', () => toast('Request failed.', 'error'));
document.addEventListener('htmx:error', () => toast('Request failed.', 'error'));

document.addEventListener('htmx:before:swap', (event) => {
  if (!event.detail.ctx.request.headers['HX-Boosted']) return;
  document.documentElement.classList.remove('menu-open');
  window.scrollTo(0, 0);
});
