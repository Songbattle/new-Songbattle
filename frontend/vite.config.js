import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

export default defineConfig({
  plugins: [react()],
  build: {
    outDir: '../web/dist',
    emptyOutDir: true,
  },
  server: {
    proxy: {
      '/api': {
        target: 'http://localhost:8080',
        changeOrigin: true,
      },
      // Admin login (Discord) and Spotify connect run on the Go server
      '/auth': 'http://localhost:8080',
      '/login': 'http://localhost:8080',
      '/admin-callback': 'http://localhost:8080',
      '/results': 'http://localhost:8080',
      '/r/': 'http://localhost:8080',
    },
  },
})
