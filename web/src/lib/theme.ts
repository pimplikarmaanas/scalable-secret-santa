import { useEffect, useState } from 'react';

export type ThemeChoice = 'system' | 'light' | 'dark';

// index.html reads the same key and attribute before first paint; keep them in step.
const KEY = 'flockmas.theme';
const darkQuery = matchMedia('(prefers-color-scheme: dark)');

export function themeChoice(): ThemeChoice {
  const v = localStorage.getItem(KEY);
  return v === 'light' || v === 'dark' ? v : 'system';
}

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

darkQuery.addEventListener('change', () => apply(themeChoice()));

export function useThemeChoice(): [ThemeChoice, (c: ThemeChoice) => void] {
  const [choice, setChoice] = useState(themeChoice);
  useEffect(() => {
    listeners.add(setChoice);
    return () => { listeners.delete(setChoice); };
  }, []);
  return [choice, setThemeChoice];
}
