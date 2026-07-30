const DATABASE_NAME = 'textend';

interface DatabaseRecord {
  id: IDBValidKey;
}

// 打开数据库，升级时创建缺少的 object store。
function openDatabase(version?: number, name?: string): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open(DATABASE_NAME, version);

    request.onupgradeneeded = () => {
      if (!name) {
        return;
      }
      const database = request.result;

      if (!database.objectStoreNames.contains(name)) {
        database.createObjectStore(name, { keyPath: 'id' });
      }
    };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () =>
      reject(request.error ?? new Error('Failed to open database'));
  });
}

// 复用数据库连接，object store 不存在时升级版本后重开。
async function connect(name: string): Promise<IDBDatabase> {
  const instance = useDatabase.instance;

  if (instance?.objectStoreNames.contains(name)) {
    return instance;
  }

  const currentDatabase = instance ?? (await openDatabase());

  if (currentDatabase.objectStoreNames.contains(name)) {
    useDatabase.instance = currentDatabase;
    return currentDatabase;
  }

  const version = Math.max(Date.now(), currentDatabase.version + 1);
  currentDatabase.close();
  const database = await openDatabase(version, name);

  useDatabase.instance = database;
  return database;
}

// transaction 提交成功后再返回结果。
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
 * 访问指定 object store。
 *
 * @param name - 非空的 object store 名称
 * @returns 数据读写方法
 */
export function useDatabase<RecordType extends DatabaseRecord>(name: string) {
  return {
    get: async (key: IDBValidKey): Promise<RecordType | null> => {
      const result = await execute<RecordType | undefined>(
        name,
        'readonly',
        store => store.get(key),
      );

      return result ?? null;
    },
    put: (value: RecordType) =>
      execute<IDBValidKey>(name, 'readwrite', store => store.put(value)),
    delete: (key: IDBValidKey): Promise<void> =>
      execute<undefined>(name, 'readwrite', store => store.delete(key)),
    getAll: () =>
      execute<RecordType[]>(name, 'readonly', store => store.getAll()),
    clear: (): Promise<void> =>
      execute<undefined>(name, 'readwrite', store => store.clear()),
  };
}

useDatabase.instance = <IDBDatabase | null>null;
