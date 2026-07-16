const DATABASE_NAME = 'textend';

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
    request.onerror = () => reject(request.error);
  });
}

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

async function execute<T>(
  name: string,
  mode: IDBTransactionMode,
  operation: (store: IDBObjectStore) => IDBRequest,
): Promise<T> {
  const database = await connect(name);
  const transaction = database.transaction(name, mode);
  const request = operation(transaction.objectStore(name));

  return new Promise<T>((resolve, reject) => {
    transaction.oncomplete = () => resolve(request.result);
    transaction.onerror = () => reject(transaction.error ?? request.error);
    transaction.onabort = () => reject(transaction.error ?? request.error);
  });
}

export function useDatabase(name: string) {
  return {
    get: <T>(key: IDBValidKey) =>
      execute<T | null>(name, 'readonly', store => store.get(key)).then(
        result => result ?? null,
      ),
    put: <T>(value: T) =>
      execute<IDBValidKey>(name, 'readwrite', store => store.put(value)),
    delete: (key: IDBValidKey) =>
      execute<void>(name, 'readwrite', store => store.delete(key)),
    getAll: <T>() => execute<T[]>(name, 'readonly', store => store.getAll()),
    clear: () => execute<void>(name, 'readwrite', store => store.clear()),
  };
}

useDatabase.instance = <IDBDatabase | null>null;
