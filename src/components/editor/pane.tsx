import { useEffect, useRef } from 'preact/hooks';

import { useEditor } from '@/hooks';

export function Pane() {
  const { init, destroy, focus } = useEditor();
  const paneRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!paneRef.current) {
      return;
    }
    init(paneRef.current);
    focus();

    return () => {
      destroy();
    };
  }, []);

  return <div class="pane" ref={paneRef} />;
}
