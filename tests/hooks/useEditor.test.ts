import { beforeEach, describe, expect, mock, test } from 'bun:test';

import { EditorState } from '@codemirror/state';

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
  createdAt: number;
}

let dialogResult = 'Cancel';
let savePath: string | null = null;
let storedBuffers: StoredBuffer[] = [];
let storedActiveBufferId: string | null = null;

const messageDialog = mock(async () => dialogResult);
const openDialog = mock(async () => null);
const saveDialog = mock(async () => savePath);
const readTextFile = mock(async () => '');
const statFile = mock(async () => ({ mtime: new Date(0), size: 5 }));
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
const getSessionRecord = mock(async () => storedActiveBufferId);
const putSessionRecord = mock(
  async (activeBufferId: string, key: IDBValidKey) => {
    storedActiveBufferId = activeBufferId;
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
  readTextFile,
  stat: statFile,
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
    createdAt: 0,
  };
}

// 创建目标标签和保持激活的备用标签。
function createBuffers(
  isDirty: boolean,
  path: string | null = '/tmp/draft.txt',
) {
  const target: Buffer = {
    id: crypto.randomUUID(),
    path,
    state: createState('draft'),
    baseline: isDirty ? 'saved' : 'draft',
    isDirty,
    mtime: 0,
    size: 5,
    createdAt: 0,
  };
  const active: Buffer = {
    id: crypto.randomUUID(),
    path: null,
    state: createState(),
    baseline: '',
    isDirty: false,
    mtime: null,
    size: null,
    createdAt: 1,
  };

  addBuffer(target);
  addBuffer(active);
  activateBuffer(active.id);
  return target;
}

// 创建指定顺序的标签。
function createBuffer(data: string, createdAt: number): Buffer {
  return {
    id: crypto.randomUUID(),
    path: null,
    state: createState(data),
    baseline: data,
    isDirty: false,
    mtime: null,
    size: null,
    createdAt,
  };
}

// 检查目标 buffer 是否仍然存在。
function hasBuffer(id: string) {
  return buffers.peek().some(buffer => buffer.id === id);
}

beforeEach(() => {
  for (const buffer of buffers.peek()) {
    removeBuffer(buffer.id);
  }
  activateBuffer(null);
  dialogResult = 'Cancel';
  savePath = null;
  storedBuffers = [];
  storedActiveBufferId = null;
  mock.clearAllMocks();
});

describe('restoreBuffers', () => {
  test('reads a changed file once when the session is clean', async () => {
    const storedBuffer = createStoredBuffer('saved', 'saved');

    storedBuffers = [storedBuffer];
    storedActiveBufferId = storedBuffer.id;
    statFile.mockResolvedValueOnce({ mtime: new Date(1), size: 7 });
    readTextFile.mockResolvedValueOnce('changed');

    await restoreBuffers();

    expect(statFile).toHaveBeenCalledTimes(1);
    expect(readTextFile).toHaveBeenCalledTimes(1);
    expect(buffers.peek()[0]?.state.doc.toString()).toBe('changed');
    expect(buffers.peek()[0]?.isDirty).toBe(false);
  });

  test('does not read a changed file over a dirty session', async () => {
    const storedBuffer = createStoredBuffer('draft', 'saved');

    storedBuffers = [storedBuffer];
    storedActiveBufferId = storedBuffer.id;
    statFile.mockResolvedValueOnce({ mtime: new Date(1), size: 7 });

    await restoreBuffers();

    expect(statFile).toHaveBeenCalledTimes(1);
    expect(readTextFile).not.toHaveBeenCalled();
    expect(buffers.peek()[0]?.state.doc.toString()).toBe('draft');
    expect(buffers.peek()[0]?.isDirty).toBe(true);
  });

  test('restores the active tab and selection', async () => {
    const firstBuffer = {
      ...createStoredBuffer('first', 'first'),
      createdAt: 0,
    };
    const secondBuffer = {
      ...createStoredBuffer('second', 'second'),
      selection: {
        ranges: [{ anchor: 2, head: 4 }],
        main: 0,
      },
      createdAt: 1,
    };

    storedBuffers = [firstBuffer, secondBuffer];
    storedActiveBufferId = secondBuffer.id;

    await restoreBuffers();

    const restoredBuffer = buffers
      .peek()
      .find(buffer => buffer.id === secondBuffer.id);

    expect(useEditor().activeTabId.peek()).toBe(secondBuffer.id);
    expect(restoredBuffer?.state.selection.main.anchor).toBe(2);
    expect(restoredBuffer?.state.selection.main.head).toBe(4);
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
    storedActiveBufferId = storedBuffer.id;
    statFile.mockResolvedValueOnce({ mtime: new Date(1), size: 1 });
    readTextFile.mockResolvedValueOnce('x');

    await restoreBuffers();

    expect(buffers.peek()[0]?.state.selection.main.head).toBe(1);
  });
});

describe('flushBuffers', () => {
  test('saves every current buffer before exit', async () => {
    const activeBuffer = createBuffers(false);
    const state = activeBuffer.state.update({
      selection: { anchor: 2, head: 4 },
    }).state;

    updateBuffer(activeBuffer.id, { state });
    activateBuffer(activeBuffer.id);
    const bufferIds = buffers.peek().map(buffer => buffer.id);

    await flushBuffers();

    expect(putBufferRecord.mock.calls.map(([record]) => record.id)).toEqual(
      bufferIds,
    );
    expect(putBufferRecord.mock.calls.map(([, key]) => key)).toEqual(bufferIds);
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
      activeBuffer.id,
      'current',
    );
  });
});

describe('useEditor.openTab', () => {
  test('does not add another tab when the active tab is pristine blank', async () => {
    createBuffers(false);
    const activeId = useEditor().activeTabId.peek();

    await useEditor().openTab();

    expect(buffers.peek()).toHaveLength(2);
    expect(useEditor().activeTabId.peek()).toBe(activeId);
    expect(putBufferRecord).not.toHaveBeenCalled();
  });

  test('switches to a file that is already open', async () => {
    const target = createBuffers(false);

    await useEditor().openTab('/tmp/draft.txt');

    expect(buffers.peek()).toHaveLength(2);
    expect(useEditor().activeTabId.peek()).toBe(target.id);
    expect(putSessionRecord).toHaveBeenLastCalledWith(target.id, 'current');
    expect(readTextFile).not.toHaveBeenCalled();
    expect(statFile).not.toHaveBeenCalled();
  });

  test('reuses the active pristine blank tab', async () => {
    createBuffers(false);
    const blankId = useEditor().activeTabId.peek();

    readTextFile.mockResolvedValueOnce('opened');
    statFile.mockResolvedValueOnce({ mtime: new Date(2), size: 6 });

    await useEditor().openTab('/tmp/opened.txt');

    const openedBuffer = buffers.peek().find(buffer => buffer.id === blankId);

    expect(buffers.peek()).toHaveLength(2);
    expect(openedBuffer?.path).toBe('/tmp/opened.txt');
    expect(openedBuffer?.state.doc.toString()).toBe('opened');
    expect(readTextFile).toHaveBeenCalledTimes(1);
    expect(statFile).toHaveBeenCalledTimes(1);
  });

  test('does not reuse another blank tab selected while a file loads', async () => {
    createBuffers(false);
    const originalBlankId = useEditor().activeTabId.peek();
    const anotherBlank = createBuffer('', 2);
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

describe('useEditor.closeTab', () => {
  test('closes a clean tab without prompting', async () => {
    const target = createBuffers(false);

    await useEditor().closeTab(target.id);

    expect(messageDialog).not.toHaveBeenCalled();
    expect(deleteBufferRecord).toHaveBeenCalledWith(target.id);
    expect(hasBuffer(target.id)).toBe(false);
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
    const firstBuffer = createBuffer('first', 0);
    const secondBuffer = createBuffer('second', 1);
    const thirdBuffer = createBuffer('third', 2);

    addBuffer(firstBuffer);
    addBuffer(secondBuffer);
    addBuffer(thirdBuffer);
    activateBuffer(firstBuffer.id);

    await useEditor().closeTab(firstBuffer.id);

    expect(useEditor().activeTabId.peek()).toBe(secondBuffer.id);
  });

  test('activates the left neighbor after closing the last tab', async () => {
    const firstBuffer = createBuffer('first', 0);
    const secondBuffer = createBuffer('second', 1);
    const thirdBuffer = createBuffer('third', 2);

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
    expect(blankBuffer?.state.doc.length).toBe(0);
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
      ...createBuffer('second draft', 2),
      path: '/tmp/second.txt',
      baseline: 'second saved',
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
      ...createBuffer('second draft', 2),
      path: '/tmp/second.txt',
      baseline: 'second saved',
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
