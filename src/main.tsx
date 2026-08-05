import { listen } from '@tauri-apps/api/event';
import { exit } from '@tauri-apps/plugin-process';
import { render } from 'preact';

import App from './App';

import { flushBuffers, restoreBuffers, useEditor } from '@/hooks';

const parent = document.getElementById('app');

if (!parent) {
  throw new Error('Parent element "#app" is not found');
}
// 调试数据库结构时取消注释，启动前关闭其它 textend 实例。
/*
await new Promise<void>((resolve, reject) => {
  const request = indexedDB.deleteDatabase('textend');

  request.onsuccess = () => resolve();
  request.onerror = () =>
    reject(request.error ?? new Error('Failed to delete database'));
  request.onblocked = () =>
    reject(new Error('Close other app windows before deleting database'));
});
*/
await listen('app-exit-requested', async () => {
  await flushBuffers();
  await exit(0);
});
await listen('window-close-requested', async () => {
  await useEditor().closeWindow();
});
await restoreBuffers();
render(<App />, parent);
