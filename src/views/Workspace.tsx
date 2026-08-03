import { Editor } from '@/components/editor';
import { useEditor, useHotkeys } from '@/hooks';

export function Workspace() {
  const { openTab, closeTab, openFile, saveFile } = useEditor();

  useHotkeys('Mod-w', async () => await closeTab());
  useHotkeys('Mod-t', async () => await openTab());
  useHotkeys('Mod-o', async () => await openFile());
  useHotkeys('Mod-s', async () => await saveFile());

  return <Editor />;
}
