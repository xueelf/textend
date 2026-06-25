import { exit } from '@tauri-apps/plugin-process';
import { render } from 'preact';

import { HotkeysProvider } from '@/components/HotkeysProvider';
import App from './App';

const parent = document.getElementById('app');

if (!parent) {
  await exit(1);
  throw new Error('Parent element "#app" is not found');
}
render(
  <HotkeysProvider>
    <App />
  </HotkeysProvider>,
  parent,
);
