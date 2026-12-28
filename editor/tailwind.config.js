/** Every colour is a CSS custom property, so light and dark are designed separately in index.css. */
export default {
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  darkMode: ["selector", '[data-theme="dark"]'],
  theme: {
    colors: {
      transparent: "transparent", current: "currentColor",
      bg: "var(--color-bg)", surface: "var(--color-surface)", raised: "var(--color-raised)",
      text: "var(--color-text)", muted: "var(--color-muted)", line: "var(--color-line)",
      accent: "var(--color-accent)", "accent-text": "var(--color-accent-text)", "accent-soft": "var(--color-accent-soft)",
      danger: "var(--color-danger)",
    },
    borderRadius: { none: "0", sm: "3px", DEFAULT: "5px", lg: "8px", full: "9999px" },
    fontFamily: {
      sans: ['"Familjen Grotesk Variable"', "Familjen Grotesk Fallback", "sans-serif"],
      mono: ['"Martian Mono"', "ui-monospace", "monospace"],
    },
    fontSize: { xs: ["0.75rem", "1.1rem"], sm: ["0.8125rem", "1.25rem"], base: ["0.9375rem", "1.45rem"], lg: ["1.125rem", "1.5rem"], xl: ["1.375rem", "1.7rem"] },
    extend: { transitionTimingFunction: { out: "cubic-bezier(0.23, 1, 0.32, 1)" } },
  },
};
