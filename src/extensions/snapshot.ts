import { type Extension } from '@codemirror/state';
import { type ViewUpdate } from '@codemirror/view';
import { EditorView } from 'codemirror';

/**
 * 监听 EditorView 事务。
 *
 * @param onUpdate - 事务完成后的回调
 * @returns CodeMirror 扩展
 */
export function snapshot(onUpdate: (update: ViewUpdate) => void): Extension {
  return EditorView.updateListener.of(update => {
    if (update.transactions.length === 0) {
      return;
    }
    onUpdate(update);
  });
}
