import {
  type Extension,
  type Text,
  EditorSelection,
  EditorState,
} from '@codemirror/state';
import { type ReadonlySignal, batch, computed, signal } from '@preact/signals';
import { getCurrentWindow } from '@tauri-apps/api/window';
import { message } from '@tauri-apps/plugin-dialog';
import {
  type UnwatchFn,
  exists,
  readTextFile,
  stat,
  watch,
} from '@tauri-apps/plugin-fs';
import { EditorView, minimalSetup } from 'codemirror';

import { gutter } from '@/extensions/gutter';
import { lineEndings } from '@/extensions/line-endings';
import { snapshot } from '@/extensions/snapshot';
import { useDatabase } from '@/hooks/useDatabase';
import {
  type Buffer,
  activateBuffer,
  activeTabId,
  addBuffer,
  buffers,
  moveBuffer,
  removeBuffer,
  tabs,
  updateBuffer,
} from '@/stores/editor';
import { setLineSelection } from '@/utils/editor';
import { pickFile, pickSaveFile, writeFile } from '@/utils/file';
import { getFilename } from '@/utils/format';

/** 状态栏显示的编辑位置和文件信息。 */
interface Status {
  /** 当前文件路径，未命名 buffer 为 null。 */
  path: string | null;
  /** 光标所在行，从 1 开始。 */
  line: number;
  /** 光标所在列，从 1 开始。 */
  column: number;
  encoding: string;
  lineEnding: ReturnType<typeof lineEndings.getStatus>;
}

interface SelectionRangeRecord {
  anchor: number;
  head: number;
}

interface SelectionRecord {
  ranges: SelectionRangeRecord[];
  main: number;
}

interface EditorSession {
  activeTabId: string;
  orderedTabIds: string[];
}

type TabDropPosition = 'before' | 'after';

/** IndexedDB 中用于恢复 Buffer 的记录，isDirty 由 data 和 baseline 计算。 */
interface BufferRecord {
  id: string;
  /** 关联的文件路径，未命名 buffer 为 null。 */
  path: string | null;
  /** 包含原始换行符的当前文本。 */
  data: string;
  /** 每个光标和选区的位置。 */
  selection: SelectionRecord;
  /** 用于恢复 dirty 状态的磁盘文本基线。 */
  baseline: string;
  /** 没有相邻换行可参考时使用的换行符。 */
  fallbackLineEnding: ReturnType<typeof lineEndings.getFallback>;
  mtime: number | null;
  size: number | null;
}

const CURRENT_SESSION_ID = 'current';
const bufferDatabase = useDatabase<BufferRecord>('buffers');
const sessionDatabase = useDatabase<EditorSession>('sessions');
const saveTimers = new Map<string, ReturnType<typeof setTimeout>>();
const bufferWatchers = new Map<string, UnwatchFn>();

/*
 * https://github.com/tauri-apps/tauri/issues/3125
 * TODO: Tauri 暴露 isDocumentEdited 后，根据 buffer.isDirty 同步 macOS 窗口红点。
 */
/** 当前 buffer 的状态栏数据。 */
const status = computed<Status>(() => {
  const buffer = buffers.value.find(buffer => buffer.id === activeTabId.value);

  if (!buffer) {
    return {
      path: null,
      line: 1,
      column: 1,
      encoding: 'UTF-8',
      lineEnding: 'LF',
    };
  }
  const state = buffer.state.value;
  const position = state.selection.main.head;
  const line = state.doc.lineAt(position);

  return {
    path: buffer.path,
    line: line.number,
    column: position - line.from + 1,
    encoding: 'UTF-8',
    lineEnding: lineEndings.getStatus(state),
  };
});

/** 每个 EditorState 共用的 CodeMirror 扩展。 */
const EDITOR_EXTENSIONS: Extension[] = [
  gutter,
  lineEndings,
  minimalSetup,
  snapshot(update => {
    const { view, docChanged, selectionSet } = update;
    const id = activeTabId.value;

    if (!id) {
      throw new Error('Editor updated without active buffer');
    }
    const buffer = getBuffer(id);
    const state = view.state;
    const isDirty = docChanged
      ? hasUnsavedChanges(state, buffer.baselineDoc, buffer.baseline)
      : buffer.isDirty;

    batch(() => {
      buffer.state.value = state;

      if (isDirty !== buffer.isDirty) {
        updateBuffer(id, { isDirty });
      }
    });

    if (!docChanged && !selectionSet) {
      return;
    }
    scheduleBufferSave(id);
  }),
];

// 获取指定 buffer，不存在说明编辑器状态已失效。
function getBuffer(id: string) {
  const buffer = buffers.peek().find(buffer => buffer.id === id) ?? null;

  if (!buffer) {
    throw new Error(`Buffer ${id} not found`);
  }
  return buffer;
}

// 先比较共享文档，内容相同时再核对原始换行。
function hasUnsavedChanges(
  state: EditorState,
  baselineDoc: Text,
  baseline: string,
) {
  return (
    !baselineDoc.eq(state.doc) || lineEndings.serialize(state) !== baseline
  );
}

// 获取已经初始化的 EditorView。
function getView() {
  const view = useEditor.view;

  if (!view) {
    throw new Error('Editor not initialized');
  }
  return view;
}

// 将不同来源的异常整理成可读文本。
function getErrorMessage(error: unknown) {
  return error instanceof Error ? error.message : String(error);
}

// 只在确认路径不存在时返回 true，检查失败不误报为 missing。
async function isPathMissing(path: string) {
  try {
    return !(await exists(path));
  } catch {
    return false;
  }
}

// 恢复完整选区，文件缩短时把位置收回文档末尾。
function restoreSelection(record: SelectionRecord, docLength: number) {
  return EditorSelection.create(
    record.ranges.map(range =>
      EditorSelection.range(
        Math.min(range.anchor, docLength),
        Math.min(range.head, docLength),
      ),
    ),
    record.main,
  );
}

// 记录所有光标和选区。
function serializeSelection(state: EditorState): SelectionRecord {
  return <SelectionRecord>state.selection.toJSON();
}

// 从原始文本创建带逐行换行信息的 EditorState。
function createEditorState(
  data = '',
  fallbackLineEnding: ReturnType<typeof lineEndings.getFallback> | null = null,
  selection: SelectionRecord | null = null,
) {
  const parsed = lineEndings.parse(data, fallbackLineEnding);

  return EditorState.create({
    doc: parsed.doc,
    selection: selection
      ? restoreSelection(selection, parsed.doc.length)
      : undefined,
    extensions: [EDITOR_EXTENSIONS, parsed.extension],
  });
}

// 接受最新磁盘内容，reload 时替换文本，keep 时只更新保存基线。
async function acceptDiskChange(
  buffer: Buffer,
  data: string,
  fileStat: Awaited<ReturnType<typeof stat>>,
  action: 'Reload' | 'Keep Changes',
) {
  const isReload = action === 'Reload';
  const currentState = buffer.state.peek();
  const state = isReload
    ? createEditorState(data, null, serializeSelection(currentState))
    : currentState;
  const baselineDoc = isReload ? state.doc : lineEndings.parse(data).doc;
  const changes = {
    baseline: data,
    baselineDoc,
    isDirty: isReload ? false : hasUnsavedChanges(state, baselineDoc, data),
    isMissing: false,
    mtime: fileStat.mtime?.getTime() ?? null,
    size: fileStat.size ?? null,
  };

  batch(() => {
    if (isReload) {
      buffer.state.value = state;
    }
    updateBuffer(buffer.id, changes);
  });

  if (isReload && activeTabId.peek() === buffer.id) {
    useEditor.view?.setState(state);
  }
  clearSaveTimer(buffer.id);
  await persistBuffer({ ...buffer, ...changes });
}

// 询问如何处理 dirty buffer 对应的磁盘变化。
async function promptDiskChange(path: string) {
  const action = await message(
    `"${getFilename(path)}" has changed on disk. Reload it and discard your unsaved changes?`,
    {
      title: 'File Changed',
      kind: 'warning',
      buttons: { ok: 'Reload', cancel: 'Keep Changes' },
    },
  );

  return action === 'Reload' ? 'Reload' : 'Keep Changes';
}

// 处理 watcher 发来的磁盘文本变化。
async function handleDiskChange(id: string, path: string) {
  let data: string;
  let fileStat: Awaited<ReturnType<typeof stat>>;

  try {
    data = await readTextFile(path);
    fileStat = await stat(path);
  } catch {
    if (
      buffers
        .peek()
        .some(current => current.id === id && current.path === path) &&
      (await isPathMissing(path))
    ) {
      updateBuffer(id, { isMissing: true });
    }
    return;
  }
  const buffer =
    buffers
      .peek()
      .find(current => current.id === id && current.path === path) ?? null;

  if (!buffer) {
    return;
  }

  if (data === buffer.baseline) {
    if (buffer.isMissing) {
      updateBuffer(id, {
        isMissing: false,
        mtime: fileStat.mtime?.getTime() ?? null,
        size: fileStat.size ?? null,
      });
    }
    return;
  }
  if (!buffer.isDirty) {
    await acceptDiskChange(buffer, data, fileStat, 'Reload');
    return;
  }
  if (lineEndings.serialize(buffer.state.peek()) === data) {
    await acceptDiskChange(buffer, data, fileStat, 'Keep Changes');
    return;
  }
  const action = await promptDiskChange(path);

  await acceptDiskChange(buffer, data, fileStat, action);
}

// 监听关联文件，buffer 关闭前保持 watcher 有效。
async function watchBuffer(buffer: Buffer) {
  if (!buffer.path || bufferWatchers.has(buffer.id)) {
    return;
  }
  const path = buffer.path;
  const unwatch = await watch(
    path,
    async () => {
      await handleDiskChange(buffer.id, path);
    },
    { delayMs: 300 },
  );

  bufferWatchers.set(buffer.id, unwatch);
}

// 停止监听已经关闭的 buffer。
function unwatchBuffer(id: string) {
  bufferWatchers.get(id)?.();
  bufferWatchers.delete(id);
}

// 激活 buffer 并保存会话入口。
async function activateEditorBuffer(buffer: Buffer) {
  const state = buffer.state.peek();
  const view = useEditor.view;

  if (buffer.id === activeTabId.peek() && view?.state === state) {
    view.focus();
    return;
  }
  activateBuffer(buffer.id);
  view?.setState(state);
  view?.focus();
  await persistSession();
}

// 判断 buffer 是否是没有文本的 Untitled。
function isEmptyUntitled(buffer: Buffer) {
  return buffer.path === null && buffer.state.peek().doc.length === 0;
}

/**
 * 打开文件，path 为 null 时新建空白标签。
 *
 * @param path - 文件路径，默认为 null
 * @returns 无返回值
 */
async function openTab(path: string | null = null) {
  const activeBuffer =
    buffers.peek().find(buffer => buffer.id === activeTabId.peek()) ?? null;

  if (!path && activeBuffer && isEmptyUntitled(activeBuffer)) {
    return;
  }
  const existingBuffer = path
    ? (buffers.peek().find(buffer => buffer.path === path) ?? null)
    : null;

  if (existingBuffer) {
    await activateEditorBuffer(existingBuffer);
    return;
  }
  const reusableBufferId =
    path && activeBuffer && isEmptyUntitled(activeBuffer)
      ? activeBuffer.id
      : null;
  let data = '';
  let fileStat: Awaited<ReturnType<typeof stat>> | null = null;

  if (path) {
    try {
      data = await readTextFile(path);
      fileStat = await stat(path);
    } catch (error) {
      await message(
        `Could not open "${getFilename(path)}".\n\n${getErrorMessage(error)}`,
        { title: 'Failed to Open', kind: 'error' },
      );
      return;
    }
  }
  const reusableBuffer = reusableBufferId
    ? (buffers
        .peek()
        .find(
          buffer => buffer.id === reusableBufferId && isEmptyUntitled(buffer),
        ) ?? null)
    : null;
  const state = createEditorState(data);
  const buffer: Buffer = {
    id: reusableBuffer?.id ?? crypto.randomUUID(),
    path,
    state: signal(state),
    baseline: data,
    baselineDoc: state.doc,
    isDirty: false,
    isMissing: false,
    mtime: fileStat?.mtime?.getTime() ?? null,
    size: fileStat?.size ?? null,
  };

  if (reusableBuffer) {
    updateBuffer(buffer.id, buffer);
  } else {
    addBuffer(buffer);
  }

  await activateEditorBuffer(buffer);
  clearSaveTimer(buffer.id);
  await persistBuffer(buffer);
  await watchBuffer(buffer);
}

// 将运行时 buffer 转成 BufferRecord 后写入 IndexedDB。
async function persistBuffer(buffer: Buffer) {
  const state = buffer.state.peek();

  await bufferDatabase.put(
    {
      id: buffer.id,
      path: buffer.path,
      data: lineEndings.serialize(state),
      selection: serializeSelection(state),
      baseline: buffer.baseline,
      fallbackLineEnding: lineEndings.getFallback(state),
      mtime: buffer.mtime,
      size: buffer.size,
    },
    buffer.id,
  );
}

// 保存当前标签和标签顺序。
async function persistSession() {
  const sessionActiveTabId = activeTabId.peek();

  if (!sessionActiveTabId) {
    throw new Error('Cannot persist session without active tab');
  }
  await sessionDatabase.put(
    {
      activeTabId: sessionActiveTabId,
      orderedTabIds: buffers.peek().map(buffer => buffer.id),
    },
    CURRENT_SESSION_ID,
  );
}

// 取消还没开始的 buffer 保存。
function clearSaveTimer(id: string) {
  const timer = saveTimers.get(id);

  if (timer) {
    clearTimeout(timer);
    saveTimers.delete(id);
  }
}

// 连续编辑期间按固定间隔保存最新 buffer。
function scheduleBufferSave(id: string) {
  if (saveTimers.has(id)) {
    return;
  }
  saveTimers.set(
    id,
    setTimeout(async () => {
      saveTimers.delete(id);
      await persistBuffer(getBuffer(id));
    }, 250),
  );
}

/**
 * 取消等待中的节流任务，立即缓存所有 buffer。
 *
 * @returns 无返回值
 */
export async function flushBuffers() {
  await Promise.all([
    ...buffers.peek().map(buffer => {
      clearSaveTimer(buffer.id);
      return persistBuffer(buffer);
    }),
    persistSession(),
  ]);
}

/**
 * 从 IndexedDB 恢复 buffer，没有记录时新建空白标签。
 *
 * @returns 无返回值
 */
export async function restoreBuffers() {
  const records = await bufferDatabase.getAll();
  const session = await sessionDatabase.get(CURRENT_SESSION_ID);

  if (records.length === 0) {
    await openTab();
    return;
  }
  if (!session) {
    throw new Error('Buffers restored without session');
  }
  const recordsById = new Map(records.map(record => [record.id, record]));

  for (const id of session.orderedTabIds) {
    const record = recordsById.get(id) ?? null;

    if (!record) {
      throw new Error(`Session references missing buffer ${id}`);
    }
    recordsById.delete(id);
    let data = record.data;
    let baseline = record.baseline;
    let fallbackLineEnding: ReturnType<typeof lineEndings.getFallback> | null =
      record.fallbackLineEnding;
    let mtime = record.mtime;
    let size = record.size;
    let isFileAvailable = record.path !== null;
    let isMissing = false;

    if (record.path) {
      try {
        const fileStat = await stat(record.path);
        const currentMtime = fileStat.mtime?.getTime() ?? null;
        const currentSize = fileStat.size ?? null;

        if (currentMtime !== mtime || currentSize !== size) {
          const diskData = await readTextFile(record.path);

          if (diskData !== baseline) {
            if (data === baseline) {
              data = diskData;
              fallbackLineEnding = null;
            } else if (data !== diskData) {
              const action = await promptDiskChange(record.path);

              if (action === 'Reload') {
                data = diskData;
                fallbackLineEnding = null;
              }
            }
            baseline = diskData;
          }
        }
        mtime = currentMtime;
        size = currentSize;
      } catch {
        // 文件不可用时保留会话内容，只有路径不存在才标记 missing。
        mtime = null;
        size = null;
        isFileAvailable = false;
        isMissing = await isPathMissing(record.path);
      }
    }
    const state = createEditorState(data, fallbackLineEnding, record.selection);
    const baselineDoc =
      data === baseline ? state.doc : lineEndings.parse(baseline).doc;

    const buffer: Buffer = {
      id: record.id,
      path: record.path,
      state: signal(state),
      baseline,
      baselineDoc,
      isDirty: data !== baseline,
      isMissing,
      mtime,
      size,
    };

    addBuffer(buffer);
    if (isFileAvailable) {
      await watchBuffer(buffer);
    }
  }

  if (recordsById.size > 0) {
    throw new Error('Buffers restored without complete session order');
  }
  const activeBuffer = getBuffer(session.activeTabId);
  activateBuffer(activeBuffer.id);
}

// dirty 标签关闭前询问保存还是放弃修改。
async function confirmBufferClose(buffer: Buffer) {
  const { id } = buffer;
  if (!buffer.isDirty) {
    return true;
  }
  const name = buffer.path ? getFilename(buffer.path) : 'Untitled';
  const action = await message(
    `Do you want to save the changes you made to "${name}"?`,
    {
      kind: 'warning',
      buttons: {
        yes: 'Save',
        no: "Don't Save",
        cancel: 'Cancel',
      },
    },
  );

  if (action === "Don't Save") {
    return true;
  }
  if (action !== 'Save') {
    return false;
  }
  if (!(await saveFile(id))) {
    return false;
  }
  return !getBuffer(id).isDirty;
}

// 多个 dirty 标签先统一确认，需要检查时再逐个处理。
async function confirmWindowClose() {
  const dirtyBuffers = buffers.peek().filter(buffer => buffer.isDirty);
  const [firstDirtyBuffer = null] = dirtyBuffers;

  if (!firstDirtyBuffer) {
    return true;
  }
  if (dirtyBuffers.length === 1) {
    return await confirmBufferClose(firstDirtyBuffer);
  }
  const dirtyNames = dirtyBuffers
    .map(buffer => `• ${buffer.path ? getFilename(buffer.path) : 'Untitled'}`)
    .join('\n');
  const action = await message(
    `You have unsaved changes in:\n\n${dirtyNames}`,
    {
      kind: 'warning',
      buttons: {
        yes: 'Review Changes',
        no: 'Discard All',
        cancel: 'Cancel',
      },
    },
  );

  if (action === 'Discard All') {
    return true;
  }
  if (action !== 'Review Changes') {
    return false;
  }
  for (const buffer of dirtyBuffers) {
    if (!(await confirmBufferClose(buffer))) {
      return false;
    }
  }
  return true;
}

/**
 * 关闭所有标签，准备空白标签后隐藏窗口。
 *
 * @returns 无返回值
 */
async function closeWindow() {
  if (!(await confirmWindowClose())) {
    return;
  }
  const openBuffers = buffers.peek();

  for (const buffer of openBuffers) {
    clearSaveTimer(buffer.id);
    unwatchBuffer(buffer.id);
  }
  await bufferDatabase.clear();
  batch(() => {
    for (const buffer of openBuffers) {
      removeBuffer(buffer.id);
    }
    activateBuffer(null);
  });
  await openTab();
  await getCurrentWindow().hide();
}

/**
 * 关闭指定标签，dirty 时先询问如何处理。
 *
 * @param id - buffer ID，默认为当前 buffer
 * @returns 无返回值
 */
async function closeTab(id: string | null = activeTabId.value) {
  if (!id) {
    throw new Error('Cannot close tab without active buffer');
  }
  const openBuffers = buffers.peek();
  const index = openBuffers.findIndex(buffer => buffer.id === id);
  const buffer = openBuffers[index] ?? null;

  if (!buffer) {
    throw new Error(`Buffer ${id} not found`);
  }

  if (!(await confirmBufferClose(buffer))) {
    useEditor.view?.focus();
    return;
  }
  clearSaveTimer(id);
  await bufferDatabase.delete(id);
  unwatchBuffer(id);
  removeBuffer(id);

  if (id === activeTabId.value) {
    const remaining = buffers.peek();
    const nextBuffer = remaining[Math.min(index, remaining.length - 1)] ?? null;

    if (nextBuffer) {
      await activateEditorBuffer(nextBuffer);
    } else {
      activateBuffer(null);
      await openTab();
    }
  } else {
    await persistSession();
    useEditor.view?.focus();
  }
}

/**
 * 把标签移动到目标标签的前面或后面。
 *
 * @param id - 要移动的 buffer ID
 * @param targetId - 目标 buffer ID
 * @param position - 相对目标标签的位置
 * @returns 无返回值
 */
async function moveTab(
  id: string,
  targetId: string,
  position: TabDropPosition,
) {
  const openBuffers = buffers.peek();
  const fromIndex = openBuffers.findIndex(buffer => buffer.id === id);
  const targetIndex = openBuffers.findIndex(buffer => buffer.id === targetId);

  if (fromIndex < 0) {
    throw new Error(`Buffer ${id} not found`);
  }
  if (targetIndex < 0) {
    throw new Error(`Buffer ${targetId} not found`);
  }
  const insertionIndex = targetIndex + (position === 'after' ? 1 : 0);
  const toIndex = insertionIndex - (fromIndex < insertionIndex ? 1 : 0);

  if (moveBuffer(id, toIndex)) {
    await persistSession();
  }
}

/**
 * 切换到指定标签。
 *
 * @param id - buffer ID
 * @returns 无返回值
 */
async function switchTab(id: string) {
  await activateEditorBuffer(getBuffer(id));
}

/**
 * 弹出系统文件选择器并打开选中的文件。
 *
 * @returns 无返回值
 */
async function openFile() {
  const path = await pickFile();

  if (!path) {
    return;
  }
  await openTab(path);
}

/**
 * 将指定 buffer 写入磁盘，没有路径时弹出另存为对话框。
 *
 * @param id - buffer ID，默认为当前 buffer
 * @returns 保存成功为 true，取消或写入失败为 false
 */
async function saveFile(id: string | null = activeTabId.value) {
  if (!id) {
    throw new Error('Cannot save file without active buffer');
  }
  const buffer = getBuffer(id);
  const state = buffer.state.peek();
  const data = lineEndings.serialize(state);
  const baselineDoc = state.doc;
  let filePath = buffer.path;

  if (!filePath) {
    filePath = await pickSaveFile();
    if (!filePath) {
      return false;
    }
    const existingBuffer =
      buffers
        .peek()
        .find(buffer => buffer.id !== id && buffer.path === filePath) ?? null;

    if (existingBuffer) {
      await message(`"${getFilename(filePath)}" is already open.`, {
        title: 'File Already Open',
        kind: 'warning',
      });
      await activateEditorBuffer(existingBuffer);
      return false;
    }
  }
  let fileStat: Awaited<ReturnType<typeof stat>>;

  try {
    await writeFile(filePath, data);
    fileStat = await stat(filePath);
  } catch (error) {
    await message(
      `Could not save "${getFilename(filePath)}".\n\n${getErrorMessage(error)}`,
      { title: 'Failed to Save', kind: 'error' },
    );
    return false;
  }

  const currentBuffer = getBuffer(id);
  const currentState = currentBuffer.state.peek();
  const changes = {
    path: filePath,
    baseline: data,
    baselineDoc,
    isDirty: hasUnsavedChanges(currentState, baselineDoc, data),
    isMissing: false,
    mtime: fileStat.mtime?.getTime() ?? null,
    size: fileStat.size ?? null,
  };

  updateBuffer(id, changes);
  clearSaveTimer(id);
  await persistBuffer({
    ...currentBuffer,
    ...changes,
  });
  await watchBuffer({ ...currentBuffer, ...changes });
  return true;
}

/**
 * 提供 EditorView 生命周期、标签和文件操作。
 *
 * @returns 编辑器操作和界面使用的只读状态
 */
export function useEditor() {
  /**
   * 在指定容器中创建 EditorView。
   *
   * @param container - 编辑区域容器
   * @returns 无返回值
   */
  function init(container: HTMLDivElement) {
    if (useEditor.view) {
      throw new Error('Editor already initialized');
    }
    const buffer = buffers.value.find(
      buffer => buffer.id === activeTabId.value,
    );

    if (!buffer) {
      throw new Error('Editor initialized without active buffer');
    }
    useEditor.view = new EditorView({
      state: buffer.state.peek(),
      parent: container,
    });
  }

  /**
   * 销毁当前 EditorView。
   *
   * @returns 无返回值
   */
  function destroy() {
    getView().destroy();
    useEditor.view = null;
  }

  /**
   * 聚焦当前 EditorView。
   *
   * @returns 无返回值
   */
  function focus() {
    getView().focus();
  }

  /**
   * 选中当前文档的指定行。
   *
   * @param lineNumber - 行号，从 1 开始
   * @returns 无返回值
   */
  function selectLineAt(lineNumber: number) {
    setLineSelection(getView(), lineNumber);
  }

  return {
    init,
    destroy,
    focus,
    selectLineAt,
    tabs,
    activeTabId: <ReadonlySignal<string | null>>activeTabId,
    status,
    openTab,
    closeTab,
    closeWindow,
    switchTab,
    moveTab,
    openFile,
    saveFile,
  };
}

useEditor.view = <EditorView | null>null;
