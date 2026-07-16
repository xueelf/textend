import { useEffect } from 'preact/hooks';

import { Editor } from '@/components/editor';
import { restoreBuffers, saveAllBuffers, useEditor, useHotkeys } from '@/hooks';

export function Workspace() {
  const { openTab, closeTab, openFile, saveFile } = useEditor();

  useHotkeys('Mod-w', () => closeTab());
  useHotkeys('Mod-t', () => openTab());
  useHotkeys('Mod-o', async () => await openFile());
  useHotkeys('Mod-s', async () => await saveFile());

  useEffect(() => {
    restoreBuffers();
    window.addEventListener('beforeunload', saveAllBuffers);
    return () => window.removeEventListener('beforeunload', saveAllBuffers);
  }, []);

  return <Editor />;
}
