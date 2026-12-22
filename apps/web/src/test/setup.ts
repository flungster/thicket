// jsdom's matchMedia always reports false; ThemeProvider and the responsive
// layout (FE§3 mobile drawer) need something sane. Width queries evaluate
// against a desktop viewport, everything else (e.g. prefers-color-scheme)
// stays false. Guarded so test files running in the node environment still
// load this file.
if (typeof window !== 'undefined') {
  window.matchMedia = (query: string) =>
    ({
      matches: /min-width:\s*(\d+)px/.test(query) ? Number(RegExp.$1) <= 1280 : false,
      media: query,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    }) as unknown as MediaQueryList
}
