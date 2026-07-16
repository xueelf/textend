/**
 * 将字节数格式化为可读的字符串。
 *
 * @param bytes - 字节数
 * @returns 带单位的字符串
 */
export function formatBytes(bytes: number): string {
  if (bytes < 1024) {
    return `${bytes} B`;
  }
  if (bytes < 1024 ** 2) {
    return `${(bytes / 1024).toFixed(1)} KB`;
  }
  if (bytes < 1024 ** 3) {
    return `${(bytes / 1024 ** 2).toFixed(1)} MB`;
  }
  return `${(bytes / 1024 ** 3).toFixed(1)} GB`;
}

/**
 * 从文件路径中提取文件名。
 *
 * @param path - 文件路径
 * @returns 文件名
 */
export function getFilename(path: string): string {
  const segments = path.split(/[/\\]/);

  return segments.at(-1) ?? 'Untitled';
}
