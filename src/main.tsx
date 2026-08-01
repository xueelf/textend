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
  try {
    await flushBuffers();
    await exit(0);
  } catch (error) {
    console.error('Failed to save session before exit', error);
  }
});
await listen('window-close-requested', async () => {
  try {
    await useEditor().closeWindow();
  } catch (error) {
    console.error('Failed to close window', error);
  }
});
await restoreBuffers();
render(<App />, parent);
