// The websocket that links browsing pages to an open player tab.
import { toast } from './ui.js';
import { enqueue } from './player.js';

const isPlayer = Boolean(document.getElementById('player'));
const identifier = () => (localStorage.identifier ||= String(Date.now()));
const socket = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws`);

function send(messageType, payload = '') {
  if (socket.readyState !== WebSocket.OPEN) return false;
  socket.send(JSON.stringify({ identifier: identifier(), messageType, payload }));
  return true;
}

socket.addEventListener('open', () => (isPlayer ? send('RegisterPlayer') : send('Register', 'Home')));

socket.addEventListener('message', (event) => {
  const message = JSON.parse(event.data);
  if (isPlayer) {
    if (message.messageType === 'Enqueue') enqueue(JSON.parse(message.payload) || []);
  } else if (message.messageType === 'PlayerExists' || message.messageType === 'NoPlayer') {
    document.documentElement.classList.toggle('playerExists', message.messageType === 'PlayerExists');
  }
});

document.addEventListener('click', (event) => {
  const target = event.target.closest('[data-enqueue-item], [data-enqueue-page], [data-enqueue-podcast], [data-enqueue-tag]');
  if (!target) return;
  const { enqueueItem, enqueuePodcast, enqueueTag } = target.dataset;
  let payload;
  if (enqueueItem) payload = { itemIds: [enqueueItem] };
  else if (enqueuePodcast) payload = { podcastId: enqueuePodcast };
  else if (enqueueTag) payload = { tagIds: [enqueueTag] };
  else payload = { itemIds: [...document.querySelectorAll('#results [data-episode]')].map((row) => row.dataset.episode) };
  if (send('Enqueue', JSON.stringify(payload))) toast('Episodes enqueued.', 'success');
});
