export type Language = 'zh-CN' | 'en';

function browserLanguage(): Language {
  const preferred = [...navigator.languages, navigator.language].find((tag) =>
    /^(zh|en)(?:-|$)/i.test(tag),
  );
  return preferred?.toLowerCase().startsWith('zh') ? 'zh-CN' : 'en';
}

const pageLanguage = document.getElementById('root')?.dataset.language;
export const language: Language =
  pageLanguage === 'en' || pageLanguage === 'zh-CN'
    ? pageLanguage
    : browserLanguage();
