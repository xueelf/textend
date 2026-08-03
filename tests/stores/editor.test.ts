import { beforeEach, describe, expect, test } from 'bun:test';

import { EditorState } from '@codemirror/state';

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
  return {
    id,
    path: null,
    state: EditorState.create(),
    baseline: '',
    isDirty,
    mtime: null,
    size: null,
    createdAt: 0,
  };
}

describe('editor store', () => {
  test('derives modified tabs from buffers', () => {
    const firstId = crypto.randomUUID();
    const secondId = crypto.randomUUID();

    addBuffer(createBuffer(firstId, false));
    addBuffer(createBuffer(secondId, true));

    expect(tabs.value.map(tab => tab.isModified)).toEqual([false, true]);

    updateBuffer(firstId, { isDirty: true });
    expect(tabs.value.map(tab => tab.isModified)).toEqual([true, true]);

    removeBuffer(firstId);
    removeBuffer(secondId);
    expect(buffers.value).toEqual([]);
  });
});
