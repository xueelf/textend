import { useComputed } from '@preact/signals';

import { useEditor } from '@/hooks';

export function StatusBar() {
  const { status } = useEditor();
  const cursorPosition = useComputed(
    () => `Ln ${status.value.line}, Col ${status.value.column}`,
  );

  return (
    <div class="status-bar">
      {status.value.path && (
        <span class="status-bar__path">{status.value.path}</span>
      )}
      <span class="status-bar__spacer" />
      <span class="status-bar__item">{cursorPosition}</span>
      <span class="status-bar__item">{status.value.lineEnding}</span>
      <span class="status-bar__item">{status.value.encoding}</span>
    </div>
  );
}
