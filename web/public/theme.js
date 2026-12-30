// Applies the saved theme before the first paint. Same key and values as
// ThemeService (src/app/core/theme/theme.service.ts), which takes over from here.
(function () {
  try {
    var t = localStorage.getItem('dctri-theme');
    if (t === 'light' || t === 'dark') document.documentElement.setAttribute('data-theme', t);
  } catch (e) {
    // Storage is blocked: follow the system.
  }
})();
