import { type Extension, EditorState } from '@codemirror/state';
import { computed } from '@preact/signals';
import { readTextFile, stat } from '@tauri-apps/plugin-fs';
import { EditorView, minimalSetup } from 'codemirror';

import { gutter } from '@/extensions/gutter';
import { snapshot } from '@/extensions/snapshot';
import { useDatabase } from '@/hooks/useDatabase';
import {
  type Buffer,
  activateBuffer,
  activeTabId,
  addBuffer,
  buffers,
  removeBuffer,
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

type LineEnding = 'LF' | 'CRLF';

interface Status {
  path: string | null;
  line: number;
  column: number;
  encoding: string;
  lineEnding: LineEnding;
}

interface PersistedBuffer {
  id: string;
  path: string | null;
  data?: string;
  baseline: string;
  mtime: number | null;
  size: number | null;
  state?: unknown;
  createdAt: number;
}

const db = useDatabase('buffers');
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
    lineEnding: buffer.state.doc.toString().includes('\r\n') ? 'CRLF' : 'LF',
  };
});

/** 编辑器扩展 */
export const EDITOR_EXTENSIONS: Extension[] = [
  gutter,
  minimalSetup,
  snapshot({
    onUpdate: (view, docChanged) => {
      const id = activeTabId.value;

      if (!id) {
        throw new Error('Editor updated without active buffer');
      }
      updateBuffer(id, { state: view.state });

      if (!docChanged) {
        return;
      }
      const buffer = buffers.value.find(buffer => buffer.id === id);

      if (!buffer) {
        return;
      }
      scheduleBufferSave(buffer);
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

// 新建标签页。path 存在时读取磁盘文件创建，否则创建空白标签页。
async function openTab(path: string | null = null) {
  const id = crypto.randomUUID();
  const buffer: Buffer = {
    id,
    path,
    state: EditorState.create({
      doc: '',
      extensions: EDITOR_EXTENSIONS,
    }),
    baseline: '',
    mtime: null,
    size: null,
    createdAt: Date.now(),
  };

  if (path) {
    const data = await readTextFile(path);
    const fileStat = await stat(path);

    buffer.state = EditorState.create({
      doc: data,
      extensions: EDITOR_EXTENSIONS,
    });
    buffer.baseline = data;
    buffer.mtime = fileStat.mtime?.getTime() ?? null;
    buffer.size = fileStat.size ?? null;
  }

  addBuffer(buffer);
  activateBuffer(id);

  setState(buffer.state);
  await saveBuffer(buffer);
}

async function persistBuffer(buffer: Buffer) {
  await db.put({
    id: buffer.id,
    path: buffer.path,
    data: buffer.state.doc.toString(),
    baseline: buffer.baseline,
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

function scheduleBufferSave(buffer: Buffer) {
  const timer = pendingSaveTimers.get(buffer.id);

  if (timer) {
    clearTimeout(timer);
  }
  pendingSaveTimers.set(
    buffer.id,
    setTimeout(() => {
      pendingSaveTimers.delete(buffer.id);
      void saveBuffer(buffer);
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
  const records = await db.getAll<PersistedBuffer>();

  records.sort((prev, next) => prev.createdAt - next.createdAt);

  for (const record of records) {
    const legacyState = record.state
      ? EditorState.fromJSON(record.state, {
          extensions: EDITOR_EXTENSIONS,
        })
      : null;
    const data = record.data ?? legacyState?.doc.toString() ?? '';
    let documentData = data;
    let baseline = record.baseline;
    let mtime = record.mtime;
    let size = record.size;
    let state = EditorState.create({
      doc: documentData,
      extensions: EDITOR_EXTENSIONS,
    });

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
        }
        const fileStat = await stat(record.path);
        mtime = fileStat.mtime?.getTime() ?? null;
        size = fileStat.size ?? null;
      } catch {
        // 磁盘文件暂时不可用时保留会话内容，避免恢复过程丢稿。
        mtime = null;
        size = null;
      }
      state = EditorState.create({
        doc: documentData,
        extensions: EDITOR_EXTENSIONS,
      });
    }

    addBuffer({
      id: record.id,
      path: record.path,
      state,
      baseline,
      mtime,
      size,
      createdAt: record.createdAt,
    });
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
  const data = buffer.state.doc.toString();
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

  updateBuffer(id, {
    path: filePath,
    baseline: data,
    mtime: fileStat.mtime?.getTime() ?? null,
    size: fileStat.size ?? null,
  });
  await saveBuffer({
    ...buffer,
    path: filePath,
    baseline: data,
    mtime: fileStat.mtime?.getTime() ?? null,
    size: fileStat.size ?? null,
  });
}

export function useEditor() {
  // 初始化 EditorView。
  function init(container: HTMLDivElement) {
    if (useEditor.view) {
      throw new Error('Editor already initialized');
    }
    useEditor.view = new EditorView({
      extensions: EDITOR_EXTENSIONS,
      parent: container,
    });
    const buffer = buffers.value.find(
      buffer => buffer.id === activeTabId.value,
    );

    if (buffer) {
      useEditor.view.setState(buffer.state);
    }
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
