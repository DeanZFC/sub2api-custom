/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,js,ts,jsx,tsx}'],
  darkMode: 'class',
  theme: {
    extend: {
      colors: {
        primary: {
          50: '#eef5ff',
          100: '#deedff',
          200: '#bddcff',
          300: '#8fc2ff',
          400: '#59a5ff',
          500: '#006de5',
          600: '#005dcc',
          700: '#004ca9',
          800: '#003f8b',
          900: '#07366f',
          950: '#062149'
        },
        gray: {
          50: '#f5f5f7',
          100: '#ececee',
          200: '#e2e2e7',
          300: '#d1d1d8',
          400: '#80808c',
          500: '#666671',
          600: '#53535d',
          700: '#42424a',
          800: '#303036',
          900: '#1d1d1f',
          950: '#111113'
        },
        accent: {
          50: '#f8fafc',
          100: '#f1f5f9',
          200: '#e2e8f0',
          300: '#cbd5e1',
          400: '#94a3b8',
          500: '#64748b',
          600: '#475569',
          700: '#334155',
          800: '#1e293b',
          900: '#0f172a',
          950: '#020617'
        },
        dark: {
          50: '#f7f7f9',
          100: '#eeeef1',
          200: '#dfdfe4',
          300: '#c6c6cd',
          400: '#a3a3ad',
          500: '#80808c',
          600: '#4c4c55',
          700: '#36363e',
          800: '#29292f',
          900: '#1c1c20',
          950: '#111113'
        }
      },
      fontFamily: {
        sans: [
          '-apple-system',
          'BlinkMacSystemFont',
          'system-ui',
          'Segoe UI',
          'Roboto',
          'Helvetica Neue',
          'PingFang SC',
          'Hiragino Sans GB',
          'Microsoft YaHei',
          'Arial',
          'sans-serif'
        ],
        mono: ['ui-monospace', 'SFMono-Regular', 'Menlo', 'Monaco', 'Consolas', 'monospace']
      },
      boxShadow: {
        glass: '0 8px 24px rgb(20 22 32 / 0.06)',
        'glass-sm': '0 3px 12px rgb(20 22 32 / 0.05)',
        glow: '0 0 20px rgb(0 109 229 / 0.15)',
        'glow-lg': '0 0 40px rgb(0 109 229 / 0.2)',
        card: '0 3px 14px rgb(20 22 32 / 0.035), 0 1px 2px rgb(20 22 32 / 0.02)',
        'card-hover': '0 5px 20px rgb(20 22 32 / 0.07)',
        'inner-glow': 'inset 0 1px 0 rgba(255, 255, 255, 0.1)'
      },
      backgroundImage: {
        'gradient-radial': 'radial-gradient(var(--tw-gradient-stops))',
        'gradient-primary': 'linear-gradient(135deg, #006de5 0%, #005dcc 100%)',
        'gradient-dark': 'linear-gradient(135deg, #1e293b 0%, #0f172a 100%)',
        'gradient-glass':
          'linear-gradient(135deg, rgba(255,255,255,0.1) 0%, rgba(255,255,255,0.05) 100%)',
        'mesh-gradient':
          'radial-gradient(at 50% 0%, rgb(0 109 229 / 0.04) 0px, transparent 55%)'
      },
      animation: {
        'fade-in': 'fadeIn 0.3s ease-out',
        'slide-up': 'slideUp 0.3s ease-out',
        'slide-down': 'slideDown 0.3s ease-out',
        'slide-in-right': 'slideInRight 0.3s ease-out',
        'scale-in': 'scaleIn 0.2s ease-out',
        'pulse-slow': 'pulse 3s cubic-bezier(0.4, 0, 0.6, 1) infinite',
        shimmer: 'shimmer 2s linear infinite',
        glow: 'glow 2s ease-in-out infinite alternate'
      },
      keyframes: {
        fadeIn: {
          '0%': { opacity: '0' },
          '100%': { opacity: '1' }
        },
        slideUp: {
          '0%': { opacity: '0', transform: 'translateY(10px)' },
          '100%': { opacity: '1', transform: 'translateY(0)' }
        },
        slideDown: {
          '0%': { opacity: '0', transform: 'translateY(-10px)' },
          '100%': { opacity: '1', transform: 'translateY(0)' }
        },
        slideInRight: {
          '0%': { opacity: '0', transform: 'translateX(20px)' },
          '100%': { opacity: '1', transform: 'translateX(0)' }
        },
        scaleIn: {
          '0%': { opacity: '0', transform: 'scale(0.95)' },
          '100%': { opacity: '1', transform: 'scale(1)' }
        },
        shimmer: {
          '0%': { backgroundPosition: '-200% 0' },
          '100%': { backgroundPosition: '200% 0' }
        },
        glow: {
          '0%': { boxShadow: '0 0 20px rgb(0 109 229 / 0.15)' },
          '100%': { boxShadow: '0 0 30px rgb(0 109 229 / 0.21)' }
        }
      },
      backdropBlur: {
        xs: '2px'
      },
      borderRadius: {
        '4xl': '2rem'
      }
    }
  },
  plugins: []
}
