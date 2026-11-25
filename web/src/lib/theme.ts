import { useEffect, useState } from 'react';

// Light or dark. The visitor picks System (follow the device, the default),
// Light or Dark; the choice is kept on this device. index.html applies it
// before the first paint so the page never flashes the wrong theme; keep the
// two in step (same storage key, same attribute).

export type ThemeChoice = 'system' | 'light' | 'dark';

const KEY = 'flockmas.theme';
const darkQuery = matchMedia('(prefers-color-scheme: dark)');

export function themeChoice(): ThemeChoice {
  const v = localStorage.getItem(KEY);
  return v === 'light' || v === 'dark' ? v : 'system';
}

/** The theme actually showing. */
export function isDark(): boolean {
  return document.documentElement.dataset.theme === 'dark';
}

function apply(choice: ThemeChoice) {
  const dark = choice === 'dark' || (choice === 'system' && darkQuery.matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
}

const listeners = new Set<(c: ThemeChoice) => void>();

export function setThemeChoice(choice: ThemeChoice) {
  if (choice === 'system') localStorage.removeItem(KEY);
  else localStorage.setItem(KEY, choice);
  apply(choice);
  listeners.forEach((l) => l(choice));
}

// Follow the device while on System.
darkQuery.addEventListener('change', () => apply(themeChoice()));

/** The current choice, kept in sync across every toggle on the page. */
export function useThemeChoice(): [ThemeChoice, (c: ThemeChoice) => void] {
  const [choice, setChoice] = useState(themeChoice);
  useEffect(() => {
    listeners.add(setChoice);
    return () => { listeners.delete(setChoice); };
  }, []);
  return [choice, setThemeChoice];
}
