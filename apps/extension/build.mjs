import { mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { join, relative, resolve } from 'node:path'
import { deflateRawSync } from 'node:zlib'

const EXT_DIR = resolve(import.meta.dirname)
const DIST_DIR = join(EXT_DIR, 'dist')

const INCLUDE_FILES = ['service-worker.js', 'shared.js', 'icons', 'popup']

// Standard IEEE 802.3 CRC32 table for valid cross-platform ZIP archives.
const crcTable = new Uint32Array(256)
for (let i = 0; i < 256; i++) {
  let c = i
  for (let k = 0; k < 8; k++) {
    c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
  }
  crcTable[i] = c >>> 0
}

function crc32(buf) {
  let crc = 0xffffffff
  for (let i = 0; i < buf.length; i++) {
    crc = crcTable[(crc ^ buf[i]) & 0xff] ^ (crc >>> 8)
  }
  return (crc ^ 0xffffffff) >>> 0
}

function createZip(entries) {
  const localParts = []
  const centralParts = []
  let offset = 0

  for (const { name, data } of entries) {
    const nameBuf = Buffer.from(name, 'utf8')
    const compressed = deflateRawSync(data)
    const crc = crc32(data)

    const local = Buffer.alloc(30)
    local.writeUInt32LE(0x04034b50, 0)
    local.writeUInt16LE(20, 4) // version needed
    local.writeUInt16LE(0x0800, 6) // UTF-8 flag
    local.writeUInt16LE(8, 8) // deflate
    local.writeUInt16LE(0, 10)
    local.writeUInt16LE(0x0021, 12) // DOS date 1980-01-01
    local.writeUInt32LE(crc, 14)
    local.writeUInt32LE(compressed.length, 18)
    local.writeUInt32LE(data.length, 22)
    local.writeUInt16LE(nameBuf.length, 26)
    local.writeUInt16LE(0, 28)

    localParts.push(local, nameBuf, compressed)

    const central = Buffer.alloc(46)
    central.writeUInt32LE(0x02014b50, 0)
    central.writeUInt16LE(20, 4)
    central.writeUInt16LE(20, 6)
    central.writeUInt16LE(0x0800, 8)
    central.writeUInt16LE(8, 10)
    central.writeUInt16LE(0, 12)
    central.writeUInt16LE(0x0021, 14) // DOS date 1980-01-01
    central.writeUInt32LE(crc, 16)
    central.writeUInt32LE(compressed.length, 20)
    central.writeUInt32LE(data.length, 24)
    central.writeUInt16LE(nameBuf.length, 28)
    central.writeUInt16LE(0, 30)
    central.writeUInt16LE(0, 32)
    central.writeUInt16LE(0, 34)
    central.writeUInt16LE(0, 36)
    central.writeUInt32LE(0, 38)
    central.writeUInt32LE(offset, 42)

    centralParts.push(central, nameBuf)
    offset += local.length + nameBuf.length + compressed.length
  }

  const centralBuf = Buffer.concat(centralParts)
  const eocd = Buffer.alloc(22)
  eocd.writeUInt32LE(0x06054b50, 0)
  eocd.writeUInt16LE(0, 4)
  eocd.writeUInt16LE(0, 6)
  eocd.writeUInt16LE(entries.length, 8)
  eocd.writeUInt16LE(entries.length, 10)
  eocd.writeUInt32LE(centralBuf.length, 12)
  eocd.writeUInt32LE(offset, 16)
  eocd.writeUInt16LE(0, 20)

  return Buffer.concat([...localParts, centralBuf, eocd])
}

const IGNORED_NAMES = new Set(['.ds_store', 'thumbs.db', 'desktop.ini'])

function collectFiles(entryPath, out = []) {
  const full = join(EXT_DIR, entryPath)
  const st = statSync(full)
  if (st.isDirectory()) {
    for (const child of readdirSync(full).toSorted()) {
      if (child.startsWith('.') || IGNORED_NAMES.has(child.toLowerCase())) continue
      collectFiles(join(entryPath, child), out)
    }
  } else {
    const posixName = relative(EXT_DIR, full).replaceAll('\\', '/')
    out.push({ name: posixName, data: readFileSync(full) })
  }
  return out
}

const baseManifest = JSON.parse(readFileSync(join(EXT_DIR, 'manifest.json'), 'utf8'))
const staticEntries = INCLUDE_FILES.flatMap((p) => collectFiles(p))

// 1. Firefox build (clean AMO-compliant manifest without Chrome's service_worker)
const firefoxManifest = structuredClone(baseManifest)
delete firefoxManifest.background.service_worker

// 2. Chrome/Edge/Brave build (clean MV3 manifest without Firefox's scripts/gecko settings)
const chromeManifest = structuredClone(baseManifest)
delete chromeManifest.background.scripts
delete chromeManifest.browser_specific_settings

mkdirSync(DIST_DIR, { recursive: true })

const firefoxZip = createZip([
  {
    name: 'manifest.json',
    data: Buffer.from(JSON.stringify(firefoxManifest, null, 2) + '\n', 'utf8'),
  },
  ...staticEntries,
])
const chromeZip = createZip([
  {
    name: 'manifest.json',
    data: Buffer.from(JSON.stringify(chromeManifest, null, 2) + '\n', 'utf8'),
  },
  ...staticEntries,
])

const ffOut = join(DIST_DIR, 'shared-pool-firefox.zip')
const chOut = join(DIST_DIR, 'shared-pool-chrome.zip')
writeFileSync(ffOut, firefoxZip)
writeFileSync(chOut, chromeZip)

process.stdout.write(`Built ${ffOut} (${firefoxZip.length} bytes)\n`)
process.stdout.write(`Built ${chOut} (${chromeZip.length} bytes)\n`)
