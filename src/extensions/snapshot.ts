import { type Extension } from '@codemirror/state';
import { EditorView } from 'codemirror';

interface SnapshotConfig {
  onUpdate?: (view: EditorView, docChanged: boolean) => void;
}

/**
 * 编辑器状态变更监听器扩展。每次 EditorView 事务完成时触发 onUpdate 回调。
 *
 * @param config - 配置项
 * @returns CodeMirror 扩展
 */
export function snapshot(config: SnapshotConfig = {}): Extension {
  return EditorView.updateListener.of(update => {
    if (update.transactions.length === 0) {
      return;
    }
    config.onUpdate?.(update.view, update.docChanged);
  });
}
