import type { Config } from 'tailwindcss'

// Design tokens: specs/frontend.md §4 — these are the only allowed colors.
export default {
  darkMode: 'class',
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      colors: {
        bg: 'rgb(var(--c-bg) / <alpha-value>)',
        'bg-subtle': 'rgb(var(--c-bg-subtle) / <alpha-value>)',
        raised: 'rgb(var(--c-raised) / <alpha-value>)',
        well: 'rgb(var(--c-well) / <alpha-value>)',
        'bg-hover': 'rgb(var(--c-bg-hover) / <alpha-value>)',
        border: 'rgb(var(--c-border) / <alpha-value>)',
        'border-strong': 'rgb(var(--c-border-strong) / <alpha-value>)',
        text: 'rgb(var(--c-text) / <alpha-value>)',
        'text-muted': 'rgb(var(--c-text-muted) / <alpha-value>)',
        accent: 'rgb(var(--c-accent) / <alpha-value>)',
        'accent-soft': 'rgb(var(--c-accent-soft) / <alpha-value>)',
        'on-accent': 'rgb(var(--c-on-accent) / <alpha-value>)',
        warn: 'rgb(var(--c-warn) / <alpha-value>)',
        'warn-soft': 'rgb(var(--c-warn-soft) / <alpha-value>)',
        danger: 'rgb(var(--c-danger) / <alpha-value>)',
        scrim: 'rgb(var(--c-scrim) / var(--scrim-strength))',
      },
      fontFamily: {
        sans: [
          'ui-sans-serif',
          'system-ui',
          '-apple-system',
          'Segoe UI',
          'Roboto',
          'Helvetica Neue',
          'Arial',
          'sans-serif',
        ],
        mono: ['ui-monospace', 'SFMono-Regular', 'Menlo', 'monospace'],
      },
      borderRadius: {
        control: '8px',
        menu: '12px',
        dialog: '14px',
        surface: '14px',
      },
      boxShadow: {
        // Floating surfaces only (FE§4); the value comes from the theme.
        float: 'var(--shadow-float)',
      },
    },
  },
  plugins: [],
} satisfies Config
