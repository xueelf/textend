import { Editor } from '@/components/editor';
import { useEditor, useHotkeys } from '@/hooks';

export function Workspace() {
  const { openTab, closeTab, openFile, saveFile } = useEditor();

  useHotkeys('Mod-w', () => closeTab());
  useHotkeys('Mod-t', () => openTab());
  useHotkeys('Mod-o', () => openFile());
  useHotkeys('Mod-s', () => saveFile());

  return <Editor />;
}
