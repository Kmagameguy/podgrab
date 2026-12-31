import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { defineConfig } from '@playwright/test';

const scratch = mkdtempSync(path.join(tmpdir(), 'podgrab-e2e-'));

export default defineConfig({
  testDir: 'tests',
  workers: 1,
  use: {
    baseURL: 'http://127.0.0.1:9200',
    launchOptions: { args: ['--autoplay-policy=no-user-gesture-required'] },
  },
  webServer: [
    { command: 'node tests/feed-server.js', port: 9100 },
    {
      command: 'go run .',
      cwd: '..',
      port: 9200,
      timeout: 240_000,
      env: { CONFIG: scratch, DATA: scratch, PORT: '9200' },
    },
  ],
});
