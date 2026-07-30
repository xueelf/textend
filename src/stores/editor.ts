import { type EditorState } from '@codemirror/state';
import { type ReadonlySignal, batch, computed, signal } from '@preact/signals';

import { getFilename } from '@/utils/format';

export interface Buffer {
  id: string;
  path: string | null;
  state: EditorState;
  baseline: string;
  mtime: number | null;
  size: number | null;
  createdAt: number;
}

export interface Tab {
  id: string;
  name: string;
  isModified: boolean;
}

interface DirtyFlags {
  [id: string]: boolean;
}

export const buffers = signal<Buffer[]>([]);
export const activeTabId = signal<string | null>(null);
export const dirtyFlags = signal<DirtyFlags>({});
export const tabs: ReadonlySignal<Tab[]> = computed(() => {
  const flags = dirtyFlags.value;

  return buffers.value.map(buffer => ({
    id: buffer.id,
    name: buffer.path ? getFilename(buffer.path) : 'Untitled',
    isModified: flags[buffer.id] ?? false,
  }));
});

export function addBuffer(buffer: Buffer, isDirty: boolean) {
  batch(() => {
    buffers.value = [...buffers.value, buffer];
    dirtyFlags.value = { ...dirtyFlags.value, [buffer.id]: isDirty };
  });
}

export function updateBuffer(id: string, changes: Partial<Buffer>) {
  buffers.value = buffers.value.map(buffer =>
    buffer.id === id ? { ...buffer, ...changes } : buffer,
  );
}

/**
 * 记录 tab 是否有未保存修改。
 *
 * @param id - tab ID
 * @param isDirty - 是否有未保存修改
 * @returns 无返回值
 */
export function setDirtyFlag(id: string, isDirty: boolean) {
  if (dirtyFlags.peek()[id] === isDirty) {
    return;
  }
  dirtyFlags.value = { ...dirtyFlags.value, [id]: isDirty };
}

export function removeBuffer(id: string) {
  const remainingDirtyFlags = { ...dirtyFlags.value };

  delete remainingDirtyFlags[id];
  batch(() => {
    buffers.value = buffers.value.filter(buffer => buffer.id !== id);
    dirtyFlags.value = remainingDirtyFlags;
  });
}

export function activateBuffer(id: string | null) {
  activeTabId.value = id;
}
