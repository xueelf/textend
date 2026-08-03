import { EditorSelection } from '@codemirror/state';
import { type EditorView } from 'codemirror';

/**
 * 选中 EditorView 中的指定行。
 *
 * @param view - EditorView
 * @param lineNumber - 行号（从 1 开始）
 */
export function setLineSelection(view: EditorView, lineNumber: number) {
  const line = view.state.doc.line(lineNumber);
  const to = lineNumber < view.state.doc.lines ? line.to + 1 : line.to;

  view.dispatch({
    selection: EditorSelection.range(line.from, to),
  });
}
