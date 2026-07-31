import { render } from 'preact';

import App from './App';

import { restoreBuffers } from '@/hooks';

const parent = document.getElementById('app');

if (!parent) {
  throw new Error('Parent element "#app" is not found');
}
await restoreBuffers();
render(<App />, parent);
