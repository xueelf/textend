import { type Extension, EditorState } from '@codemirror/state';
import { batch, computed } from '@preact/signals';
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
  removeBuffer,
  setDirtyFlag,
  tabs,
  updateBuffer,
} from '@/stores/editor';
import { setLineSelection } from '@/utils/editor';
import {
  checkFileChanged,
  pickFile,
  pickSaveFile,
  writeFile,
} from '@/utils/file';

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
export const EDITOR_EXTENSIONS: Extension[] = [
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
function getView(require: false): EditorView | null;
function getView(require = true): EditorView | null {
  if (useEditor.view) {
    return useEditor.view;
  } else if (!require) {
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

// 新建标签页。path 存在时读取磁盘文件创建，否则创建空白标签页。
async function openTab(path: string | null = null) {
  const id = crypto.randomUUID();
  const buffer: Buffer = {
    id,
    path,
    state: createEditorState(),
    baseline: '',
    mtime: null,
    size: null,
    createdAt: Date.now(),
  };

  if (path) {
    const data = await readTextFile(path);
    const fileStat = await stat(path);

    buffer.state = createEditorState(data);
    buffer.baseline = data;
    buffer.mtime = fileStat.mtime?.getTime() ?? null;
    buffer.size = fileStat.size ?? null;
  }

  addBuffer(buffer, false);
  activateBuffer(id);

  setState(buffer.state);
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

function saveBuffer(buffer: Buffer): Promise<void> {
  const previous = pendingSavePromises.get(buffer.id) ?? Promise.resolve();
  const next = previous
    .catch(() => undefined)
    .then(() => persistBuffer(buffer));

  pendingSavePromises.set(buffer.id, next);
  void next.then(
    () => {
      if (pendingSavePromises.get(buffer.id) === next) {
        pendingSavePromises.delete(buffer.id);
      }
    },
    () => {
      if (pendingSavePromises.get(buffer.id) === next) {
        pendingSavePromises.delete(buffer.id);
      }
    },
  );
  return next;
}

// 取消还没开始的 session 保存。
function cancelScheduledBufferSave(id: string) {
  const timer = pendingSaveTimers.get(id);

  if (timer) {
    clearTimeout(timer);
    pendingSaveTimers.delete(id);
  }
}

// 连续编辑时只保存最新的 buffer。
function scheduleBufferSave(id: string) {
  cancelScheduledBufferSave(id);
  pendingSaveTimers.set(
    id,
    setTimeout(() => {
      pendingSaveTimers.delete(id);
      const buffer = buffers.peek().find(buffer => buffer.id === id);

      if (buffer) {
        void saveBuffer(buffer);
      }
    }, 250),
  );
}

async function flushBufferSaves() {
  for (const [id, timer] of pendingSaveTimers) {
    clearTimeout(timer);
    pendingSaveTimers.delete(id);
  }

  await Promise.all(buffers.peek().map(buffer => saveBuffer(buffer)));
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
    let state = createEditorState(documentData, fallbackLineEnding);

    if (record.path) {
      const buffer: Buffer = {
        id: record.id,
        path: record.path,
        state,
        baseline,
        mtime,
        size,
        createdAt: record.createdAt,
      };

      try {
        const changed = await checkFileChanged(buffer);

        if (changed !== null && documentData === record.baseline) {
          documentData = changed;
          baseline = changed;
          fallbackLineEnding = null;
        }
        const fileStat = await stat(record.path);
        mtime = fileStat.mtime?.getTime() ?? null;
        size = fileStat.size ?? null;
      } catch {
        // 磁盘文件暂时不可用时保留会话内容，避免恢复过程丢稿。
        mtime = null;
        size = null;
      }
      state = createEditorState(documentData, fallbackLineEnding);
    }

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

export async function saveAllBuffers() {
  await flushBufferSaves();
}

// 关闭标签页
async function closeTab(id: string | null = activeTabId.value) {
  if (!id) {
    return;
  }
  cancelScheduledBufferSave(id);
  await pendingSavePromises.get(id)?.catch(() => undefined);
  await db.delete(id);
  removeBuffer(id);

  if (id === activeTabId.value) {
    const nextId = buffers.value.at(-1)?.id ?? null;
    activateBuffer(nextId);

    if (nextId) {
      const buffer = buffers.value.find(buffer => buffer.id === nextId);

      if (buffer) {
        setState(buffer.state);
      }
      return;
    }
    await openTab();
  }
}

// 切换标签页
function switchTab(id: string) {
  activateBuffer(id);
  const buffer = buffers.value.find(buffer => buffer.id === id);

  if (!buffer) {
    throw new Error(`Buffer ${id} not found`);
  }
  setState(buffer.state);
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
async function saveFile() {
  const id = activeTabId.value;

  if (!id) {
    return;
  }
  const buffer = buffers.value.find(buffer => buffer.id === id);

  if (!buffer) {
    return;
  }
  const data = lineEndings.serialize(buffer.state);
  let filePath = buffer.path;

  if (!filePath) {
    const newPath = await pickSaveFile(data);
    if (!newPath) {
      return;
    }
    filePath = newPath;
  }

  await writeFile(filePath, data);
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
    buffers,
    tabs,
    activeTabId,
    status,
    openTab,
    closeTab,
    switchTab,
    openFile,
    saveFile,
  };
}

useEditor.view = <EditorView | null>null;
