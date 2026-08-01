import { type Extension, EditorState } from '@codemirror/state';
import { batch, computed } from '@preact/signals';
import { getCurrentWindow } from '@tauri-apps/api/window';
import { message } from '@tauri-apps/plugin-dialog';
import { readTextFile, stat } from '@tauri-apps/plugin-fs';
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
  dirtyFlags,
  removeBuffer,
  setDirtyFlag,
  tabs,
  updateBuffer,
} from '@/stores/editor';
import { setLineSelection } from '@/utils/editor';
import { pickFile, pickSaveFile, writeFile } from '@/utils/file';
import { getFilename } from '@/utils/format';

interface Status {
  path: string | null;
  line: number;
  column: number;
  encoding: string;
  lineEnding: ReturnType<typeof lineEndings.getStatus>;
}

interface PersistedBuffer {
  id: string;
  path: string | null;
  data: string;
  baseline: string;
  fallbackLineEnding: ReturnType<typeof lineEndings.getFallback>;
  mtime: number | null;
  size: number | null;
  createdAt: number;
}

const db = useDatabase<PersistedBuffer>('buffers');
const pendingSaveTimers = new Map<string, ReturnType<typeof setTimeout>>();
const pendingSavePromises = new Map<string, Promise<void>>();

/*
 * https://github.com/tauri-apps/tauri/issues/3125
 * TODO: Tauri 暴露 isDocumentEdited 后，根据 dirtyFlags 同步 macOS 窗口红点。
 */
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
  const position = buffer.state.selection.main.head;
  const line = buffer.state.doc.lineAt(position);

  return {
    path: buffer.path,
    line: line.number,
    column: position - line.from + 1,
    encoding: 'UTF-8',
    lineEnding: lineEndings.getStatus(buffer.state),
  };
});

/** 编辑器扩展 */
const EDITOR_EXTENSIONS: Extension[] = [
  gutter,
  lineEndings,
  minimalSetup,
  snapshot({
    onUpdate: (view, docChanged) => {
      const id = activeTabId.value;

      if (!id) {
        throw new Error('Editor updated without active buffer');
      }
      const buffer = buffers.peek().find(buffer => buffer.id === id);

      if (!buffer) {
        throw new Error(`Buffer ${id} not found`);
      }
      batch(() => {
        updateBuffer(id, { state: view.state });

        if (docChanged) {
          setDirtyFlag(
            id,
            lineEndings.serialize(view.state) !== buffer.baseline,
          );
        }
      });

      if (!docChanged) {
        return;
      }
      scheduleBufferSave(id);
    },
  }),
];

function getView(): EditorView;
function getView(isRequired: false): EditorView | null;
function getView(isRequired = true): EditorView | null {
  if (useEditor.view) {
    return useEditor.view;
  }
  if (!isRequired) {
    return null;
  }
  throw new Error('Editor not initialized');
}

// 将 EditorState 应用到 EditorView。
// openTab 和 loadFile 可能早于 EditorView 挂载，此时 state 已存
// 在 buffer 中，后续 init() 会读取 buffer.state 恢复，数据不会丢失。
function setState(state: EditorState) {
  getView(false)?.setState(state);
}

// 从原始文本创建带逐行换行信息的 EditorState。
function createEditorState(
  data = '',
  fallbackLineEnding: ReturnType<typeof lineEndings.getFallback> | null = null,
) {
  const parsed = lineEndings.parse(data, fallbackLineEnding);

  return EditorState.create({
    doc: parsed.doc,
    extensions: [EDITOR_EXTENSIONS, parsed.extension],
  });
}

// 激活 buffer 并同步 EditorView。
function activateEditorBuffer(buffer: Buffer) {
  activateBuffer(buffer.id);
  setState(buffer.state);
}

// 空白且没有修改的标签可以直接承接文件。
function isPristineBlank(buffer: Buffer) {
  return (
    buffer.path === null &&
    buffer.state.doc.length === 0 &&
    buffer.baseline === ''
  );
}

// 打开文件或新建空白标签。
async function openTab(path: string | null = null) {
  const activeBuffer =
    buffers.peek().find(buffer => buffer.id === activeTabId.peek()) ?? null;

  if (!path && activeBuffer && isPristineBlank(activeBuffer)) {
    return;
  }
  const existingBuffer = path
    ? (buffers.peek().find(buffer => buffer.path === path) ?? null)
    : null;

  if (existingBuffer) {
    activateEditorBuffer(existingBuffer);
    return;
  }

  const reusableBufferId =
    path && activeBuffer && isPristineBlank(activeBuffer)
      ? activeBuffer.id
      : null;
  const data = path ? await readTextFile(path) : '';
  const fileStat = path ? await stat(path) : null;
  const reusableBuffer = reusableBufferId
    ? (buffers
        .peek()
        .find(
          buffer => buffer.id === reusableBufferId && isPristineBlank(buffer),
        ) ?? null)
    : null;
  const state = createEditorState(data);
  const buffer: Buffer = {
    id: reusableBuffer?.id ?? crypto.randomUUID(),
    path,
    state,
    baseline: data,
    mtime: fileStat?.mtime?.getTime() ?? null,
    size: fileStat?.size ?? null,
    createdAt: reusableBuffer?.createdAt ?? Date.now(),
  };

  if (reusableBuffer) {
    cancelScheduledBufferSave(buffer.id);
    batch(() => {
      updateBuffer(buffer.id, buffer);
      setDirtyFlag(buffer.id, false);
    });
  } else {
    addBuffer(buffer, false);
  }

  activateEditorBuffer(buffer);
  await saveBuffer(buffer);
}

async function persistBuffer(buffer: Buffer) {
  await db.put({
    id: buffer.id,
    path: buffer.path,
    data: lineEndings.serialize(buffer.state),
    baseline: buffer.baseline,
    fallbackLineEnding: lineEndings.getFallback(buffer.state),
    mtime: buffer.mtime,
    size: buffer.size,
    createdAt: buffer.createdAt,
  });
}

// 上一次保存结束后写入当前 buffer。
async function persistQueuedBuffer(
  buffer: Buffer,
  previousSave: Promise<void> | null,
) {
  if (previousSave) {
    try {
      await previousSave;
    } catch {
      // 上一次失败不影响当前内容继续保存。
    }
  }
  await persistBuffer(buffer);
}

async function saveBuffer(buffer: Buffer) {
  const nextSave = persistQueuedBuffer(
    buffer,
    pendingSavePromises.get(buffer.id) ?? null,
  );

  pendingSavePromises.set(buffer.id, nextSave);
  try {
    await nextSave;
  } finally {
    if (pendingSavePromises.get(buffer.id) === nextSave) {
      pendingSavePromises.delete(buffer.id);
    }
  }
}

// 取消还没开始的 session 保存。
function cancelScheduledBufferSave(id: string) {
  const timer = pendingSaveTimers.get(id);

  if (timer) {
    clearTimeout(timer);
    pendingSaveTimers.delete(id);
  }
}

// 连续编辑期间按固定间隔保存最新 buffer。
function scheduleBufferSave(id: string) {
  if (pendingSaveTimers.has(id)) {
    return;
  }
  pendingSaveTimers.set(
    id,
    setTimeout(async () => {
      pendingSaveTimers.delete(id);
      const buffer = buffers.peek().find(buffer => buffer.id === id);

      if (!buffer) {
        return;
      }
      try {
        await saveBuffer(buffer);
      } catch {
        // 后续编辑会再次保存最新内容。
      }
    }, 250),
  );
}

/**
 * 立即保存所有 buffer。
 *
 * @returns - 所有 session 写入完成后的 Promise
 */
export async function flushBuffers() {
  await Promise.all(
    buffers.peek().map(buffer => {
      cancelScheduledBufferSave(buffer.id);
      return saveBuffer(buffer);
    }),
  );
}

export async function restoreBuffers() {
  const records = await db.getAll();

  records.sort((prev, next) => prev.createdAt - next.createdAt);

  for (const record of records) {
    let documentData = record.data;
    let baseline = record.baseline;
    let fallbackLineEnding: ReturnType<typeof lineEndings.getFallback> | null =
      record.fallbackLineEnding;
    let mtime = record.mtime;
    let size = record.size;

    if (record.path) {
      try {
        const fileStat = await stat(record.path);
        const currentMtime = fileStat.mtime?.getTime() ?? null;
        const currentSize = fileStat.size ?? null;

        if (
          documentData === baseline &&
          (currentMtime !== mtime || currentSize !== size)
        ) {
          documentData = await readTextFile(record.path);
          baseline = documentData;
          fallbackLineEnding = null;
        }
        mtime = currentMtime;
        size = currentSize;
      } catch {
        // 磁盘文件暂时不可用时保留会话内容，避免恢复过程丢稿。
        mtime = null;
        size = null;
      }
    }
    const state = createEditorState(documentData, fallbackLineEnding);

    addBuffer(
      {
        id: record.id,
        path: record.path,
        state,
        baseline,
        mtime,
        size,
        createdAt: record.createdAt,
      },
      documentData !== baseline,
    );
  }

  if (buffers.value.length > 0) {
    activateBuffer(buffers.value.at(-1)!.id);
    return;
  }

  await openTab();
}

// dirty 标签关闭前询问保存还是放弃修改。
async function confirmBufferClose(buffer: Buffer) {
  const { id } = buffer;
  if (!dirtyFlags.peek()[id]) {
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
  return (await saveFile(id)) && !dirtyFlags.peek()[id];
}

// 多个 dirty 标签先统一确认，需要检查时再逐个处理。
async function confirmWindowClose() {
  const dirtyBuffers = buffers
    .peek()
    .filter(buffer => dirtyFlags.peek()[buffer.id]);
  const [firstDirtyBuffer = null] = dirtyBuffers;

  if (!firstDirtyBuffer) {
    return true;
  }
  if (dirtyBuffers.length === 1) {
    return await confirmBufferClose(firstDirtyBuffer);
  }
  const dirtyBufferNames = dirtyBuffers
    .map(buffer => `• ${buffer.path ? getFilename(buffer.path) : 'Untitled'}`)
    .join('\n');
  const action = await message(
    `You have unsaved changes in:\n\n${dirtyBufferNames}`,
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

// 关闭所有标签，准备空白标签后隐藏窗口。
async function closeWindow() {
  if (!(await confirmWindowClose())) {
    return;
  }
  const currentBuffers = buffers.peek();

  for (const buffer of currentBuffers) {
    cancelScheduledBufferSave(buffer.id);
  }
  await Promise.allSettled(pendingSavePromises.values());
  await db.clear();
  batch(() => {
    for (const buffer of currentBuffers) {
      removeBuffer(buffer.id);
    }
    activateBuffer(null);
  });
  await openTab();
  await getCurrentWindow().hide();
}

// 关闭标签页
async function closeTab(id: string | null = activeTabId.value) {
  if (!id) {
    throw new Error('Cannot close tab without active buffer');
  }
  const currentBuffers = buffers.peek();
  const bufferIndex = currentBuffers.findIndex(buffer => buffer.id === id);
  const buffer = currentBuffers[bufferIndex] ?? null;

  if (!buffer) {
    throw new Error(`Buffer ${id} not found`);
  }

  if (!(await confirmBufferClose(buffer))) {
    return;
  }

  cancelScheduledBufferSave(id);
  const pendingSave = pendingSavePromises.get(id);

  if (pendingSave) {
    try {
      await pendingSave;
    } catch {
      // session 随标签删除，不需要保留失败状态。
    }
  }
  await db.delete(id);
  removeBuffer(id);

  if (id === activeTabId.value) {
    const remainingBuffers = buffers.peek();
    const nextBuffer =
      remainingBuffers[Math.min(bufferIndex, remainingBuffers.length - 1)] ??
      null;

    if (nextBuffer) {
      activateEditorBuffer(nextBuffer);
    } else {
      activateBuffer(null);
      await openTab();
    }
  }
}

// 切换标签页
function switchTab(id: string) {
  const buffer = buffers.value.find(buffer => buffer.id === id);

  if (!buffer) {
    throw new Error(`Buffer ${id} not found`);
  }
  activateEditorBuffer(buffer);
}

// 弹出系统文件选择器并加载文件
async function openFile() {
  const path = await pickFile();

  if (!path) {
    return;
  }
  await openTab(path);
}

// 将当前 buffer 内容写入磁盘，无关联路径时弹出另存为对话框
async function saveFile(id: string | null = activeTabId.value) {
  if (!id) {
    return false;
  }
  const buffer = buffers.value.find(buffer => buffer.id === id);

  if (!buffer) {
    throw new Error(`Buffer ${id} not found`);
  }
  const data = lineEndings.serialize(buffer.state);
  let filePath = buffer.path;

  if (!filePath) {
    const newPath = await pickSaveFile(data);
    if (!newPath) {
      return false;
    }
    filePath = newPath;
  } else {
    await writeFile(filePath, data);
  }

  const fileStat = await stat(filePath);
  const currentBuffer = buffers
    .peek()
    .find(currentBuffer => currentBuffer.id === id);

  if (!currentBuffer) {
    throw new Error(`Buffer ${id} not found`);
  }
  const changes = {
    path: filePath,
    baseline: data,
    mtime: fileStat.mtime?.getTime() ?? null,
    size: fileStat.size ?? null,
  };

  batch(() => {
    updateBuffer(id, changes);
    setDirtyFlag(id, lineEndings.serialize(currentBuffer.state) !== data);
  });
  cancelScheduledBufferSave(id);
  await saveBuffer({
    ...currentBuffer,
    ...changes,
  });
  return true;
}

export function useEditor() {
  // 初始化 EditorView。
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
      state: buffer.state,
      parent: container,
    });
  }

  function destroy() {
    getView().destroy();
    useEditor.view = null;
  }

  function focus() {
    getView().focus();
  }

  function selectLineAt(lineNumber: number) {
    setLineSelection(getView(), lineNumber);
  }

  return {
    init,
    destroy,
    focus,
    selectLineAt,
    tabs,
    activeTabId,
    status,
    openTab,
    closeTab,
    closeWindow,
    switchTab,
    openFile,
    saveFile,
  };
}

useEditor.view = <EditorView | null>null;
