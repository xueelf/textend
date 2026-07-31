import { useContext, useEffect } from 'preact/hooks';

import { HotkeysContext } from '@/components/hotkeys-provider';

/**
 * 注册组件生命周期内的全局快捷键。
 *
 * @param hotkey - 快捷键字符串，格式为 `Mod-Key`
 * @param handler - 快捷键触发时执行的回调
 */
export function useHotkeys(
  hotkey: string,
  handler: (event: KeyboardEvent) => void,
) {
  const context = useContext(HotkeysContext);

  if (!context) {
    throw new Error('useHotkeys must be used inside HotkeysProvider');
  }

  useEffect(
    () => context.register(hotkey, handler),
    [context, hotkey, handler],
  );
}
