const DATABASE_NAME = 'textend';

// 打开 IndexedDB，建库或升级时补上对象存储
function openDatabase(name: string, version?: number): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open(DATABASE_NAME, version);

    request.onupgradeneeded = () => {
      const database = request.result;

      if (!database.objectStoreNames.contains(name)) {
        database.createObjectStore(name);
      }
    };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () =>
      reject(request.error ?? new Error('Failed to open database'));
  });
}

// 复用 IndexedDB 连接，对象存储不存在时升级版本随后重开
async function connect(name: string): Promise<IDBDatabase> {
  const instance = useDatabase.instance;

  if (instance?.objectStoreNames.contains(name)) {
    return instance;
  }
  const currentDatabase = instance ?? (await openDatabase(name));

  if (currentDatabase.objectStoreNames.contains(name)) {
    useDatabase.instance = currentDatabase;
    return currentDatabase;
  }
  const version = currentDatabase.version + 1;
  currentDatabase.close();
  const database = await openDatabase(name, version);

  useDatabase.instance = database;
  return database;
}

// 事务提交成功后再返回结果
async function execute<T>(
  name: string,
  mode: IDBTransactionMode,
  operation: (store: IDBObjectStore) => IDBRequest<T>,
): Promise<T> {
  const database = await connect(name);
  const transaction = database.transaction(name, mode);
  const request = operation(transaction.objectStore(name));

  return new Promise<T>((resolve, reject) => {
    const rejectTransaction = () =>
      reject(
        transaction.error ??
          request.error ??
          new Error('Database transaction failed'),
      );

    transaction.oncomplete = () => resolve(request.result);
    transaction.onerror = rejectTransaction;
    transaction.onabort = rejectTransaction;
  });
}

/**
 * 访问指定对象存储。
 *
 * @param name - 非空的对象存储名称
 * @returns 数据读写方法
 */
export function useDatabase<Value>(name: string) {
  if (!name) {
    throw new Error('Object store name cannot be empty');
  }
  return {
    get: async (key: IDBValidKey): Promise<Value | null> => {
      const result = await execute<Value | undefined>(name, 'readonly', store =>
        store.get(key),
      );

      return result ?? null;
    },
    put: (value: Value, key: IDBValidKey) =>
      execute<IDBValidKey>(name, 'readwrite', store => store.put(value, key)),
    delete: (key: IDBValidKey): Promise<void> =>
      execute<undefined>(name, 'readwrite', store => store.delete(key)),
    getAll: () => execute<Value[]>(name, 'readonly', store => store.getAll()),
    clear: (): Promise<void> =>
      execute<undefined>(name, 'readwrite', store => store.clear()),
  };
}

useDatabase.instance = <IDBDatabase | null>null;
