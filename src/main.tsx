import { render } from 'preact';

import App from './App';

const parent = document.getElementById('app');

if (!parent) {
  throw new Error('Parent element "#app" is not found');
}
render(<App />, parent);
