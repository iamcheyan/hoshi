const systemTheme = window.matchMedia('(prefers-color-scheme: dark)');
const themes = ['light', 'dark'];
const themeLabels = {zh: '切换颜色主题', en: 'Toggle color theme', ja: 'カラーテーマを切り替える'};
let preferredTheme;
try {
  preferredTheme = [localStorage.getItem('hoshi-theme'), localStorage.getItem('hanashi-theme')]
    .find(value => themes.includes(value));
} catch {}

function applyTheme() {
  const theme = preferredTheme || (systemTheme.matches ? 'dark' : 'light');
  document.documentElement.dataset.theme = theme;
  document.querySelector('meta[name="theme-color"]').content =
    theme === 'dark' ? '#161f25' : '#f7f4eb';
  document.querySelector('#theme')?.setAttribute('aria-pressed', String(theme === 'dark'));
}

applyTheme();
systemTheme.addEventListener('change', applyTheme);
document.addEventListener('DOMContentLoaded', () => {
  applyTheme();
  const button = document.querySelector('#theme');
  const lang = document.documentElement.lang.split('-')[0];
  button.setAttribute('aria-label', themeLabels[lang] || themeLabels.zh);
  button.addEventListener('click', () => {
    preferredTheme = document.documentElement.dataset.theme === 'dark' ? 'light' : 'dark';
    try {
      localStorage.setItem('hoshi-theme', preferredTheme);
    } catch {}
    applyTheme();
  });
});
