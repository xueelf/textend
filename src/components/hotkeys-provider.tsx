import { type ComponentChildren, createContext } from 'preact';
import { useEffect } from 'preact/hooks';

type HotkeyHandler = (event: KeyboardEvent) => void;

interface HotkeysContextValue {
  register: (hotkey: string, handler: HotkeyHandler) => () => void;
}

interface HotkeysProviderProps {
  children: ComponentChildren;
}

export const HotkeysContext = createContext<HotkeysContextValue | null>(null);

const commandModifierNames = ['mod', 'cmd', 'meta'];
const ignoredKeys = ['Unidentified', 'Control', 'Alt', 'Shift', 'Meta'];
const isMacOS = /Mac/.test(navigator.platform);
const registry = new Map<string, HotkeyHandler>();

// 单字符按键统一为小写。
function normalizeKey(key: string) {
  return key.length === 1 ? key.toLowerCase() : key;
}

function normalize(hotkey: string): string {
  const parts = hotkey.split('-');
  const key = parts.pop() ?? '';
  const modifiers = new Set(parts.map(part => part.toLowerCase()));
  const normalizedModifiers: string[] = [];

  if (commandModifierNames.some(name => modifiers.has(name))) {
    normalizedModifiers.push('Mod');
  }
  if (modifiers.has('alt')) {
    normalizedModifiers.push('Alt');
  }
  if (modifiers.has('shift')) {
    normalizedModifiers.push('Shift');
  }
  normalizedModifiers.push(normalizeKey(key));
  return normalizedModifiers.join('-');
}

function getHotkey(event: KeyboardEvent): string | null {
  const { key, ctrlKey, altKey, metaKey, shiftKey } = event;
  const isCommandModifierPressed = isMacOS ? metaKey : ctrlKey;
  const isUnsupportedModifierPressed = isMacOS ? ctrlKey : metaKey;

  if (
    event.defaultPrevented ||
    !key ||
    ignoredKeys.includes(key) ||
    isUnsupportedModifierPressed
  ) {
    return null;
  }
  const modifiers: string[] = [];

  if (isCommandModifierPressed) {
    modifiers.push('Mod');
  }
  if (altKey) {
    modifiers.push('Alt');
  }
  if (shiftKey) {
    modifiers.push('Shift');
  }
  modifiers.push(normalizeKey(key));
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

  if (!hotkey) {
    return;
  }
  const handler = registry.get(hotkey);

  if (!handler) {
    return;
  }
  event.preventDefault();
  handler(event);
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
