import { createContext } from 'preact';

export type HotkeyHandler = (event: KeyboardEvent) => void;

export interface HotkeysContextValue {
  register: (hotkey: string, handler: HotkeyHandler) => () => void;
}

export const HotkeysContext = createContext<HotkeysContextValue | null>(null);
