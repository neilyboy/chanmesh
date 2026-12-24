import { defineConfig } from 'vite'
import type { Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import tailwind from '@tailwindcss/vite'

function compactEmojiData():Plugin {
  return {
    name: 'compact-emoji-data',
    enforce: 'pre',
    transform(source,id) {
      if(!id.endsWith('/emojibase-data/en/compact.json'))return
      return {code:JSON.stringify(JSON.parse(source),(key,value)=>key==='hexcode'||key==='group'?undefined:value),map:null}
    },
  }
}

export default defineConfig({ plugins: [react(), tailwind(), compactEmojiData()],build:{rollupOptions:{input:['index.html','studio.html']}} })
