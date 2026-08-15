import { type EditorState, type Text } from '@codemirror/state';
import {
  type ReadonlySignal,
  type Signal,
  computed,
  signal,
} from '@preact/signals';

import { getFilename } from '@/utils/format';

/** 运行时文本 buffer。 */
export interface Buffer {
  /** 与 tab 共用的 UUID。 */
  id: string;
  /** 关联的文件路径，未命名 buffer 为 null。 */
  path: string | null;
  /** 该 buffer 的 CodeMirror 状态。 */
  state: Signal<EditorState>;
  /** 用于核对原始换行的磁盘文本基线。 */
  baseline: string;
  /** 用于快速判断 dirty 的 CodeMirror 文档基线。 */
  baselineDoc: Text;
  /** 当前文本是否与 baseline 不同，只在运行时保留。 */
  isDirty: boolean;
  /** 关联路径当前是否不存在，只在运行时保留。 */
  isMissing: boolean;
  /** 上次读取磁盘时的修改时间，用于恢复时检查外部修改。 */
  mtime: number | null;
  /** 上次读取磁盘时的字节数，与 mtime 一起检查外部修改。 */
  size: number | null;
}

/** 标签栏使用的 buffer 摘要。 */
export interface Tab {
  id: string;
  name: string;
  /** 是否显示 buffer 的 dirty 标记。 */
  isModified: boolean;
  /** 是否显示文件缺失状态。 */
  isMissing: boolean;
}

/** 按 tab 顺序排列的运行时 buffer。 */
export const buffers = signal<Buffer[]>([]);

/** 当前 tab 对应的 buffer ID。 */
export const activeTabId = signal<string | null>(null);

/** 标签栏使用的派生数据，不单独保存状态。 */
export const tabs: ReadonlySignal<Tab[]> = computed(() =>
  buffers.value.map(buffer => ({
    id: buffer.id,
    name: buffer.path ? getFilename(buffer.path) : 'Untitled',
    isModified: buffer.isDirty,
    isMissing: buffer.isMissing,
  })),
);

/**
 * 添加一个运行时 buffer。
 *
 * @param buffer - 要添加的 buffer
 * @returns 无返回值
 */
export function addBuffer(buffer: Buffer) {
  buffers.value = [...buffers.value, buffer];
}

/**
 * 更新指定 buffer。
 *
 * @param id - buffer ID
 * @param changes - 要合并的字段
 * @returns 无返回值
 */
export function updateBuffer(id: string, changes: Partial<Buffer>) {
  buffers.value = buffers.value.map(buffer =>
    buffer.id === id ? { ...buffer, ...changes } : buffer,
  );
}

/**
 * 移除指定 buffer。
 *
 * @param id - buffer ID
 * @returns 无返回值
 */
export function removeBuffer(id: string) {
  buffers.value = buffers.value.filter(buffer => buffer.id !== id);
}

/**
 * 移动指定 buffer。
 *
 * @param id - buffer ID
 * @param toIndex - 移动后的索引
 * @returns 位置发生变化时为 true
 */
export function moveBuffer(id: string, toIndex: number) {
  const nextBuffers = [...buffers.peek()];
  const fromIndex = nextBuffers.findIndex(buffer => buffer.id === id);

  if (fromIndex < 0) {
    throw new Error(`Buffer ${id} not found`);
  }
  if (fromIndex === toIndex) {
    return false;
  }
  nextBuffers.splice(toIndex, 0, ...nextBuffers.splice(fromIndex, 1));
  buffers.value = nextBuffers;
  return true;
}

/**
 * 切换当前 buffer，传入 null 时清空激活状态。
 *
 * @param id - buffer ID，或 null
 * @returns 无返回值
 */
export function activateBuffer(id: string | null) {
  activeTabId.value = id;
}
