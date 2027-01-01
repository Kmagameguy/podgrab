import { expect, test as base } from '@playwright/test';

const test = base.extend({
  problems: [
    async ({ context }, use) => {
      const problems = [];
      context.on('weberror', (error) => problems.push(error.error().message));
      context.on('console', (message) => {
        if (/Content Security Policy|Uncaught/.test(message.text())) problems.push(message.text());
      });
      context.on('response', (response) => {
        if (response.url().includes('/webassets/') && response.status() >= 400) problems.push(`${response.status()} ${response.url()}`);
      });
      await use(problems);
      expect(problems).toEqual([]);
    },
    { auto: true },
  ],
});

const episodes = async (request, query = 'count=100') =>
  (await (await request.get(`/podcastitems?${query}`)).json()).podcastItems;
const episode = async (request, title) => (await episodes(request)).find((item) => item.Title === title);
const card = (page, name) => page.locator(`.podcast[data-name="${name}"]`);
const row = (page, title) => page.locator('[data-episode]').filter({ has: page.getByRole('heading', { name: title }) });

test.beforeAll(async ({ request }) => {
  const downloaded = async () => (await episodes(request)).filter((e) => e.DownloadPath).length;
  for (const [name, total] of [['daily', 5], ['second', 8]]) {
    await request.post('/podcasts', { data: { url: `http://127.0.0.1:9100/${name}.xml` } });
    await expect.poll(downloaded, { timeout: 30_000 }).toBe(total);
    await new Promise((resolve) => setTimeout(resolve, 1000)); // wait for the job to release its lock
  }
});

test('every page loads', async ({ page }) => {
  await page.goto('/');
  for (const [href, title] of [
    ['/episodes', 'Episodes'],
    ['/downloads', 'Downloads'],
    ['/add', 'Add Podcast'],
    ['/player', 'Playing Latest Episodes'],
    ['/allTags', 'Tags'],
    ['/settings', 'Update your preferences'],
    ['/', 'Podgrab'],
  ]) {
    await page.click(`nav a[href="${href}"]`);
    await expect(page.locator('#pageTitle')).toContainText(title);
  }
});

test('feed markup is shown as text and prevents script injection', async ({ page }) => {
  for (const path of ['/', '/episodes', '/player']) {
    await page.goto(path);
    await page.waitForTimeout(300);
    expect(await page.evaluate(() => window.pwned)).toBeUndefined();
  }
  await expect(page.locator('#songName')).toHaveText('Part 7 <img src=x onerror="window.pwned=1">');
  expect(await page.locator('img[src="x"]').count()).toBe(0);
});

test('home: sorting, pausing and tagging', async ({ page }) => {
  await page.goto('/');
  const names = () => page.locator('.podcast:visible h3').allTextContents();
  await page.selectOption('#sort', 'name-asc'); // leading "The" and "A" are ignored
  expect(await names()).toEqual(['The Daily Fixture', 'A Second Show']);
  await page.selectOption('#sort', 'name-desc');
  await page.reload();
  expect(await names()).toEqual(['A Second Show', 'The Daily Fixture']);

  const second = card(page, 'A Second Show');
  await second.getByTitle('Click to pause').click();
  await expect(second).toHaveClass(/paused/);
  await page.reload();
  await second.getByTitle('Click to resume').click();
  await expect(second).not.toHaveClass(/paused/);

  await second.getByTitle('Edit tags').click();
  await page.getByPlaceholder('Create New Tag').fill('News');
  await page.locator('#tagEditor').getByRole('button', { name: 'Add', exact: true }).click();
  await expect(page.locator('#tagEditor .pill.remove')).toHaveText('News');
  await page.locator('#tagDialog [data-close]').click();
  await expect(second.getByTitle('Edit tags')).toHaveText('News');
  await page.selectOption('#tagFilter', { label: 'News (1)' });
  expect(await names()).toEqual(['A Second Show']);
  await page.selectOption('#tagFilter', '');
});

test('episodes: filters update the list and are remembered', async ({ page }) => {
  await page.goto('/episodes');
  await page.getByText('Filters').click();
  await page.getByRole('searchbox', { name: 'Search' }).fill('chapter');
  await expect(page.locator('[data-episode]')).toHaveCount(3);
  await expect(page.locator('#pageTitle')).toHaveText('Episodes (3)');
  await expect(page).toHaveURL(/q=chapter/);

  await page.goto('/episodes');
  await expect(page).toHaveURL(/q=chapter/);
  await expect(page.locator('[data-episode]')).toHaveCount(3);
  await page.getByTitle('Reset Filters').click();
  await expect(page.locator('#pageTitle')).toHaveText('Episodes (10)');
});

test('episodes: actions update the row', async ({ page }) => {
  await page.goto('/episodes');
  const part = row(page, 'Part 5');
  await part.getByTitle('Mark as listened').click();
  await expect(part.getByTitle('Played', { exact: true })).toBeVisible();
  await part.getByTitle('Mark as not listened').click();
  await expect(part.getByTitle('Played', { exact: true })).toHaveCount(0);
  await part.getByTitle('Bookmark Episode').click();
  await part.getByTitle('Remove Bookmark').click();
  await expect(part.getByTitle('Bookmark Episode')).toBeVisible();
  await part.getByTitle('Delete Podcast Episode File').click();
  await part.getByTitle('Download to server').click();
  await expect(page.getByRole('status')).toContainText('download enqueued');

  const long = row(page, 'Part 6');
  await long.getByRole('button', { name: 'show more' }).click();
  await expect(long.locator('.summary')).not.toHaveClass(/clamp/);

  await long.getByTitle('Play Episode').click();
  await expect(page.locator('#barTitle')).toHaveText('Part 6');
});

test('one podcast: the same list, ten per page', async ({ page }) => {
  await page.goto('/');
  await card(page, 'The Daily Fixture').locator('.title').click();
  await expect(page.locator('[data-episode]')).toHaveCount(7);
  await page.goto(`${page.url()}?count=3`);
  await page.getByRole('link', { name: 'Next' }).click();
  await expect(row(page, 'Part 4')).toBeVisible();
  await expect(page.locator('[data-episode]')).toHaveCount(3);
});

test('player: resumes, marks played and shuffles', async ({ page, request }) => {
  const item = await episode(request, 'Part 3');
  const player = page;
  await player.goto(`/player?itemIds=${item.ID}`);
  const audio = player.locator('#audio');
  await expect.poll(() => audio.evaluate((a) => a.readyState)).toBeGreaterThan(0);
  await audio.evaluate((a) => { a.currentTime = 29; return a.play(); });
  await expect.poll(async () => (await episode(request, 'Part 3')).IsPlayed, { timeout: 15_000 }).toBe(true);
  await player.reload();
  await expect.poll(() => audio.evaluate((a) => a.currentTime)).toBeGreaterThanOrEqual(30);

  await player.locator('#speed').click();
  await expect(player.locator('#speed')).toHaveText('1.1X');
  expect(await audio.evaluate((a) => a.playbackRate)).toBe(1.1);

  await page.locator('.navbar').getByRole('link', { name: 'Episodes' }).click();
  await row(page, 'Part 4').getByTitle('Add Episode to existing player playlist').click();
  await expect(page.getByRole('status')).toContainText('Episodes enqueued.');
  await page.locator('.navbar').getByRole('link', { name: 'Player' }).click();
  await expect(player.locator('#queue li')).toHaveCount(2);
  await player.locator('#next').click();
  await expect(player.locator('#songName')).toHaveText('Part 4');

  // Shuffle plays everything once.
  const end = () => audio.evaluate((a) => a.dispatchEvent(new Event('ended')));
  await player.locator('#shuffle').click();
  await end();
  await expect(player.locator('#songName')).toHaveText('Part 3');
  await end();
  await expect(player.locator('#songName')).toHaveText('Part 3');
});

test('the footer player keeps playing while you move around', async ({ page, request }) => {
  const first = await episode(request, 'Part 3');
  await page.goto(`/player?itemIds=${first.ID}`);
  const audio = page.locator('#audio');
  await audio.evaluate((a) => { a.mark = true; a.loop = true; return a.play(); });
  const playing = () => expect.poll(() => audio.evaluate((a) => a.mark === true && !a.paused)).toBe(true);
  const nav = async (name) => {
    await page.locator('.navbar').getByRole('link', { name, exact: true }).click();
    await playing();
  };
  let saves = 0;
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().endsWith('/settings')) saves++; });

  await nav('Home');
  await page.selectOption('#sort', 'name-desc'); // page scripts run again after a swap
  expect(await page.locator('.podcast h3').first().textContent()).toBe('A Second Show');

  await page.evaluate(() => localStorage.setItem('episodesQuery', 'q=chapter'));
  await nav('Episodes');
  await expect(page).toHaveURL(/q=chapter/);
  await expect(page.locator('[data-episode]')).toHaveCount(3);
  await page.getByText('Filters').click();
  await page.getByTitle('Reset Filters').click();
  await expect(page.locator('#pageTitle')).toHaveText('Episodes (10)');
  await page.getByTitle('Play items in this page').click();
  await expect(page.locator('#barTitle')).not.toHaveText('Part 3');
  await audio.evaluate((a) => { a.loop = true; });
  await playing();

  await nav('Settings');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByRole('status')).toContainText('Settings saved');
  expect(saves).toBe(1);

  await page.goBack();
  await expect(page.locator('#pageTitle')).toHaveText('Episodes (10)');
  await playing();
  await page.goForward();
  await expect(page.locator('#settings')).toBeVisible();
  await playing();

  await nav('Player');
  await expect(page.locator('#queue li')).toHaveCount(10);

  await page.setViewportSize({ width: 390, height: 800 });
  await page.locator('#burger').click();
  await page.locator('.drawer').getByRole('link', { name: 'Tags' }).click();
  await expect(page.locator('#pageTitle')).toHaveText('Tags');
  await expect(page.locator('html')).not.toHaveClass(/menu-open/);
  await playing();
  await page.screenshot({ path: '/tmp/phone.png' });
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.screenshot({ path: '/tmp/desktop.png' });
});

test('settings are saved', async ({ page }) => {
  await page.goto('/settings');
  await page.getByLabel('Use Dark Mode').check();
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(page.getByLabel('Use Dark Mode')).toBeChecked();
  await page.getByLabel('Use Dark Mode').uncheck();
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
});

test('add: errors are shown to the user and OPML uploads', async ({ page }) => {
  await page.goto('/add');
  await page.getByPlaceholder('Enter Podcast RSS feed').fill('http://127.0.0.1:9100/daily.xml');
  await page.getByRole('button', { name: 'Add Podcast' }).click();
  await expect(page.getByRole('status')).toContainText(/exists/i);

  const opml = '<opml version="2.0"><body><outline text="x" xmlUrl="http://127.0.0.1:9100/second.xml"/></body></opml>';
  await page.locator('#addByOpml input[type="file"]').setInputFiles({ name: 'a.opml', mimeType: 'text/xml', buffer: Buffer.from(opml) });
  await page.getByRole('button', { name: 'Upload' }).click();
  await expect(page.getByRole('status')).toContainText('File uploaded successfully.');
});

test('cross-origin requests do nothing', async ({ page }) => {
  await page.goto('http://127.0.0.1:9100/elsewhere');
  const response = page.waitForResponse('http://127.0.0.1:9200/settings');
  await page.evaluate(() => {
    const form = Object.assign(document.createElement('form'), { method: 'post', action: 'http://127.0.0.1:9200/settings' });
    form.append(Object.assign(document.createElement('input'), { name: 'userAgent', value: 'attacker' }));
    document.body.append(form);
    form.submit();
  });
  expect((await response).status()).toBe(403);
  await page.waitForURL('http://127.0.0.1:9200/settings'); // let the form's navigation finish
  await page.goto('/settings');
  await expect(page.locator('input[name="userAgent"]')).not.toHaveValue('attacker');
});

test('deleting a tag and a podcast', async ({ page }) => {
  page.on('dialog', (dialog) => dialog.accept());
  await page.goto('/allTags');
  await page.getByTitle('Delete Tag').click();
  await expect(page.locator('.tag-row')).toHaveCount(0);

  await page.goto('/');
  const second = card(page, 'A Second Show');
  await second.getByTitle('Delete Podcast and episode files').click();
  await second.getByRole('button', { name: 'Delete Files and Podcast' }).click();
  await expect(page.locator('.podcast')).toHaveCount(1);

  const last = card(page, 'The Daily Fixture');
  await last.getByTitle('Delete Podcast and episode files').click();
  await last.getByRole('button', { name: 'Delete Files and Podcast' }).click();
  await expect(page.getByRole('heading', { name: 'Welcome' })).toBeVisible();
});

test('a stuck download can be dismissed from the downloads page', async ({ page, request }) => {
  // The broken fixture's URLs are broken so its episodes stay in the download/pending queue.
  await request.post('/podcasts', { data: { url: 'http://127.0.0.1:9100/broken.xml' } });
  await expect
    .poll(async () => (await episodes(request, 'q=broken-')).length, { timeout: 30_000 })
    .toBe(3);

  await page.goto('/downloads');
  const row1 = row(page, 'Chapter 1 // The Broken Fixture');
  await expect(row1).toContainText('size unknown');
  await row1.locator('button[data-post$="/dismiss"]').click();
  await expect(page.locator('.toast')).toContainText('Episode dismissed.');
  await expect(row1).toHaveCount(0);
  // The count re-renders right away instead of waiting for the 20s poll.
  await expect(page.locator('#downloadQueue p').first()).toContainText('2 pending');
  await expect(row(page, 'Chapter 2 // The Broken Fixture')).toBeVisible();
  await row(page, 'Chapter 2 // The Broken Fixture').locator('button[data-post$="/dismiss"]').click();
  await row(page, 'Chapter 3 // The Broken Fixture').locator('button[data-post$="/dismiss"]').click();
  await expect(page.locator('#downloadQueue p').first()).toContainText('queue is empty');

  // Dismissed episodes are still shown in the library.
  await page.reload();
  await expect(row1).toHaveCount(0);
  await page.goto('/episodes?q=broken-1');
  await expect(page.locator('#pageTitle')).toContainText('Episodes (1)');
});
