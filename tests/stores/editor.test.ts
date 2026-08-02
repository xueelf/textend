import { beforeEach, describe, expect, test } from 'bun:test';

import { EditorState } from '@codemirror/state';

import {
  type Buffer,
  addBuffer,
  buffers,
  dirtyFlags,
  removeBuffer,
  setDirtyFlag,
  tabs,
} from '@/stores/editor';

beforeEach(() => {
  for (const buffer of buffers.peek()) {
    removeBuffer(buffer.id);
  }
});

// 创建最小可用的测试 buffer。
function createBuffer(id: string): Buffer {
  return {
    id,
    path: null,
    state: EditorState.create(),
    baseline: '',
    mtime: null,
    size: null,
    createdAt: 0,
  };
}

describe('editor store', () => {
  test('tracks dirty state by tab ID', () => {
    const firstId = crypto.randomUUID();
    const secondId = crypto.randomUUID();

    addBuffer(createBuffer(firstId), false);
    addBuffer(createBuffer(secondId), true);

    expect(tabs.value.map(tab => tab.isModified)).toEqual([false, true]);

    setDirtyFlag(firstId, true);
    expect(tabs.value.map(tab => tab.isModified)).toEqual([true, true]);

    const currentFlags = dirtyFlags.value;

    setDirtyFlag(firstId, true);
    expect(dirtyFlags.value).toBe(currentFlags);

    removeBuffer(firstId);
    removeBuffer(secondId);
    expect(dirtyFlags.value[firstId]).toBeUndefined();
    expect(dirtyFlags.value[secondId]).toBeUndefined();
  });
});
