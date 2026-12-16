// Shared by dev, standalone builds and Docker. Only reuse verified copies.
import { createHash } from 'node:crypto'
import { existsSync, readFileSync, writeFileSync } from 'node:fs'

const file = new URL('./MuseScore_General.sf3', import.meta.url)
const sha256 = '5b85b6c2c61d10b2b91cddd41efcce7b25cd31c8271d511c73afafbef20b6fa3'
const valid = bytes => createHash('sha256').update(bytes).digest('hex') === sha256

async function download() {
  for (const url of [
    'https://ftp.osuosl.org/pub/musescore/soundfont/MuseScore_General/MuseScore_General.sf3',
    'https://media.githubusercontent.com/media/ircam-ismm/como-vox/f13aebc16ba727693b70a88cfaac0f7ee024d109/media/soundfont-generator/MuseScore_General.sf3',
  ]) {
    try {
      const res = await fetch(url, { signal: AbortSignal.timeout(120_000) })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const bytes = new Uint8Array(await res.arrayBuffer())
      if (!valid(bytes)) throw new Error('SHA-256 mismatch')
      return bytes
    } catch (err) {
      console.warn(`Cannot fetch ${url}: ${err.message}`)
    }
  }
  throw new Error('Could not download a verified MuseScore_General.sf3')
}

if (!existsSync(file) || !valid(readFileSync(file))) writeFileSync(file, await download())
