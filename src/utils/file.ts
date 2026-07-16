import { open, save } from '@tauri-apps/plugin-dialog';
import { readTextFile, stat, writeTextFile } from '@tauri-apps/plugin-fs';

import { type Buffer } from '@/stores/editor';

/**
 * 检查 buffer 对应的磁盘文件是否发生变化。
 *
 * @param buffer - 当前文件 buffer
 * @returns 文件变更时返回新内容，未变更时返回 null
 */
export async function checkFileChanged(buffer: Buffer): Promise<string | null> {
  if (!buffer.path) {
    return null;
  }
  const fileStat = await stat(buffer.path);
  const currentMtime = fileStat.mtime?.getTime() ?? null;
  const currentSize = fileStat.size ?? null;

  if (currentMtime !== buffer.mtime || currentSize !== buffer.size) {
    return await readTextFile(buffer.path);
  }
  return null;
}

/**
 * 弹出系统文件选择器。
 * 取消时返回 null。
 *
 * @returns 文件路径，取消时为 null
 */
export async function pickFile(): Promise<string | null> {
  const selected = await open({ multiple: false, directory: false });

  return typeof selected === 'string' ? selected : null;
}

/**
 * 将文本写入磁盘。
 *
 * @param path - 文件路径
 * @param data - 要写入的内容
 */
export async function writeFile(path: string, data: string): Promise<void> {
  await writeTextFile(path, data);
}

/**
 * 弹出另存为对话框，写出到选定路径。
 * 取消时返回 null。
 *
 * @param data - 要写入的内容
 * @returns 选择的保存路径，取消时为 null
 */
export async function pickSaveFile(data: string): Promise<string | null> {
  const path = await save();

  if (!path) {
    return null;
  }
  await writeTextFile(path, data);

  return path;
}
