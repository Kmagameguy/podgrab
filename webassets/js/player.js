// The footer player. It sits outside #content, so it keeps playing while pages change.
import { $, api, onPage, toast } from './ui.js';

const speeds  = [0.75, 1, 1.1, 1.25, 1.5, 1.75, 2, 2.5, 3];
let queue     = [];
const played  = new Set();
let current   = -1;
let shuffle   = false;
const heard   = new Set(); // queue positions loaded since shuffle was switched on
let repeat    = false;
let lastSaved = 0;

const bar   = $('#playerBar');
const audio = $('#audio');

const read = (key, fallback) => localStorage.getItem(key) ?? fallback;
const songTimes = () => JSON.parse(read('songTimes', '{}'));
function saveTime(id, seconds) {
  const times = songTimes();
  if (seconds) times[id] = seconds;
  else delete times[id];
  localStorage.setItem('songTimes', JSON.stringify(times));
}

const clock = (total) => {
  if (!(total > 0)) return '';
  const hours   = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = String(Math.floor(total % 60)).padStart(2, '0');
  return hours ? `${hours}:${String(minutes).padStart(2, '0')}:${seconds}` : `${minutes}:${seconds}`;
};

// The calendar date as published, whatever the listener's time zone.
const day   = (published) => new Date(`${published.slice(0, 10)}T00:00:00`).toDateString();
const plain = (text) => new DOMParser().parseFromString(text || '', 'text/html').body.textContent;
const image = (item) => `/podcastitems/${item.ID}/image`;

// Refresh/synchronize the footer and the player page (when active)
function show() {
  const item = queue[current];
  bar.hidden = !item;
  if (item) {
    $('#barArt').src = image(item);
    $('#barTitle').textContent = item.Title;
    $('#barShow').textContent = item.Podcast.Title;
  }
  if (!$('#queue')) return;

  $('#emptyQueue').hidden = Boolean(item);
  if (!item) return;

  $('#art').src = image(item);
  $('#art').hidden = false;
  $('#songName').textContent = item.Title;
  $('#songShow').textContent = item.Podcast.Title;
  $('#songDate').textContent = day(item.PubDate);
  $('#songSummary').textContent = plain(item.Summary);
  [...$('#queue').children].forEach((row, i) => row.classList.toggle('active', i === current));
}

function addRow(item) {
  const row = $('#queueRow').content.firstElementChild.cloneNode(true);
  $('.song-title', row).textContent = item.Title;
  $('.song-date', row).textContent = day(item.PubDate);
  $('.song-artist', row).textContent = item.Podcast.Title;
  $('.song-duration', row).textContent = clock(item.Duration);
  row.title = item.Title;
  $('#queue').append(row);
}

function load(index, autoplay = true) {
  const item = queue[index];
  if (!item) return;
  current = index;
  heard.add(index);
  lastSaved = 0;
  audio.src = `/podcastitems/${item.ID}/file`;
  audio.defaultPlaybackRate = audio.playbackRate = Number(read('speed', 1));
  show();
  if ('mediaSession' in navigator) {
    navigator.mediaSession.metadata = new MediaMetadata({
      title: item.Title,
      artist: item.Podcast.Title,
      artwork: [{ src: image(item) }],
    });
  }
  if (autoplay) audio.play().catch(() => {}); // the browser may block autoplay
}

function step(direction) {
  if (!queue.length) return;
  let next = (current + direction + queue.length) % queue.length;
  if (shuffle && queue.length > 1) {
    let unheard = [...queue.keys()].filter((i) => !heard.has(i));
    if (!unheard.length) {
      heard.clear();
      unheard = [...queue.keys()].filter((i) => i !== current);
    }
    next = unheard[Math.floor(Math.random() * unheard.length)];
  }
  load(next);
}

function enqueue(items, autoplay = false) {
  const wasEmpty = !queue.length;
  queue.push(...items);
  if ($('#queue')) items.forEach(addRow);
  if (wasEmpty) load(0, autoplay);
}

function play(items) {
  if (!items.length) return;

  queue = [];
  current = -1;
  heard.clear();
  $('#queue')?.replaceChildren();
  enqueue(items, true);
}

audio.volume = Number(read('playerVolume', 50)) / 100;
audio.addEventListener('volumechange', () => localStorage.setItem('playerVolume', Math.round(audio.volume * 100)));

audio.addEventListener('loadedmetadata', () => {
  const saved = songTimes()[queue[current]?.ID];
  if (saved) audio.currentTime = saved;
});

audio.addEventListener('timeupdate', () => {
  const seconds = Math.floor(audio.currentTime);
  if (!seconds || seconds % 10 || seconds === lastSaved) return;
  lastSaved = seconds;
  const { ID } = queue[current];
  const progress = audio.currentTime / audio.duration;
  if (progress > 0.2 && !played.has(ID)) {
    played.add(ID);
    api('POST', `/podcastitems/${ID}/markPlayed`).catch(() => played.delete(ID));
  }
  saveTime(ID, progress > 0.95 ? 0 : seconds);
});

audio.addEventListener('ended', () => {
  saveTime(queue[current].ID, 0);
  const more = shuffle ? heard.size < queue.length : current < queue.length - 1;
  if (repeat || more) step(1);
});

const toggle = (button, value) => {
  button.setAttribute('aria-pressed', value);
  return value;
};

const speed = $('#speed');
const showSpeed = () => (speed.textContent = `${read('speed', 1)}X`);
speed.addEventListener('click', () => {
  const next = speeds[(speeds.indexOf(Number(read('speed', 1))) + 1) % speeds.length];
  localStorage.setItem('speed', next);
  audio.defaultPlaybackRate = audio.playbackRate = next;
  showSpeed();
});
showSpeed();

$('#repeat').addEventListener('click', (e) => (repeat = toggle(e.currentTarget, !repeat)));
$('#shuffle').addEventListener('click', (e) => {
  shuffle = toggle(e.currentTarget, !shuffle);
  heard.clear();
  heard.add(current);
});
$('#prev').addEventListener('click', () => step(-1));
$('#next').addEventListener('click', () => step(1));
if ('mediaSession' in navigator) {
  navigator.mediaSession.setActionHandler('previoustrack', () => step(-1));
  navigator.mediaSession.setActionHandler('nexttrack', () => step(1));
}

onPage('#queue', () => {
  if (queue.length) {
    queue.forEach(addRow);
    $('#pageTitle').textContent = 'Now Playing';
  } else enqueue(JSON.parse($('#playerData').textContent) || []);
  show();
});

const pageQuery = () =>
  new URLSearchParams([...document.querySelectorAll('#results [data-episode]')].map((row) => ['itemIds', row.dataset.episode]));

document.addEventListener('click', async (event) => {
  const song = event.target.closest('#queue .song');
  if (song) {
    const index = [...$('#queue').children].indexOf(song.parentElement);
    if (index !== current) {
      load(index);
    } else if (audio.paused) {
      audio.play();
    } else {
      audio.pause();
    }

    return;
  }

  const target = event.target.closest('[data-play], [data-play-page], [data-enqueue-item], [data-enqueue-page], [data-enqueue-podcast], [data-enqueue-tag]');
  if (!target) return;
  const data = target.dataset;
  let query = data.play;
  if ('playPage' in data || 'enqueuePage' in data) {
    query = pageQuery();
  } else if (data.enqueueItem) {
    query = new URLSearchParams({ itemIds: data.enqueueItem });
  } else if (data.enqueuePodcast) {
    query = new URLSearchParams({ podcastId: data.enqueuePodcast });
  } else if (data.enqueueTag) {
    query = new URLSearchParams({ tagIds: data.enqueueTag });
  }

  try {
    const items = (await api('GET', `/ui/queue?${query}`)) || [];
    if ('play' in data || 'playPage' in data) {
      play(items);
    } else if (items.length) {
      enqueue(items);
      toast('Episodes enqueued.', 'success');
    }
  } catch (error) {
    toast(error.message, 'error');
  }
});
