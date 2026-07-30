import { describe, expect, test } from 'bun:test';

import { history, redo, undo } from '@codemirror/commands';
import { type Transaction, EditorState } from '@codemirror/state';

import { lineEndings } from '@/extensions/line-endings';

// 创建只包含换行扩展和 history 的测试状态。
function createState(data: string) {
  const parsed = lineEndings.parse(data);

  return EditorState.create({
    doc: parsed.doc,
    extensions: [lineEndings, parsed.extension, history()],
  });
}

describe('lineEndings', () => {
  test('round-trips every supported line ending', () => {
    const samples = [
      '',
      'plain text',
      'one\ntwo\n',
      'one\r\ntwo\r\n',
      'one\rtwo\r',
      'one\r\ntwo\nthree\rfour',
    ];

    for (const data of samples) {
      expect(lineEndings.serialize(createState(data))).toBe(data);
    }
  });

  test('reports uniform and mixed documents', () => {
    expect(lineEndings.getStatus(createState('plain text'))).toBe('LF');
    expect(lineEndings.getStatus(createState('one\r\ntwo'))).toBe('CRLF');
    expect(lineEndings.getStatus(createState('one\rtwo'))).toBe('CR');
    expect(lineEndings.getStatus(createState('one\r\ntwo\nthree'))).toBe(
      'Mixed',
    );
  });

  test('inherits the current line ending for inserted text', () => {
    const state = createState('one\r\ntwo\nthree\rfour');
    const changes = [1, 2, 3].map(lineNumber => ({
      from: state.doc.line(lineNumber).to,
      insert: '\n',
    }));
    const changed = state.update({ changes }).state;

    expect(lineEndings.serialize(changed)).toBe(
      'one\r\n\r\ntwo\n\nthree\r\rfour',
    );

    const finalLine = createState('one\r\ntwo');
    const appended = finalLine.update({
      changes: {
        from: finalLine.doc.length,
        insert: '\nalpha\nbeta',
      },
    }).state;

    expect(lineEndings.serialize(appended)).toBe('one\r\ntwo\r\nalpha\r\nbeta');

    const pastedState = createState('one\ntwo');
    const pasted = pastedState.update({
      changes: {
        from: pastedState.doc.line(1).to,
        insert: '\r\nalpha\rbeta',
      },
    }).state;

    expect(lineEndings.serialize(pasted)).toBe('one\nalpha\nbeta\ntwo');
  });

  test('restores deleted mixed line endings through undo and redo', () => {
    let state = createState('one\r\ntwo\nthree\rfour');
    const position = state.doc.line(2).to;

    state = state.update({
      changes: { from: position, to: position + 1 },
      userEvent: 'delete',
    }).state;

    expect(lineEndings.serialize(state)).toBe('one\r\ntwothree\rfour');

    const target = {
      get state() {
        return state;
      },
      dispatch(transaction: Transaction) {
        state = transaction.state;
      },
    };

    expect(undo(target)).toBe(true);
    expect(lineEndings.serialize(state)).toBe('one\r\ntwo\nthree\rfour');
    expect(redo(target)).toBe(true);
    expect(lineEndings.serialize(state)).toBe('one\r\ntwothree\rfour');
  });

  test('keeps the document fallback across session restoration', () => {
    const state = createState('one\r\ntwo');
    const changed = state.update({
      changes: {
        from: state.doc.line(1).to,
        to: state.doc.line(1).to + 1,
      },
    }).state;
    const parsed = lineEndings.parse(
      lineEndings.serialize(changed),
      lineEndings.getFallback(changed),
    );
    const restored = EditorState.create({
      doc: parsed.doc,
      extensions: [lineEndings, parsed.extension],
    });
    const appended = restored.update({
      changes: { from: restored.doc.length, insert: '\n' },
    }).state;

    expect(lineEndings.serialize(appended)).toBe('onetwo\r\n');
  });
});
