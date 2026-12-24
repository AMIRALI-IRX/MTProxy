/** @type {import('tailwindcss').Config} */
// OBSIDIAN BLUE — Quantum Control UI
// The slate scale is remapped onto the obsidian-blue system so every page
// (written against slate/brand utilities) inherits the identity:
//   slate-950 #050914 main bg · slate-900 #0C172B card · slate-800 #1A3152 border
//   slate-400 #8193B2 secondary text · slate-100 light page bg (pale blue)
// Light theme is the coordinated pale-blue counterpart, not the old grey.
export default {
  darkMode: 'class',
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      fontFamily: {
        sans: ['Vazirmatn', 'system-ui', '-apple-system', 'Segoe UI', 'Roboto', 'Tahoma', 'Arial', 'sans-serif'],
      },
      colors: {
        brand: {
          50: '#EDF3FF', 100: '#D9E6FF', 200: '#B3CCFF', 300: '#84AEFF',
          400: '#5B93FF', 500: '#398BFF', 600: '#2563FF', 700: '#1B4BD8',
          800: '#173DA8', 900: '#122E7A',
        },
        slate: {
          50: '#F2F7FF', 100: '#E6EEFC', 200: '#CFDEF6', 300: '#A9C2E8',
          400: '#8193B2', 500: '#61779C', 600: '#43597E', 700: '#2B4166',
          800: '#1A3152', 900: '#0C172B', 950: '#050914',
        },
        obsidian: {
          bg: '#050914', bg2: '#080F20', sidebar: '#091225', card: '#0C172B',
          elevated: '#101F38', border: '#1A3152',
        },
        electric: '#398BFF',
        polar: '#22D3EE',
        quantum: '#6366F1',
        ultraviolet: '#8B5CF6',
        // Semantic accents pinned to the palette (danger = rose, not plain red)
        red: { 500: '#F43F5E', 600: '#E11D48', 700: '#BE123C' },
        emerald: { 500: '#10B981' },
        amber: { 500: '#F59E0B' },
        sky: { 500: '#398BFF' },
        violet: { 500: '#8B5CF6' },
      },
      backgroundImage: {
        'brand-gradient': 'linear-gradient(120deg, #2563FF 0%, #398BFF 55%, #22D3EE 130%)',
        'brand-gradient-soft': 'linear-gradient(120deg, rgba(37,99,255,.16), rgba(57,139,255,.12) 55%, rgba(34,211,238,.10))',
        'quantum-gradient': 'linear-gradient(120deg, #6366F1, #8B5CF6)',
      },
      boxShadow: {
        card: '0 1px 2px rgba(5,20,50,.05), 0 12px 32px -16px rgba(10,40,110,.18)',
        'card-dark': '0 1px 0 rgba(120,170,255,.05) inset, 0 18px 40px -20px rgba(0,0,0,.65)',
        glow: '0 6px 22px -6px rgba(37,99,255,.55), 0 2px 8px -2px rgba(34,211,238,.35)',
        pop: '0 24px 64px -16px rgba(2,8,30,.45), 0 4px 16px -4px rgba(2,8,30,.25)',
      },
      keyframes: {
        dialogIn: {
          from: { opacity: '0', transform: 'translateY(8px) scale(.99)' },
          to: { opacity: '1', transform: 'none' },
        },
        fadeUp: {
          from: { opacity: '0', transform: 'translateY(10px)' },
          to: { opacity: '1', transform: 'none' },
        },
        shimmer: {
          from: { backgroundPosition: '200% 0' },
          to: { backgroundPosition: '-200% 0' },
        },
        orbitPulse: {
          '0%, 100%': { opacity: '.55', transform: 'scale(1)' },
          '50%': { opacity: '1', transform: 'scale(1.12)' },
        },
      },
      animation: {
        dialogIn: 'dialogIn .18s ease-out',
        fadeUp: 'fadeUp .35s ease-out both',
        shimmer: 'shimmer 1.6s linear infinite',
        orbitPulse: 'orbitPulse 2.6s ease-in-out infinite',
      },
    },
  },
  plugins: [],
};
