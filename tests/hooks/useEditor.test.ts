import { beforeEach, describe, expect, mock, test } from 'bun:test';

import { type Transaction, EditorState } from '@codemirror/state';
import { type ViewUpdate, EditorView } from '@codemirror/view';
import { signal } from '@preact/signals';

import { lineEndings } from '@/extensions/line-endings';
import {
  type Buffer,
  activateBuffer,
  addBuffer,
  buffers,
  removeBuffer,
  updateBuffer,
} from '@/stores/editor';

interface StoredSelectionRange {
  anchor: number;
  head: number;
}

interface StoredSelection {
  ranges: StoredSelectionRange[];
  main: number;
}

interface StoredBuffer {
  id: string;
  path: string | null;
  data: string;
  selection: StoredSelection;
  baseline: string;
  fallbackLineEnding: 'LF' | 'CRLF' | 'CR';
  mtime: number | null;
  size: number | null;
}

interface StoredSession {
  activeTabId: string;
  orderedTabIds: string[];
}

interface FileWatcher {
  callback: () => Promise<void>;
  unwatch: ReturnType<typeof mock>;
}

let dialogResult = 'Cancel';
let savePath: string | null = null;
let storedBuffers: StoredBuffer[] = [];
let storedSession: StoredSession | null = null;
const fileWatchers = new Map<string, FileWatcher>();

const messageDialog = mock(async () => dialogResult);
const openDialog = mock(async () => null);
const saveDialog = mock(async () => savePath);
const pathExists = mock(async () => true);
const readTextFile = mock(async () => '');
const statFile = mock(async () => ({ mtime: new Date(0), size: 5 }));
const watchFile = mock(async (path: string, callback: () => Promise<void>) => {
  const unwatch = mock(() => {
    fileWatchers.delete(path);
  });

  fileWatchers.set(path, { callback, unwatch });
  return unwatch;
});
const writeTextFile = mock(async () => undefined);
const hideWindow = mock(async () => undefined);
const clearBufferRecords = mock(async () => undefined);
const deleteBufferRecord = mock(async () => undefined);
const putBufferRecord = mock(async (record: StoredBuffer, key: IDBValidKey) => {
  if (record.id !== key) {
    throw new Error('Buffer key does not match record ID');
  }
  return key;
});
const getSessionRecord = mock(async () => storedSession);
const putSessionRecord = mock(
  async (session: StoredSession, key: IDBValidKey) => {
    storedSession = session;
    return key;
  },
);

mock.module('@tauri-apps/api/window', () => ({
  getCurrentWindow: () => ({ hide: hideWindow }),
}));

mock.module('@tauri-apps/plugin-dialog', () => ({
  message: messageDialog,
  open: openDialog,
  save: saveDialog,
}));

mock.module('@tauri-apps/plugin-fs', () => ({
  exists: pathExists,
  readTextFile,
  stat: statFile,
  watch: watchFile,
  writeTextFile,
}));

mock.module('@/hooks/useDatabase', () => ({
  useDatabase: (name: string) =>
    name === 'buffers'
      ? {
          get: async () => null,
          put: putBufferRecord,
          delete: deleteBufferRecord,
          getAll: async () => storedBuffers,
          clear: clearBufferRecords,
        }
      : {
          get: getSessionRecord,
          put: putSessionRecord,
          delete: async () => undefined,
          getAll: async () => [],
          clear: async () => undefined,
        },
}));

const { flushBuffers, restoreBuffers, useEditor } =
  await import('@/hooks/useEditor');

// 创建带换行信息的测试状态。
function createState(data = '') {
  const parsed = lineEndings.parse(data);

  return EditorState.create({
    doc: parsed.doc,
    extensions: [lineEndings, parsed.extension],
  });
}

// 创建可恢复的文件 session。
function createStoredBuffer(data: string, baseline: string): StoredBuffer {
  return {
    id: crypto.randomUUID(),
    path: '/tmp/draft.txt',
    data,
    selection: {
      ranges: [{ anchor: 0, head: 0 }],
      main: 0,
    },
    baseline,
    fallbackLineEnding: 'LF',
    mtime: 0,
    size: 5,
  };
}

// 创建目标标签和保持激活的备用标签。
function createBuffers(
  isDirty: boolean,
  path: string | null = '/tmp/draft.txt',
) {
  const data = 'draft';
  const baseline = isDirty ? 'saved' : data;
  const targetState = createState(data);
  const activeState = createState();
  const target: Buffer = {
    id: crypto.randomUUID(),
    path,
    state: signal(targetState),
    baseline,
    baselineDoc:
      baseline === data ? targetState.doc : lineEndings.parse(baseline).doc,
    isDirty,
    isMissing: false,
    mtime: 0,
    size: 5,
  };
  const active: Buffer = {
    id: crypto.randomUUID(),
    path: null,
    state: signal(activeState),
    baseline: '',
    baselineDoc: activeState.doc,
    isDirty: false,
    isMissing: false,
    mtime: null,
    size: null,
  };

  addBuffer(target);
  addBuffer(active);
  activateBuffer(active.id);
  return target;
}

// 创建测试标签。
function createBuffer(data: string): Buffer {
  const state = createState(data);

  return {
    id: crypto.randomUUID(),
    path: null,
    state: signal(state),
    baseline: data,
    baselineDoc: state.doc,
    isDirty: false,
    isMissing: false,
    mtime: null,
    size: null,
  };
}

// 创建可手动结束的测试 Promise。
function createDeferred<Value>() {
  let resolve: (value: Value) => void = () => {
    throw new Error('Deferred Promise is not initialized');
  };
  const promise = new Promise<Value>(finish => {
    resolve = finish;
  });

  return { promise, resolve };
}

// 检查目标 buffer 是否仍然存在。
function hasBuffer(id: string) {
  return buffers.peek().some(buffer => buffer.id === id);
}

// 触发 EditorState 中注册的 update listener。
function dispatchTransaction(transaction: Transaction) {
  const update = <ViewUpdate>(<unknown>{
    view: { state: transaction.state },
    transactions: [transaction],
    docChanged: transaction.docChanged,
    selectionSet: transaction.selection !== undefined,
  });

  for (const listener of transaction.state.facet(EditorView.updateListener)) {
    listener(update);
  }
}

// 模拟 Tauri 发送文件变化事件。
async function notifyFileChange(path: string) {
  const watcher = fileWatchers.get(path) ?? null;

  if (!watcher) {
    throw new Error(`File watcher for ${path} not found`);
  }
  await watcher.callback();
}

beforeEach(() => {
  for (const buffer of buffers.peek()) {
    removeBuffer(buffer.id);
  }
  activateBuffer(null);
  dialogResult = 'Cancel';
  savePath = null;
  storedBuffers = [];
  storedSession = null;
  fileWatchers.clear();
  mock.clearAllMocks();
});

describe('restoreBuffers', () => {
  test('reads a changed file once when the session is clean', async () => {
    const storedBuffer = createStoredBuffer('saved', 'saved');

    storedBuffers = [storedBuffer];
    storedSession = {
      activeTabId: storedBuffer.id,
      orderedTabIds: [storedBuffer.id],
    };
    statFile.mockResolvedValueOnce({ mtime: new Date(1), size: 7 });
    readTextFile.mockResolvedValueOnce('changed');

    await restoreBuffers();

    expect(statFile).toHaveBeenCalledTimes(1);
    expect(readTextFile).toHaveBeenCalledTimes(1);
    expect(watchFile).toHaveBeenCalledWith(
      storedBuffer.path,
      expect.any(Function),
      { delayMs: 300 },
    );
    expect(buffers.peek()[0]?.state.peek().doc.toString()).toBe('changed');
    expect(buffers.peek()[0]?.isDirty).toBe(false);
  });

  test('keeps a dirty session and accepts the changed disk baseline', async () => {
    const storedBuffer = createStoredBuffer('draft', 'saved');

    storedBuffers = [storedBuffer];
    storedSession = {
      activeTabId: storedBuffer.id,
      orderedTabIds: [storedBuffer.id],
    };
    statFile.mockResolvedValueOnce({ mtime: new Date(1), size: 7 });
    readTextFile.mockResolvedValueOnce('external');
    dialogResult = 'Keep Changes';

    await restoreBuffers();

    expect(statFile).toHaveBeenCalledTimes(1);
    expect(readTextFile).toHaveBeenCalledTimes(1);
    expect(watchFile).toHaveBeenCalledWith(
      storedBuffer.path,
      expect.any(Function),
      { delayMs: 300 },
    );
    expect(buffers.peek()[0]?.state.peek().doc.toString()).toBe('draft');
    expect(buffers.peek()[0]).toMatchObject({
      baseline: 'external',
      isDirty: true,
      mtime: 1,
      size: 7,
    });
    expect(messageDialog).toHaveBeenCalledWith(
      '"draft.txt" has changed on disk. Reload it and discard your unsaved changes?',
      {
        title: 'File Changed',
        kind: 'warning',
        buttons: { ok: 'Reload', cancel: 'Keep Changes' },
      },
    );
  });

  test('reloads changed disk text over a dirty session after confirmation', async () => {
    const storedBuffer = createStoredBuffer('draft', 'saved');

    storedBuffers = [storedBuffer];
    storedSession = {
      activeTabId: storedBuffer.id,
      orderedTabIds: [storedBuffer.id],
    };
    statFile.mockResolvedValueOnce({ mtime: new Date(1), size: 8 });
    readTextFile.mockResolvedValueOnce('external');
    dialogResult = 'Reload';

    await restoreBuffers();

    expect(buffers.peek()[0]?.state.peek().doc.toString()).toBe('external');
    expect(buffers.peek()[0]).toMatchObject({
      baseline: 'external',
      isDirty: false,
      mtime: 1,
      size: 8,
    });
  });

  test('marks a dirty session clean when disk text already matches', async () => {
    const storedBuffer = createStoredBuffer('draft', 'saved');

    storedBuffers = [storedBuffer];
    storedSession = {
      activeTabId: storedBuffer.id,
      orderedTabIds: [storedBuffer.id],
    };
    statFile.mockResolvedValueOnce({ mtime: new Date(1), size: 5 });
    readTextFile.mockResolvedValueOnce('draft');

    await restoreBuffers();

    expect(buffers.peek()[0]?.state.peek().doc.toString()).toBe('draft');
    expect(buffers.peek()[0]).toMatchObject({
      baseline: 'draft',
      isDirty: false,
      mtime: 1,
      size: 5,
    });
    expect(messageDialog).not.toHaveBeenCalled();
  });

  test('restores tab order, active tab, and selection', async () => {
    const firstBuffer = createStoredBuffer('first', 'first');
    const secondBuffer = {
      ...createStoredBuffer('second', 'second'),
      selection: {
        ranges: [{ anchor: 2, head: 4 }],
        main: 0,
      },
    };

    storedBuffers = [firstBuffer, secondBuffer];
    storedSession = {
      activeTabId: secondBuffer.id,
      orderedTabIds: [secondBuffer.id, firstBuffer.id],
    };

    await restoreBuffers();

    const restoredBuffer = buffers
      .peek()
      .find(buffer => buffer.id === secondBuffer.id);

    expect(buffers.peek().map(buffer => buffer.id)).toEqual(
      storedSession.orderedTabIds,
    );
    expect(useEditor().activeTabId.peek()).toBe(secondBuffer.id);
    expect(restoredBuffer?.state.peek().selection.main.anchor).toBe(2);
    expect(restoredBuffer?.state.peek().selection.main.head).toBe(4);
  });

  test('keeps a restored selection inside a shortened file', async () => {
    const storedBuffer = {
      ...createStoredBuffer('saved', 'saved'),
      selection: {
        ranges: [{ anchor: 5, head: 5 }],
        main: 0,
      },
    };

    storedBuffers = [storedBuffer];
    storedSession = {
      activeTabId: storedBuffer.id,
      orderedTabIds: [storedBuffer.id],
    };
    statFile.mockResolvedValueOnce({ mtime: new Date(1), size: 1 });
    readTextFile.mockResolvedValueOnce('x');

    await restoreBuffers();

    expect(buffers.peek()[0]?.state.peek().selection.main.head).toBe(1);
  });

  test('marks a restored file missing when its path no longer exists', async () => {
    const storedBuffer = createStoredBuffer('saved', 'saved');

    storedBuffers = [storedBuffer];
    storedSession = {
      activeTabId: storedBuffer.id,
      orderedTabIds: [storedBuffer.id],
    };
    statFile.mockRejectedValueOnce('not found');
    pathExists.mockResolvedValueOnce(false);

    await restoreBuffers();

    expect(buffers.peek()[0]).toMatchObject({
      path: storedBuffer.path,
      isMissing: true,
    });
    expect(useEditor().tabs.value[0]?.isMissing).toBe(true);
    expect(watchFile).not.toHaveBeenCalled();
  });

  test('does not mark a restored file missing after another access error', async () => {
    const storedBuffer = createStoredBuffer('saved', 'saved');

    storedBuffers = [storedBuffer];
    storedSession = {
      activeTabId: storedBuffer.id,
      orderedTabIds: [storedBuffer.id],
    };
    statFile.mockRejectedValueOnce('permission denied');

    await restoreBuffers();

    expect(buffers.peek()[0]?.isMissing).toBe(false);
  });
});

describe('flushBuffers', () => {
  test('saves every current buffer before exit', async () => {
    const activeBuffer = createBuffers(false);
    const state = activeBuffer.state.peek().update({
      selection: { anchor: 2, head: 4 },
    }).state;

    activeBuffer.state.value = state;
    activateBuffer(activeBuffer.id);
    const orderedTabIds = buffers.peek().map(buffer => buffer.id);

    await flushBuffers();

    expect(putBufferRecord.mock.calls.map(([record]) => record.id)).toEqual(
      orderedTabIds,
    );
    expect(putBufferRecord.mock.calls.map(([, key]) => key)).toEqual(
      orderedTabIds,
    );
    expect(putBufferRecord.mock.calls[0]?.[0]).not.toHaveProperty('isDirty');
    expect(
      putBufferRecord.mock.calls.find(
        ([record]) => record.id === activeBuffer.id,
      )?.[0],
    ).toMatchObject({
      selection: {
        ranges: [{ anchor: 2, head: 4 }],
        main: 0,
      },
    });
    expect(putBufferRecord.mock.calls[0]?.[0]).not.toHaveProperty('isActive');
    expect(putSessionRecord).toHaveBeenLastCalledWith(
      {
        activeTabId: activeBuffer.id,
        orderedTabIds,
      },
      'current',
    );
  });
});

describe('editor updates', () => {
  test('keeps high-frequency state changes out of tab metadata', async () => {
    const editor = useEditor();

    await editor.openTab();
    const originalSerialize = lineEndings.serialize;
    const serialize = mock(originalSerialize);

    lineEndings.serialize = serialize;

    try {
      const [buffer = null] = buffers.peek();

      if (!buffer) {
        throw new Error('Test buffer not found');
      }
      const state = buffer.state;

      dispatchTransaction(
        state.peek().update({ changes: { from: 0, insert: 'a' } }),
      );

      expect(serialize).not.toHaveBeenCalled();
      expect(editor.tabs.value[0]?.isModified).toBe(true);

      const dirtyTabs = editor.tabs.value;

      dispatchTransaction(
        state.peek().update({ changes: { from: 1, insert: 'b' } }),
      );
      expect(editor.tabs.value).toBe(dirtyTabs);
      expect(serialize).not.toHaveBeenCalled();

      dispatchTransaction(state.peek().update({ selection: { anchor: 2 } }));
      expect(editor.status.value.column).toBe(3);
      expect(editor.tabs.value).toBe(dirtyTabs);

      dispatchTransaction(state.peek().update({ changes: { from: 0, to: 2 } }));
      expect(serialize).toHaveBeenCalledTimes(1);
      expect(editor.tabs.value[0]?.isModified).toBe(false);
    } finally {
      lineEndings.serialize = originalSerialize;
      await flushBuffers();
    }
  });
});

describe('external file changes', () => {
  test('marks a buffer missing when its watched path no longer exists', async () => {
    const editor = useEditor();

    readTextFile.mockResolvedValueOnce('saved');
    await editor.openTab('/tmp/draft.txt');

    readTextFile.mockRejectedValueOnce('not found');
    pathExists.mockResolvedValueOnce(false);
    await notifyFileChange('/tmp/draft.txt');

    expect(buffers.peek()[0]?.isMissing).toBe(true);
    expect(editor.tabs.value[0]?.isMissing).toBe(true);
  });

  test('does not mark a buffer missing after another read error', async () => {
    const editor = useEditor();

    readTextFile.mockResolvedValueOnce('saved');
    await editor.openTab('/tmp/draft.txt');

    readTextFile.mockRejectedValueOnce('permission denied');
    await notifyFileChange('/tmp/draft.txt');

    expect(buffers.peek()[0]?.isMissing).toBe(false);
  });

  test('clears the missing state when the watched file returns', async () => {
    const editor = useEditor();

    readTextFile.mockResolvedValueOnce('saved');
    await editor.openTab('/tmp/draft.txt');
    const id = editor.activeTabId.peek();

    if (!id) {
      throw new Error('Expected an active buffer');
    }
    updateBuffer(id, { isMissing: true });
    readTextFile.mockResolvedValueOnce('saved');
    statFile.mockResolvedValueOnce({ mtime: new Date(2), size: 5 });
    await notifyFileChange('/tmp/draft.txt');

    expect(buffers.peek()[0]).toMatchObject({
      isMissing: false,
      mtime: 2,
      size: 5,
    });
  });

  test('preserves edits made while the watched file is being read', async () => {
    const editor = useEditor();

    readTextFile.mockResolvedValueOnce('saved');
    await editor.openTab('/tmp/draft.txt');
    const [buffer = null] = buffers.peek();
    const diskRead = createDeferred<string>();

    if (!buffer) {
      throw new Error('Test buffer not found');
    }
    dialogResult = 'Keep Changes';
    readTextFile.mockImplementationOnce(async () => {
      return await diskRead.promise;
    });
    statFile.mockResolvedValueOnce({ mtime: new Date(2), size: 8 });
    const diskChange = notifyFileChange('/tmp/draft.txt');

    dispatchTransaction(
      buffer.state.peek().update({ changes: { from: 5, insert: ' draft' } }),
    );
    diskRead.resolve('external');
    await diskChange;

    const currentBuffer =
      buffers.peek().find(current => current.id === buffer.id) ?? null;

    expect(currentBuffer?.state.peek().doc.toString()).toBe('saved draft');
    expect(currentBuffer).toMatchObject({
      baseline: 'external',
      isDirty: true,
      mtime: 2,
      size: 8,
    });
    expect(messageDialog).toHaveBeenCalledTimes(1);
  });

  test('stops a pending disk update after the tab closes', async () => {
    const editor = useEditor();

    readTextFile.mockResolvedValueOnce('saved');
    await editor.openTab('/tmp/draft.txt');
    const id = editor.activeTabId.peek();
    const diskRead = createDeferred<string>();

    if (!id) {
      throw new Error('Expected an active buffer');
    }
    readTextFile.mockImplementationOnce(async () => {
      return await diskRead.promise;
    });
    statFile.mockResolvedValueOnce({ mtime: new Date(2), size: 8 });
    const diskChange = notifyFileChange('/tmp/draft.txt');

    mock.clearAllMocks();
    await editor.closeTab(id);
    diskRead.resolve('external');
    await diskChange;

    expect(
      putBufferRecord.mock.calls.some(([record]) => record.id === id),
    ).toBe(false);
  });

  test('reloads a clean background buffer without switching tabs', async () => {
    const editor = useEditor();

    readTextFile.mockResolvedValueOnce('saved');
    await editor.openTab('/tmp/draft.txt');
    const targetId = editor.activeTabId.peek();

    await editor.openTab();
    const activeId = editor.activeTabId.peek();

    readTextFile.mockResolvedValueOnce('changed\r\ntext');
    statFile.mockResolvedValueOnce({ mtime: new Date(2), size: 13 });
    await notifyFileChange('/tmp/draft.txt');

    const target =
      buffers.peek().find(buffer => buffer.id === targetId) ?? null;

    if (!target) {
      throw new Error('Test buffer not found');
    }
    expect(editor.activeTabId.peek()).toBe(activeId);
    expect(lineEndings.serialize(target.state.peek())).toBe('changed\r\ntext');
    expect(target).toMatchObject({
      baseline: 'changed\r\ntext',
      isDirty: false,
      mtime: 2,
      size: 13,
    });
    expect(messageDialog).not.toHaveBeenCalled();
  });

  test('updates the EditorView when the clean buffer is active', async () => {
    const editor = useEditor();
    const setState = mock(() => undefined);

    readTextFile.mockResolvedValueOnce('saved');
    await editor.openTab('/tmp/draft.txt');
    useEditor.view = <EditorView>(<unknown>{ setState });

    try {
      readTextFile.mockResolvedValueOnce('changed');
      statFile.mockResolvedValueOnce({ mtime: new Date(2), size: 7 });
      await notifyFileChange('/tmp/draft.txt');

      const [buffer = null] = buffers.peek();

      expect(setState).toHaveBeenCalledWith(buffer?.state.peek());
    } finally {
      useEditor.view = null;
    }
  });

  test('keeps local edits and accepts the new disk baseline', async () => {
    const editor = useEditor();

    readTextFile.mockResolvedValueOnce('saved');
    await editor.openTab('/tmp/draft.txt');

    const [buffer = null] = buffers.peek();

    if (!buffer) {
      throw new Error('Test buffer not found');
    }
    dispatchTransaction(
      buffer.state.peek().update({ changes: { from: 5, insert: ' draft' } }),
    );
    const localState = buffer.state.peek();

    dialogResult = 'Keep Changes';
    readTextFile.mockResolvedValueOnce('external');
    statFile.mockResolvedValueOnce({ mtime: new Date(2), size: 8 });
    await notifyFileChange('/tmp/draft.txt');

    const currentBuffer =
      buffers.peek().find(current => current.id === buffer.id) ?? null;

    expect(currentBuffer?.state.peek()).toBe(localState);
    expect(currentBuffer).toMatchObject({
      baseline: 'external',
      isDirty: true,
      mtime: 2,
      size: 8,
    });
    expect(messageDialog).toHaveBeenCalledWith(
      '"draft.txt" has changed on disk. Reload it and discard your unsaved changes?',
      {
        title: 'File Changed',
        kind: 'warning',
        buttons: { ok: 'Reload', cancel: 'Keep Changes' },
      },
    );
  });

  test('reloads a dirty buffer after confirmation', async () => {
    const editor = useEditor();

    readTextFile.mockResolvedValueOnce('saved');
    await editor.openTab('/tmp/draft.txt');

    const [buffer = null] = buffers.peek();

    if (!buffer) {
      throw new Error('Test buffer not found');
    }
    dispatchTransaction(
      buffer.state.peek().update({ changes: { from: 5, insert: ' draft' } }),
    );

    dialogResult = 'Reload';
    readTextFile.mockResolvedValueOnce('external');
    statFile.mockResolvedValueOnce({ mtime: new Date(2), size: 8 });
    await notifyFileChange('/tmp/draft.txt');

    const currentBuffer =
      buffers.peek().find(current => current.id === buffer.id) ?? null;

    expect(currentBuffer?.state.peek().doc.toString()).toBe('external');
    expect(currentBuffer).toMatchObject({
      baseline: 'external',
      isDirty: false,
      mtime: 2,
      size: 8,
    });
  });

  test('accepts matching disk text without replacing editor state', async () => {
    const editor = useEditor();

    readTextFile.mockResolvedValueOnce('saved');
    await editor.openTab('/tmp/draft.txt');

    const [buffer = null] = buffers.peek();

    if (!buffer) {
      throw new Error('Test buffer not found');
    }
    dispatchTransaction(
      buffer.state
        .peek()
        .update({ changes: { from: 0, to: 5, insert: 'same' } }),
    );
    const localState = buffer.state.peek();

    readTextFile.mockResolvedValueOnce('same');
    statFile.mockResolvedValueOnce({ mtime: new Date(2), size: 4 });
    await notifyFileChange('/tmp/draft.txt');

    expect(buffer.state.peek()).toBe(localState);
    expect(buffers.peek()[0]).toMatchObject({
      baseline: 'same',
      isDirty: false,
      mtime: 2,
      size: 4,
    });
    expect(messageDialog).not.toHaveBeenCalled();
  });

  test('stops watching a file when its tab closes', async () => {
    const editor = useEditor();

    readTextFile.mockResolvedValueOnce('saved');
    await editor.openTab('/tmp/draft.txt');

    const watcher = fileWatchers.get('/tmp/draft.txt') ?? null;
    const id = editor.activeTabId.peek();

    await editor.closeTab(id);

    expect(watcher?.unwatch).toHaveBeenCalledTimes(1);
    expect(fileWatchers.has('/tmp/draft.txt')).toBe(false);
  });
});

describe('useEditor.openTab', () => {
  test('does not add another tab when the active tab is an empty Untitled', async () => {
    createBuffers(false);
    const activeId = useEditor().activeTabId.peek();

    await useEditor().openTab();

    expect(buffers.peek()).toHaveLength(2);
    expect(useEditor().activeTabId.peek()).toBe(activeId);
    expect(putBufferRecord).not.toHaveBeenCalled();
  });

  test('adds a tab when only a background tab is an empty Untitled', async () => {
    const activeBuffer = createBuffers(false);

    activateBuffer(activeBuffer.id);
    await useEditor().openTab();

    const newBuffer = buffers.peek().at(-1);

    expect(buffers.peek()).toHaveLength(3);
    expect(useEditor().activeTabId.peek()).toBe(newBuffer?.id ?? null);
    expect(newBuffer?.path).toBeNull();
    expect(newBuffer?.state.peek().doc.length).toBe(0);
  });

  test('adds a tab when the active Untitled contains whitespace', async () => {
    createBuffers(false);
    const activeBuffer = buffers.peek().at(-1);

    if (!activeBuffer) {
      throw new Error('Expected an active buffer');
    }
    activeBuffer.state.value = createState(' ');

    await useEditor().openTab();

    expect(buffers.peek()).toHaveLength(3);
    expect(useEditor().activeTabId.peek()).toBe(
      buffers.peek().at(-1)?.id ?? null,
    );
  });

  test('switches to a file that is already open', async () => {
    const target = createBuffers(false);

    await useEditor().openTab('/tmp/draft.txt');

    expect(buffers.peek()).toHaveLength(2);
    expect(useEditor().activeTabId.peek()).toBe(target.id);
    expect(putSessionRecord).toHaveBeenLastCalledWith(
      {
        activeTabId: target.id,
        orderedTabIds: buffers.peek().map(buffer => buffer.id),
      },
      'current',
    );
    expect(readTextFile).not.toHaveBeenCalled();
    expect(statFile).not.toHaveBeenCalled();
  });

  test('reuses the active pristine blank tab', async () => {
    createBuffers(false);
    const blankId = useEditor().activeTabId.peek();
    const blankBuffer =
      buffers.peek().find(buffer => buffer.id === blankId) ?? null;
    const setState = mock(() => undefined);

    if (!blankBuffer) {
      throw new Error('Expected an active blank buffer');
    }
    useEditor.view = <EditorView>(<unknown>{
      state: blankBuffer.state.peek(),
      setState,
      focus: mock(() => undefined),
    });

    readTextFile.mockResolvedValueOnce('opened');
    statFile.mockResolvedValueOnce({ mtime: new Date(2), size: 6 });

    try {
      await useEditor().openTab('/tmp/opened.txt');

      const openedBuffer = buffers.peek().find(buffer => buffer.id === blankId);

      expect(buffers.peek()).toHaveLength(2);
      expect(openedBuffer?.path).toBe('/tmp/opened.txt');
      expect(openedBuffer?.state.peek().doc.toString()).toBe('opened');
      expect(setState).toHaveBeenCalledWith(openedBuffer?.state.peek());
      expect(readTextFile).toHaveBeenCalledTimes(1);
      expect(statFile).toHaveBeenCalledTimes(1);
    } finally {
      useEditor.view = null;
    }
  });

  test('does not reuse another blank tab selected while a file loads', async () => {
    createBuffers(false);
    const originalBlankId = useEditor().activeTabId.peek();
    const anotherBlank = createBuffer('');
    let resolveRead: (data: string) => void = () => undefined;

    readTextFile.mockImplementationOnce(
      async () =>
        await new Promise<string>(resolve => {
          resolveRead = resolve;
        }),
    );
    const opening = useEditor().openTab('/tmp/opened.txt');

    addBuffer(anotherBlank);
    activateBuffer(anotherBlank.id);
    resolveRead('opened');
    await opening;

    const openedBuffer = buffers
      .peek()
      .find(buffer => buffer.id === originalBlankId);

    expect(openedBuffer?.path).toBe('/tmp/opened.txt');
    expect(useEditor().activeTabId.peek()).toBe(originalBlankId);
    expect(buffers.peek()).toHaveLength(3);
  });

  test('keeps the current tab when opening a file fails', async () => {
    createBuffers(false);
    const activeId = useEditor().activeTabId.peek();

    readTextFile.mockRejectedValueOnce('permission denied');

    await useEditor().openTab('/tmp/blocked.txt');

    expect(buffers.peek()).toHaveLength(2);
    expect(useEditor().activeTabId.peek()).toBe(activeId);
    expect(messageDialog).toHaveBeenCalledWith(
      'Could not open "blocked.txt".\n\npermission denied',
      { title: 'Failed to Open', kind: 'error' },
    );
  });
});

describe('useEditor.saveFile', () => {
  test('focuses an open save target without writing or closing tabs', async () => {
    savePath = '/tmp/draft.txt';
    const target = createBuffers(true);
    const openBuffers = buffers.peek();
    const sourceId = useEditor().activeTabId.peek();

    expect(await useEditor().saveFile(sourceId)).toBe(false);
    expect(buffers.peek()).toBe(openBuffers);
    expect(useEditor().activeTabId.peek()).toBe(target.id);
    expect(writeTextFile).not.toHaveBeenCalled();
    expect(statFile).not.toHaveBeenCalled();
    expect(watchFile).not.toHaveBeenCalled();
    expect(putBufferRecord).not.toHaveBeenCalled();
    expect(messageDialog).toHaveBeenCalledWith('"draft.txt" is already open.', {
      title: 'File Already Open',
      kind: 'warning',
    });
    expect(putSessionRecord).toHaveBeenLastCalledWith(
      {
        activeTabId: target.id,
        orderedTabIds: openBuffers.map(buffer => buffer.id),
      },
      'current',
    );
  });

  test('starts watching after saving an untitled buffer', async () => {
    savePath = '/tmp/saved.txt';
    const target = createBuffers(true, null);

    expect(await useEditor().saveFile(target.id)).toBe(true);
    expect(watchFile).toHaveBeenCalledWith(savePath, expect.any(Function), {
      delayMs: 300,
    });
  });

  test('clears the missing state after recreating the file', async () => {
    const target = createBuffers(true);

    updateBuffer(target.id, { isMissing: true });

    expect(await useEditor().saveFile(target.id)).toBe(true);
    expect(
      buffers.peek().find(buffer => buffer.id === target.id)?.isMissing,
    ).toBe(false);
  });

  test('keeps the buffer dirty when saving fails', async () => {
    savePath = '/tmp/failed.txt';
    const target = createBuffers(true, null);

    writeTextFile.mockRejectedValueOnce('disk full');

    expect(await useEditor().saveFile(target.id)).toBe(false);
    expect(
      buffers.peek().find(buffer => buffer.id === target.id)?.isDirty,
    ).toBe(true);
    expect(
      buffers.peek().find(buffer => buffer.id === target.id)?.baseline,
    ).toBe('saved');
    expect(messageDialog).toHaveBeenCalledWith(
      'Could not save "failed.txt".\n\ndisk full',
      { title: 'Failed to Save', kind: 'error' },
    );
  });
});

describe('useEditor.switchTab', () => {
  test('only focuses when the active state is already mounted', async () => {
    const target = createBuffer('draft');
    const setState = mock(() => undefined);
    const focus = mock(() => undefined);

    addBuffer(target);
    activateBuffer(target.id);
    useEditor.view = <EditorView>(<unknown>{
      state: target.state.peek(),
      setState,
      focus,
    });

    try {
      await useEditor().switchTab(target.id);

      expect(focus).toHaveBeenCalledTimes(1);
      expect(setState).not.toHaveBeenCalled();
      expect(putSessionRecord).not.toHaveBeenCalled();
    } finally {
      useEditor.view = null;
    }
  });
});

describe('useEditor.moveTab', () => {
  test('moves tabs in both directions and persists their order', async () => {
    const firstBuffer = createBuffer('first');
    const secondBuffer = createBuffer('second');
    const thirdBuffer = createBuffer('third');
    const editor = useEditor();

    addBuffer(firstBuffer);
    addBuffer(secondBuffer);
    addBuffer(thirdBuffer);
    activateBuffer(secondBuffer.id);

    await editor.moveTab(thirdBuffer.id, firstBuffer.id, 'before');
    expect(buffers.peek().map(buffer => buffer.id)).toEqual([
      thirdBuffer.id,
      firstBuffer.id,
      secondBuffer.id,
    ]);

    await editor.moveTab(thirdBuffer.id, secondBuffer.id, 'after');
    const orderedTabIds = buffers.peek().map(buffer => buffer.id);

    expect(orderedTabIds).toEqual([
      firstBuffer.id,
      secondBuffer.id,
      thirdBuffer.id,
    ]);
    expect(editor.activeTabId.peek()).toBe(secondBuffer.id);
    expect(putSessionRecord).toHaveBeenLastCalledWith(
      {
        activeTabId: secondBuffer.id,
        orderedTabIds,
      },
      'current',
    );
  });
});

describe('useEditor.closeTab', () => {
  test('closes a clean tab without prompting', async () => {
    const target = createBuffers(false);
    const activeTabId = useEditor().activeTabId.peek();

    if (!activeTabId) {
      throw new Error('Expected an active tab');
    }

    await useEditor().closeTab(target.id);

    expect(messageDialog).not.toHaveBeenCalled();
    expect(deleteBufferRecord).toHaveBeenCalledWith(target.id);
    expect(hasBuffer(target.id)).toBe(false);
    expect(putSessionRecord).toHaveBeenLastCalledWith(
      {
        activeTabId,
        orderedTabIds: [activeTabId],
      },
      'current',
    );
  });

  test('keeps a dirty tab when closing is cancelled', async () => {
    const target = createBuffers(true);

    await useEditor().closeTab(target.id);

    expect(deleteBufferRecord).not.toHaveBeenCalled();
    expect(hasBuffer(target.id)).toBe(true);
  });

  test('discards a dirty tab after confirmation', async () => {
    dialogResult = "Don't Save";
    const target = createBuffers(true);

    await useEditor().closeTab(target.id);

    expect(writeTextFile).not.toHaveBeenCalled();
    expect(deleteBufferRecord).toHaveBeenCalledWith(target.id);
    expect(hasBuffer(target.id)).toBe(false);
  });

  test('saves a dirty tab before closing', async () => {
    dialogResult = 'Save';
    const target = createBuffers(true);

    await useEditor().closeTab(target.id);

    expect(writeTextFile).toHaveBeenCalledWith('/tmp/draft.txt', 'draft');
    expect(deleteBufferRecord).toHaveBeenCalledWith(target.id);
    expect(hasBuffer(target.id)).toBe(false);
  });

  test('keeps an untitled tab when Save As is cancelled', async () => {
    dialogResult = 'Save';
    const target = createBuffers(true, null);

    await useEditor().closeTab(target.id);

    expect(saveDialog).toHaveBeenCalled();
    expect(writeTextFile).not.toHaveBeenCalled();
    expect(deleteBufferRecord).not.toHaveBeenCalled();
    expect(hasBuffer(target.id)).toBe(true);
  });

  test('saves an untitled tab once before closing', async () => {
    dialogResult = 'Save';
    savePath = '/tmp/draft.txt';
    const target = createBuffers(true, null);

    await useEditor().closeTab(target.id);

    expect(writeTextFile).toHaveBeenCalledTimes(1);
    expect(writeTextFile).toHaveBeenCalledWith('/tmp/draft.txt', 'draft');
    expect(deleteBufferRecord).toHaveBeenCalledWith(target.id);
    expect(hasBuffer(target.id)).toBe(false);
  });

  test('keeps a dirty tab when saving fails', async () => {
    dialogResult = 'Save';
    writeTextFile.mockRejectedValueOnce('disk full');
    const target = createBuffers(true);

    await useEditor().closeTab(target.id);

    expect(messageDialog).toHaveBeenLastCalledWith(
      'Could not save "draft.txt".\n\ndisk full',
      { title: 'Failed to Save', kind: 'error' },
    );
    expect(deleteBufferRecord).not.toHaveBeenCalled();
    expect(hasBuffer(target.id)).toBe(true);
  });

  test('activates the right neighbor after closing the active tab', async () => {
    const firstBuffer = createBuffer('first');
    const secondBuffer = createBuffer('second');
    const thirdBuffer = createBuffer('third');

    addBuffer(firstBuffer);
    addBuffer(secondBuffer);
    addBuffer(thirdBuffer);
    activateBuffer(firstBuffer.id);

    await useEditor().closeTab(firstBuffer.id);

    expect(useEditor().activeTabId.peek()).toBe(secondBuffer.id);
  });

  test('activates the left neighbor after closing the last tab', async () => {
    const firstBuffer = createBuffer('first');
    const secondBuffer = createBuffer('second');
    const thirdBuffer = createBuffer('third');

    addBuffer(firstBuffer);
    addBuffer(secondBuffer);
    addBuffer(thirdBuffer);
    activateBuffer(thirdBuffer.id);

    await useEditor().closeTab(thirdBuffer.id);

    expect(useEditor().activeTabId.peek()).toBe(secondBuffer.id);
  });
});

describe('useEditor.closeWindow', () => {
  test('replaces clean tabs with a blank tab before hiding', async () => {
    const target = createBuffers(false);
    const closedIds = buffers.peek().map(buffer => buffer.id);

    await useEditor().closeWindow();

    const [blankBuffer = null] = buffers.peek();

    expect(clearBufferRecords).toHaveBeenCalledTimes(1);
    expect(closedIds.every(id => !hasBuffer(id))).toBe(true);
    expect(buffers.peek()).toHaveLength(1);
    expect(blankBuffer?.path).toBeNull();
    expect(blankBuffer?.state.peek().doc.length).toBe(0);
    expect(hasBuffer(target.id)).toBe(false);
    expect(hideWindow).toHaveBeenCalledTimes(1);
  });

  test('keeps the window open when a dirty tab close is cancelled', async () => {
    const target = createBuffers(true);

    await useEditor().closeWindow();

    expect(clearBufferRecords).not.toHaveBeenCalled();
    expect(hasBuffer(target.id)).toBe(true);
    expect(hideWindow).not.toHaveBeenCalled();
  });

  test('discards multiple dirty tabs together', async () => {
    dialogResult = 'Discard All';
    const firstBuffer = createBuffers(true);
    const secondBuffer = {
      ...createBuffer('second draft'),
      path: '/tmp/second.txt',
      baseline: 'second saved',
      baselineDoc: lineEndings.parse('second saved').doc,
      isDirty: true,
    };

    addBuffer(secondBuffer);
    await useEditor().closeWindow();

    expect(messageDialog).toHaveBeenCalledTimes(1);
    expect(writeTextFile).not.toHaveBeenCalled();
    expect(hasBuffer(firstBuffer.id)).toBe(false);
    expect(hasBuffer(secondBuffer.id)).toBe(false);
    expect(hideWindow).toHaveBeenCalledTimes(1);
  });

  test('does not remove tabs when reviewing changes is cancelled', async () => {
    const firstBuffer = createBuffers(true);
    const secondBuffer = {
      ...createBuffer('second draft'),
      path: '/tmp/second.txt',
      baseline: 'second saved',
      baselineDoc: lineEndings.parse('second saved').doc,
      isDirty: true,
    };

    addBuffer(secondBuffer);
    messageDialog.mockResolvedValueOnce('Review Changes');
    messageDialog.mockResolvedValueOnce('Save');
    messageDialog.mockResolvedValueOnce('Cancel');

    await useEditor().closeWindow();

    expect(writeTextFile).toHaveBeenCalledWith('/tmp/draft.txt', 'draft');
    expect(
      buffers.peek().find(buffer => buffer.id === firstBuffer.id)?.isDirty,
    ).toBe(false);
    expect(
      buffers.peek().find(buffer => buffer.id === secondBuffer.id)?.isDirty,
    ).toBe(true);
    expect(hasBuffer(firstBuffer.id)).toBe(true);
    expect(hasBuffer(secondBuffer.id)).toBe(true);
    expect(clearBufferRecords).not.toHaveBeenCalled();
    expect(hideWindow).not.toHaveBeenCalled();
  });
});
