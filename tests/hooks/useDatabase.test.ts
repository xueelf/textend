import { expect, mock, test } from 'bun:test';

import { useDatabase } from '@/hooks/useDatabase';

interface TestRecord {
  id: IDBValidKey;
}

interface PutCall {
  value: unknown;
  key: IDBValidKey;
}

// 模拟 getAll 和 put 所需的最小 IndexedDB 事务。
function createTransaction(putCalls: PutCall[]) {
  const transaction = {
    error: null,
    oncomplete: null as (() => void) | null,
    onerror: null as (() => void) | null,
    onabort: null as (() => void) | null,
    objectStore: () => objectStore,
  };
  const complete = <Result>(result: Result) => {
    queueMicrotask(() => {
      transaction.oncomplete?.();
    });
    return { result, error: null } as unknown as IDBRequest<Result>;
  };
  const objectStore = {
    getAll: () => complete([]),
    put: (value: unknown, key: IDBValidKey) => {
      putCalls.push({ value, key });
      return complete(key);
    },
  } as unknown as IDBObjectStore;

  return transaction as unknown as IDBTransaction;
}

// 模拟首次建库和对象存储创建。
function createFakeIndexedDatabase() {
  const storeNames = new Set<string>();
  const putCalls: PutCall[] = [];
  const createObjectStore = mock((name: string) => {
    storeNames.add(name);
    return {} as IDBObjectStore;
  });
  const database = {
    version: 1,
    objectStoreNames: {
      contains: (name: string) => storeNames.has(name),
    },
    createObjectStore,
    transaction: () => createTransaction(putCalls),
    close: () => undefined,
  } as unknown as IDBDatabase;
  const open = mock(() => {
    const request = {
      result: database,
      error: null,
      onupgradeneeded: null as (() => void) | null,
      onsuccess: null as (() => void) | null,
      onerror: null as (() => void) | null,
    };

    queueMicrotask(() => {
      request.onupgradeneeded?.();
      request.onsuccess?.();
    });

    return request as unknown as IDBOpenDBRequest;
  });

  return {
    factory: { open } as unknown as IDBFactory,
    open,
    createObjectStore,
    putCalls,
  };
}

test('rejects an empty object store name', () => {
  expect(() => useDatabase<unknown>('')).toThrow(
    'Object store name cannot be empty',
  );
});

test('creates key-value stores during sequential access', async () => {
  const originalIndexedDatabase = globalThis.indexedDB;
  const fakeIndexedDatabase = createFakeIndexedDatabase();

  globalThis.indexedDB = fakeIndexedDatabase.factory;
  useDatabase.instance = null;

  try {
    await useDatabase<TestRecord>('buffers').getAll();

    expect(fakeIndexedDatabase.open).toHaveBeenCalledTimes(1);
    expect(fakeIndexedDatabase.createObjectStore.mock.calls).toEqual([
      ['buffers'],
    ]);

    await useDatabase<string>('sessions').put('buffer-id', 'current');

    expect(fakeIndexedDatabase.open).toHaveBeenCalledTimes(2);
    expect(fakeIndexedDatabase.createObjectStore.mock.calls).toEqual([
      ['buffers'],
      ['sessions'],
    ]);
    expect(fakeIndexedDatabase.putCalls).toEqual([
      { value: 'buffer-id', key: 'current' },
    ]);
  } finally {
    useDatabase.instance = null;
    globalThis.indexedDB = originalIndexedDatabase;
  }
});
