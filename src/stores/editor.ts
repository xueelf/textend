import { EditorState } from '@codemirror/state';
import { type ReadonlySignal, computed, signal } from '@preact/signals';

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

export const buffers = signal<Buffer[]>([]);
export const activeTabId = signal<string | null>(null);
export const tabs: ReadonlySignal<Tab[]> = computed(() =>
  buffers.value.map(buffer => ({
    id: buffer.id,
    name: buffer.path ? getFilename(buffer.path) : 'Untitled',
    isModified: buffer.state.doc.toString() !== buffer.baseline,
  })),
);

export function addBuffer(buffer: Buffer) {
  buffers.value = [...buffers.value, buffer];
}

export function updateBuffer(id: string, changes: Partial<Buffer>) {
  buffers.value = buffers.value.map(buffer =>
    buffer.id === id ? { ...buffer, ...changes } : buffer,
  );
}

export function removeBuffer(id: string) {
  buffers.value = buffers.value.filter(buffer => buffer.id !== id);
}

export function activateBuffer(id: string | null) {
  activeTabId.value = id;
}
