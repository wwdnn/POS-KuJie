import { fileURLToPath, URL } from 'node:url';
import preact from '@preact/preset-vite';
import { defineConfig } from 'vitest/config';
import { loadEnv } from 'vite';

export default defineConfig(({ mode }) => ({
    server: { proxy: { '/api': { target: loadEnv(mode, process.cwd(), '').VITE_API_BASE || 'http://localhost:8069', changeOrigin: true } } },
    plugins: [preact()],
    resolve: {
        alias: {
            '@': fileURLToPath(new URL('./src', import.meta.url)),
            'react': 'preact/compat',
            'react-dom': 'preact/compat',
            'react-dom/test-utils': 'preact/test-utils',
            'react/jsx-runtime': 'preact/jsx-runtime',
        },
    },
    test: {
        environment: 'jsdom',
    },
}));
