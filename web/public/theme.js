// Applies the saved theme before first paint (light is the default). Kept in sync with src/lib/theme.ts.
try {
  if (localStorage.getItem('shop-assist:theme') === 'dark') {
    document.documentElement.dataset.theme = 'dark'
    document.querySelector('meta[name="theme-color"]').setAttribute('content', '#131a35')
  }
} catch {
  // Storage may be blocked; the default theme stays.
}
