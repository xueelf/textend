import './index.css';

import { Pane } from './pane';
import { StatusBar } from './status-bar';
import { TabBar } from './tab-bar';

function handleMouseDown(event: MouseEvent) {
  event.preventDefault();
}

export function Editor() {
  return (
    <div class="editor" onMouseDown={handleMouseDown}>
      <TabBar />
      <Pane />
      <StatusBar />
    </div>
  );
}
