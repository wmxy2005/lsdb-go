import path from 'node:path';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
  server: {
    proxy: {
      '/api': {
        target: 'http://localhost:8080',
        changeOrigin: true,
        xfwd: true,
      },
    },
  },
  build: {
    rollupOptions: {
      output: {
        // Split stable third-party libs into their own chunks so they cache
        // independently of app code, and so heavy deps only used by lazy
        // routes (xgplayer/photoswipe/chart.js) stay out of the entry chunk.
        manualChunks(id) {
          const modulePath = id.replaceAll('\\', '/');
          if (modulePath.includes('commonjsHelpers') || /\/node_modules\/tslib\//.test(modulePath)) return 'react-vendor';
          // Assign every React module, including the shared JSX runtime, to
          // React's chunk instead of a heavy route's transitive dependencies.
          if (/\/node_modules\/(react|react-dom|react-router|react-router-dom|scheduler|@remix-run\/router)\//.test(modulePath)) return 'react-vendor';
          if (/\/node_modules\/(chart\.js|react-chartjs-2|@kurkle\/color)\//.test(modulePath)) return 'chart-vendor';
          if (/\/node_modules\/xgplayer\//.test(modulePath)) return 'player-vendor';
          if (/\/node_modules\/(photoswipe|react-photoswipe-gallery)\//.test(modulePath)) return 'photoswipe-vendor';
        },
      },
    },
  },
});
