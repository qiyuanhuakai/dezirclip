import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  test: {
    include: ['src/**/*.{test,spec}.{ts,tsx}'],
    environment: 'jsdom',
    globals: true,
    // Exercise the dialog's production import in its computed-style test.
    css: { include: [/qr-code-dialog\.css$/] },
    setupFiles: ['./src/test-setup.ts'],
    server: { deps: { inline: ['@deziro/ui-react'] } },
  },
});
