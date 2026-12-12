import { create } from 'zustand';
import { persist } from 'zustand/middleware';

type Language = 'ko' | 'en';

interface UISettings {
  // Theme
  theme: 'light' | 'dark';

  // General
  language: Language;
}

interface SettingsStore extends UISettings {
  // UI Actions
  setTheme: (theme: 'light' | 'dark') => void;
  setLanguage: (lang: Language) => void;

  resetToDefaults: () => void;
}

const defaultUISettings: UISettings = {
  theme: 'dark',
  language: 'ko',
};

const defaultSettings = defaultUISettings;

export const useSettingsStore = create<SettingsStore>()(
  persist(
    (set) => ({
      ...defaultSettings,

      setTheme: (theme) => set({ theme }),

      setLanguage: (lang) => set({ language: lang }),

      resetToDefaults: () => set(defaultSettings),
    }),
    {
      name: 'cohesion-settings',
    }
  )
);
