import { listen } from '@tauri-apps/api/event';
import { exit } from '@tauri-apps/plugin-process';
import { render } from 'preact';

import App from './App';

import { flushBuffers, restoreBuffers, useEditor } from '@/hooks';

const parent = document.getElementById('app');

if (!parent) {
  throw new Error('Parent element "#app" is not found');
}
await listen('app-exit-requested', async () => {
  await flushBuffers();
  await exit(0);
});
await listen('window-close-requested', async () => {
  await useEditor().closeWindow();
});
await restoreBuffers();
render(<App />, parent);
