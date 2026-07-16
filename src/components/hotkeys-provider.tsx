import { type ComponentChildren } from 'preact';
import { useEffect } from 'preact/hooks';

import {
  type HotkeyHandler,
  type HotkeysContextValue,
  HotkeysContext,
} from '@/components/hotkeys-context';

interface HotkeysProviderProps {
  children: ComponentChildren;
}

const registry = new Map<string, HotkeyHandler>();

function normalize(hotkey: string): string {
  const parts = hotkey.split('-');
  const key = parts.pop() ?? '';
  const modifiers = new Set(parts.map(part => part.toLowerCase()));
  const normalizedModifiers: string[] = [];

  if (modifiers.has('mod') || modifiers.has('cmd') || modifiers.has('meta')) {
    normalizedModifiers.push('Mod');
  }
  if (modifiers.has('alt')) {
    normalizedModifiers.push('Alt');
  }
  if (modifiers.has('shift')) {
    normalizedModifiers.push('Shift');
  }
  normalizedModifiers.push(key.length === 1 ? key.toLowerCase() : key);
  return normalizedModifiers.join('-');
}

function getHotkey(event: KeyboardEvent): string | null {
  const { key, ctrlKey, altKey, metaKey, shiftKey } = event;

  if (
    !key ||
    key === 'Unidentified' ||
    key === 'Control' ||
    key === 'Alt' ||
    key === 'Shift' ||
    key === 'Meta'
  ) {
    return null;
  }
  const modifiers: string[] = [];

  if (metaKey || ctrlKey) {
    modifiers.push('Mod');
  }
  if (altKey) {
    modifiers.push('Alt');
  }
  if (shiftKey) {
    modifiers.push('Shift');
  }
  modifiers.push(key.length === 1 ? key.toLowerCase() : key);
  return modifiers.join('-');
}

function register(hotkey: string, handler: HotkeyHandler): () => void {
  const normalizedHotkey = normalize(hotkey);
  registry.set(normalizedHotkey, handler);

  return () => {
    if (registry.get(normalizedHotkey) === handler) {
      registry.delete(normalizedHotkey);
    }
  };
}

function handleKeyDown(event: KeyboardEvent) {
  const hotkey = getHotkey(event);
  const handler = hotkey ? registry.get(hotkey) : null;

  if (handler) {
    event.preventDefault();
    handler(event);
  }
}

export function HotkeysProvider({ children }: HotkeysProviderProps) {
  const contextValue: HotkeysContextValue = { register };

  useEffect(() => {
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, []);

  return (
    <HotkeysContext.Provider value={contextValue}>
      {children}
    </HotkeysContext.Provider>
  );
}
