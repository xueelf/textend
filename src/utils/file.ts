import { open, save } from '@tauri-apps/plugin-dialog';
import { writeTextFile } from '@tauri-apps/plugin-fs';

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
 * 弹出另存为对话框。
 * 取消时返回 null。
 *
 * @returns 选择的保存路径，取消时为 null
 */
export async function pickSaveFile(): Promise<string | null> {
  return (await save()) ?? null;
}
