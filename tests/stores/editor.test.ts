import { beforeEach, describe, expect, test } from 'bun:test';

import { EditorState } from '@codemirror/state';
import { signal } from '@preact/signals';

import {
  type Buffer,
  addBuffer,
  buffers,
  removeBuffer,
  tabs,
  updateBuffer,
} from '@/stores/editor';

beforeEach(() => {
  for (const buffer of buffers.peek()) {
    removeBuffer(buffer.id);
  }
});

// 创建最小可用的测试 buffer。
function createBuffer(id: string, isDirty: boolean): Buffer {
  const state = EditorState.create();

  return {
    id,
    path: null,
    state: signal(state),
    baseline: '',
    baselineDoc: state.doc,
    isDirty,
    isMissing: false,
    mtime: null,
    size: null,
  };
}

describe('editor store', () => {
  test('derives tab states from buffers', () => {
    const firstId = crypto.randomUUID();
    const secondId = crypto.randomUUID();

    addBuffer(createBuffer(firstId, false));
    addBuffer(createBuffer(secondId, true));

    expect(tabs.value.map(tab => tab.isModified)).toEqual([false, true]);

    updateBuffer(firstId, { isDirty: true });
    expect(tabs.value.map(tab => tab.isModified)).toEqual([true, true]);

    updateBuffer(secondId, { isMissing: true });
    expect(tabs.value.map(tab => tab.isMissing)).toEqual([false, true]);

    removeBuffer(firstId);
    removeBuffer(secondId);
    expect(buffers.value).toEqual([]);
  });
});
