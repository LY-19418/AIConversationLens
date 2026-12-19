/**
 * 最小内存版 IndexedDB（仅覆盖扩展队列用到的能力）。
 *
 * 目的：让 flushQueue 的「入队 → 取批 → 发送 → 写结果」完整执行链能在 node 下跑，
 * 而不引入 fake-indexeddb 等 devDependency。
 * 只实现 open/createObjectStore/transaction/put/get/getAll/delete/clear 与事务事件。
 */

interface MemoryStoreData {
  readonly name: string;
  readonly keyPath: string;
  readonly data: Map<string, unknown>;
}

class MemoryRequest<T> {
  result!: T;
  onsuccess: ((event: Event) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  onupgradeneeded: ((event: Event) => void) | null = null;
}

function fireEvent(): Event {
  return {} as Event;
}

class MemoryTransaction {
  oncomplete: (() => void) | null = null;
  onerror: (() => void) | null = null;
  onabort: (() => void) | null = null;
  private pending = 0;
  private finished = false;

  constructor(private readonly database: MemoryDatabase) {}

  objectStore(name: string): IDBObjectStore {
    const store = this.database.store(name);
    if (!store) throw new Error(`MEMORY_IDB_NO_STORE:${name}`);
    const tx = this;

    const api = {
      put(value: Record<string, unknown>) {
        const request = new MemoryRequest<unknown>();
        const key = String(value[store.keyPath]);
        store.data.set(key, structuredClone(value));
        tx.track(request, value);
        return request;
      },
      get(key: string) {
        const request = new MemoryRequest<unknown>();
        tx.track(request, () => store.data.get(String(key)));
        return request;
      },
      getAll() {
        const request = new MemoryRequest<unknown[]>();
        tx.track(request, () => Array.from(store.data.values()).map((item) => structuredClone(item)));
        return request;
      },
      delete(key: string) {
        const request = new MemoryRequest<undefined>();
        store.data.delete(String(key));
        tx.track(request, undefined);
        return request;
      },
      clear() {
        const request = new MemoryRequest<undefined>();
        store.data.clear();
        tx.track(request, undefined);
        return request;
      },
      createIndex() {
        return {};
      },
    };

    return api as unknown as IDBObjectStore;
  }

  private track<T>(request: MemoryRequest<T>, produce: (() => T) | T): void {
    this.pending += 1;
    setTimeout(() => {
      request.result = typeof produce === 'function' ? (produce as () => T)() : produce;
      request.onsuccess?.(fireEvent());
      this.pending -= 1;
      if (this.pending === 0) this.finish();
    }, 0);
  }

  private finish(): void {
    if (this.finished) return;
    this.finished = true;
    setTimeout(() => this.oncomplete?.(), 0);
  }
}

class MemoryDatabase {
  private readonly stores = new Map<string, MemoryStoreData>();
  readonly objectStoreNames: DOMStringList;

  constructor() {
    const stores = this.stores;
    this.objectStoreNames = {
      contains: (name: string) => stores.has(name),
      item: (index: number) => Array.from(stores.keys())[index] ?? null,
      get length() {
        return stores.size;
      },
      [Symbol.iterator]: function* () {
        yield* stores.keys();
      },
    } as unknown as DOMStringList;
  }

  store(name: string): MemoryStoreData | undefined {
    return this.stores.get(name);
  }

  createObjectStore(name: string, options?: IDBObjectStoreParameters): IDBObjectStore {
    const keyPath = typeof options?.keyPath === 'string' ? options.keyPath : 'id';
    this.stores.set(name, { name, keyPath, data: new Map() });
    return { createIndex: () => ({}) } as unknown as IDBObjectStore;
  }

  transaction(name: string): IDBTransaction {
    if (!this.stores.has(name)) throw new Error(`MEMORY_IDB_NO_STORE:${name}`);
    return new MemoryTransaction(this) as unknown as IDBTransaction;
  }
}

/** 装到 globalThis.indexedDB；在第一次调用 openQueueDb 之前执行即可。 */
export function installMemoryIndexedDb(): void {
  const factory = {
    open(name: string, version?: number): IDBOpenDBRequest {
      const request = new MemoryRequest<MemoryDatabase>();
      const database = new MemoryDatabase();
      setTimeout(() => {
        request.result = database;
        request.onupgradeneeded?.(fireEvent());
        request.onsuccess?.(fireEvent());
      }, 0);
      void name;
      void version;
      return request as unknown as IDBOpenDBRequest;
    },
    deleteDatabase(): IDBOpenDBRequest {
      const request = new MemoryRequest<undefined>();
      setTimeout(() => request.onsuccess?.(fireEvent()), 0);
      return request as unknown as IDBOpenDBRequest;
    },
  };

  (globalThis as { indexedDB?: IDBFactory }).indexedDB = factory as unknown as IDBFactory;
}
