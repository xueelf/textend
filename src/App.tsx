import { HotkeysProvider } from '@/components/HotkeysProvider';
import { Editor } from '@/views/Editor';
import { StatusBar } from '@/views/StatusBar';

import './App.css';

function App() {
  return (
    <HotkeysProvider>
      <main>
        <Editor />
      </main>
      <footer>
        <StatusBar />
      </footer>
    </HotkeysProvider>
  );
}

export default App;
