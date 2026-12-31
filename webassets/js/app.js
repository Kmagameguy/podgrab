import htmx from '../vendor/htmx.esm.min.js';
import { toast } from './ui.js';
import './home.js';
import './tags.js';
import './episodes.js';
import './add.js';
import './settings.js';
import './player.js';
import './live.js';

htmx.config.history = 'reload';
htmx.config.noSwap = [204, 304, '4xx', '5xx'];

document.addEventListener('htmx:response:error', () => toast('Request failed.', 'error'));
document.addEventListener('htmx:error', () => toast('Request failed.', 'error'));
