import { expect, mock, test } from 'bun:test';

import { useDatabase } from '@/hooks/useDatabase';

interface TestRecord {
  id: IDBValidKey;
}

// 模拟 getAll 所需的最小 IndexedDB 事务。
function createTransaction() {
  const request = {
    result: [],
    error: null,
  } as unknown as IDBRequest<unknown[]>;
  const transaction = {
    error: null,
    oncomplete: null as (() => void) | null,
    onerror: null as (() => void) | null,
    onabort: null as (() => void) | null,
    objectStore: () =>
      ({
        getAll: () => {
          queueMicrotask(() => {
            transaction.oncomplete?.();
          });
          return request;
        },
      }) as unknown as IDBObjectStore,
  };

  return transaction as unknown as IDBTransaction;
}

// 模拟首次建库和对象存储创建。
function createFakeIndexedDatabase() {
  const storeNames = new Set<string>();
  const database = {
    version: 1,
    objectStoreNames: {
      contains: (name: string) => storeNames.has(name),
    },
    createObjectStore: (name: string) => {
      storeNames.add(name);
      return {} as IDBObjectStore;
    },
    transaction: createTransaction,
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
    hasStore: (name: string) => storeNames.has(name),
  };
}

test('creates the first object store with one database open', async () => {
  const originalIndexedDatabase = globalThis.indexedDB;
  const fakeIndexedDatabase = createFakeIndexedDatabase();

  globalThis.indexedDB = fakeIndexedDatabase.factory;
  useDatabase.instance = null;

  try {
    await useDatabase<TestRecord>('buffers').getAll();

    expect(fakeIndexedDatabase.open).toHaveBeenCalledTimes(1);
    expect(fakeIndexedDatabase.hasStore('buffers')).toBe(true);
  } finally {
    useDatabase.instance = null;
    globalThis.indexedDB = originalIndexedDatabase;
  }
});
