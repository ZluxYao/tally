import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  // 开发时界面跑在 vite 上，接口转给本机正在运行的 tally。
  // 这时首页里的 token 占位符没人替换，要在 .env.local 里写 VITE_TALLY_TOKEN。
  server: { port: 3457, proxy: { '/v1': 'http://127.0.0.1:3456' } },
  build: { outDir: 'dist', emptyOutDir: true },
})
