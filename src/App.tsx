import { HotkeysProvider } from '@/components/hotkeys-provider';
import { Workspace } from '@/views/Workspace';

import './App.css';

function App() {
  return (
    <HotkeysProvider>
      <Workspace />
    </HotkeysProvider>
  );
}

export default App;
