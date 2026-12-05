import type { Config } from 'tailwindcss'

// Design tokens measured from the reference UI (MUI-based: primary #9C7CC1, page #F0F2F5,
// Segoe UI, 4px radius, MUI elevation shadows). The primary scale is derived from the
// measured 500; the table-header tint (300) was sampled from the reference grid.
export default {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      colors: {
        primary: {
          50: '#F6F2FA', 100: '#EDE7F6', 200: '#D9CDEB', 300: '#CAB9DE', 400: '#B197D0',
          500: '#9C7CC1', 600: '#8A68B1', 700: '#735396', 800: '#5C4379', 900: '#45325B',
          DEFAULT: '#9C7CC1',
        },
        page: '#F0F2F5',
        grid: '#9696C8',
        avatar: '#7B68EE',
        surface: '#FFFFFF',
        ink: { DEFAULT: '#000000', muted: 'rgba(0,0,0,0.6)', faint: 'rgba(0,0,0,0.38)', icon: 'rgba(0,0,0,0.54)' },
        line: { DEFAULT: 'rgba(0,0,0,0.23)', soft: 'rgba(0,0,0,0.12)' },
        danger: { DEFAULT: '#D32F2F', soft: '#FDECEA' },
        success: { DEFAULT: '#2E7D32', soft: '#E8F5E9' },
        warning: { DEFAULT: '#ED6C02', soft: '#FFF4E5' },
        info: { DEFAULT: '#0288D1', soft: '#E5F6FD' },
      },
      fontFamily: { sans: ['"Segoe UI"', 'Roboto', 'Helvetica', 'Arial', 'sans-serif'] },
      fontSize: {
        // MUI typography scale (rem = 16px)
        h4: ['2.125rem', { lineHeight: '1.235', fontWeight: '400' }],
        h5: ['1.5rem', { lineHeight: '1.334', fontWeight: '400' }],
        h6: ['1.25rem', { lineHeight: '1.6', fontWeight: '500' }],
        body: ['1rem', { lineHeight: '1.5' }],
        small: ['0.875rem', { lineHeight: '1.43' }],
        caption: ['0.75rem', { lineHeight: '1.66' }],
        btn: ['0.875rem', { lineHeight: '1.75', fontWeight: '500', letterSpacing: '0.02857em' }],
      },
      borderRadius: { DEFAULT: '4px', md: '4px', lg: '8px' },
      boxShadow: {
        e1: '0 2px 1px -1px rgba(0,0,0,.2), 0 1px 1px 0 rgba(0,0,0,.14), 0 1px 3px 0 rgba(0,0,0,.12)',
        e2: '0 3px 1px -2px rgba(0,0,0,.2), 0 2px 2px 0 rgba(0,0,0,.14), 0 1px 5px 0 rgba(0,0,0,.12)',
        e3: '0 3px 3px -2px rgba(0,0,0,.2), 0 3px 4px 0 rgba(0,0,0,.14), 0 1px 8px 0 rgba(0,0,0,.12)',
        e8: '0 5px 5px -3px rgba(0,0,0,.2), 0 8px 10px 1px rgba(0,0,0,.14), 0 3px 14px 2px rgba(0,0,0,.12)',
        e16: '0 8px 10px -5px rgba(0,0,0,.2), 0 16px 24px 2px rgba(0,0,0,.14), 0 6px 30px 5px rgba(0,0,0,.12)',
      },
      spacing: { topbar: '56px', sidebar: '250px', 'sidebar-collapsed': '64px', field: '56px', row: '32px', 'row-head': '40px' },
      transitionTimingFunction: { mui: 'cubic-bezier(0.4, 0, 0.2, 1)' },
      keyframes: {
        shimmer: { '0%': { backgroundPosition: '-400px 0' }, '100%': { backgroundPosition: '400px 0' } },
        'slide-in-right': { from: { transform: 'translateX(100%)' }, to: { transform: 'translateX(0)' } },
        'fade-in': { from: { opacity: '0' }, to: { opacity: '1' } },
        'pop-in': { from: { opacity: '0', transform: 'scale(.96)' }, to: { opacity: '1', transform: 'scale(1)' } },
      },
      animation: {
        shimmer: 'shimmer 1.4s linear infinite',
        'slide-in-right': 'slide-in-right 225ms cubic-bezier(0.4,0,0.2,1)',
        'fade-in': 'fade-in 195ms cubic-bezier(0.4,0,0.2,1)',
        'pop-in': 'pop-in 195ms cubic-bezier(0.4,0,0.2,1)',
      },
    },
  },
  plugins: [],
} satisfies Config
