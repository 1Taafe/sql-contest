import { readdir, readFile, writeFile } from 'node:fs/promises'
import { gzipSync } from 'node:zlib'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../dist')
const compressible = new Set(['.js', '.css', '.html', '.svg', '.json', '.txt'])
let count = 0

async function walk(dir) {
  const entries = await readdir(dir, { withFileTypes: true })
  for (const entry of entries) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      await walk(full)
      continue
    }
    if (entry.name.endsWith('.gz') || !compressible.has(path.extname(entry.name))) continue
    const data = await readFile(full)
    if (data.length <= 1024) continue
    await writeFile(full + '.gz', gzipSync(data, { level: 9 }))
    count++
  }
}

await walk(root)
console.log(`Precompressed ${count} static files`)
