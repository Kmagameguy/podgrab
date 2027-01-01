// Three small podcast fixtures: one has hostile markup, one never finishes
// downloading because its media URLs are broken.
import { readFileSync } from 'node:fs';
import http from 'node:http';

const base = 'http://127.0.0.1:9100';
const artwork = readFileSync(new URL('../../webassets/blank.png', import.meta.url));

// 40 seconds of silence.
const audio = Buffer.alloc(44 + 8000 * 40, 0x80);
audio.write('RIFF', 0);
audio.writeUInt32LE(audio.length - 8, 4);
audio.write('WAVEfmt ', 8);
[[16, 16, 4], [20, 1, 2], [22, 1, 2], [24, 8000, 4], [28, 8000, 4], [32, 1, 2], [34, 8, 2]]
  .forEach(([offset, value, size]) => audio.writeUIntLE(value, offset, size));
audio.write('data', 36);
audio.writeUInt32LE(audio.length - 44, 40);

const escape = (text) => text.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');

function feed(slug, title, episodes, hostile, broken) {
  let items = '';
  for (let n = episodes; n >= 1; n--) {
    const bad = hostile && n === episodes;
    const name = `${slug === 'daily' ? 'Part' : 'Chapter'} ${n}${bad ? ' <img src=x onerror="window.pwned=1">' : ''}`;
    const summary = bad
      ? '<<x>img src=x onerror="window.pwned=2">' // gets through the server's tag stripper
      : `Summary for episode ${n}. ${n === 6 ? 'Lorem ipsum dolor sit amet. '.repeat(20) : ''}`;
    const media = broken ? `/broken/${slug}-${n}.mp3` : `/media/${slug}-${n}.mp3`;
    items += `<item><title>${escape(name)}</title><guid>${slug}-${n}</guid>
      <pubDate>${new Date(Date.UTC(2026, 11, n, 10)).toUTCString()}</pubDate>
      <itunes:duration>${600 + n * 65}</itunes:duration><description><![CDATA[${summary}]]></description>
      <enclosure url="${base}${media}" type="audio/mpeg" length="1"/></item>`;
  }
  return `<?xml version="1.0"?><rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"><channel>
    <title>${title}</title><description>About ${title}.</description><itunes:author>Test Author</itunes:author>
    <image><url>${base}/art.png</url></image>${items}</channel></rss>`;
}

const routes = {
  '/daily.xml':  ['application/xml', feed('daily', 'The Daily Fixture', 7, true, false)],
  '/second.xml': ['application/xml', feed('second', 'A Second Show', 3, false, false)],
  '/broken.xml': ['application/xml', feed('broken', 'The Broken Fixture', 3, false, true)],
  '/art.png':    ['image/png', artwork],
  '/elsewhere':  ['text/html', '<!doctype html><title>Some other site</title><body></body>'],
};

http
  .createServer((request, response) => {
    const found = request.url.startsWith('/media/') ? ['audio/wav', audio] : routes[request.url];
    if (!found) return response.writeHead(404).end();
    response.writeHead(200, { 'Content-Type': found[0] }).end(found[1]);
  })
  .listen(9100, '127.0.0.1');
