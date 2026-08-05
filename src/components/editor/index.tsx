import './index.css';

import { Pane } from './pane';
import { StatusBar } from './status-bar';
import { TabBar } from './tab-bar';

export function Editor() {
  return (
    <div class="editor">
      <TabBar />
      <Pane />
      <StatusBar />
    </div>
  );
}
