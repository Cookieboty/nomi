import { createContext } from 'react';

export interface BotConfirmDockContextValue {
  hosted: boolean;
  setChatHost: (el: HTMLDivElement | null) => void;
}

export const BotConfirmDockContext = createContext<BotConfirmDockContextValue | null>(null);
