import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// In development the API runs on :8080; in Docker nginx proxies /api to the backend.
export default defineConfig({
  plugins: [react()],
  server: {
    host: '0.0.0.0',
    port: 5173,
    proxy: { '/api': process.env.VITE_DEV_API || 'http://localhost:8080' },
  },
})
