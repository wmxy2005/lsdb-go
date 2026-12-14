import i18n, { type BackendModule } from 'i18next';
import { initReactI18next } from 'react-i18next';
import zhCN from '@/locales/zh-CN.json';

const LOCALE_KEY = 'lsdb-locale';
const SUPPORTED = ['zh-CN', 'en-US'] as const;
export type AppLocale = (typeof SUPPORTED)[number];

function getInitialLocale(): AppLocale {
  try {
    const stored = localStorage.getItem(LOCALE_KEY);
    if (stored === 'zh-CN' || stored === 'en-US') return stored;
  } catch {
    // Use the browser language when storage is unavailable.
  }
  const browser = navigator.language;
  if (browser.startsWith('zh')) return 'zh-CN';
  return 'en-US';
}

const initialLocale = getInitialLocale();
document.documentElement.lang = initialLocale;

// Chinese stays bundled as the offline fallback; English loads only when used.
const localeBackend: BackendModule = {
  type: 'backend',
  init() {},
  read(language, _namespace, callback) {
    if (language !== 'en-US') {
      callback(new Error(`Unsupported locale: ${language}`), null);
      return;
    }
    void import('@/locales/en-US.json').then(
      ({ default: translation }) => callback(null, translation),
      (error: unknown) => callback(error instanceof Error ? error : new Error(String(error)), null),
    );
  },
};

export const i18nReady = i18n.use(localeBackend).use(initReactI18next).init({
  resources: {
    'zh-CN': { translation: zhCN },
  },
  partialBundledLanguages: true,
  supportedLngs: [...SUPPORTED],
  load: 'currentOnly',
  lng: initialLocale,
  fallbackLng: 'zh-CN',
  interpolation: { escapeValue: false },
});

i18n.on('languageChanged', (lng) => {
  try {
    localStorage.setItem(LOCALE_KEY, lng);
  } catch {
    // Language switching still works without persisting the preference.
  }
  document.documentElement.lang = lng;
});

export default i18n;
export { LOCALE_KEY, SUPPORTED };
