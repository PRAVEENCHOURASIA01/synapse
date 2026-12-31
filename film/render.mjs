// Renders film.html to ../docs/synapse.mp4 with Chrome and ffmpeg.
//   node render.mjs                 the whole film
//   node render.mjs --only 4.8-7.9  just those seconds again, keeping the other pictures
//   node render.mjs 5 12.5 30       single pictures at those seconds, and the thumbnail, in stills/
import { chromium } from 'playwright-core'
import { createServer } from 'node:http'
import { readFile, mkdir, rm } from 'node:fs/promises'
import { execFileSync } from 'node:child_process'
import { extname, join, normalize } from 'node:path'

const root = new URL('..', import.meta.url).pathname, out = join(root, 'film/out'), FPS = 60, WORKERS = 4
const types = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.json': 'application/json', '.woff2': 'font/woff2' }
const server = createServer(async (q, a) => {
  try {
    const file = join(root, normalize(new URL(q.url, 'http://x').pathname))
    a.setHeader('content-type', types[extname(file)] ?? 'application/octet-stream')
    a.end(await readFile(file))
  } catch { a.statusCode = 404; a.end() }
}).listen(0, '127.0.0.1')
await new Promise(r => server.on('listening', r))
const browser = await chromium.launch({ channel: 'chrome', args: ['--use-angle=metal', '--enable-gpu', '--ignore-gpu-blocklist'] })
const open = async () => {
  const page = await browser.newPage({ viewport: { width: 1920, height: 1080 } })
  page.on('pageerror', e => console.error(e))
  page.on('console', m => m.type() === 'error' && console.error(m.text()))
  await page.goto(`http://127.0.0.1:${server.address().port}/film/film.html`)
  await page.evaluate(() => window.ready)
  return page
}
const only = process.argv[2] === '--only' ? process.argv[3].split('-').map(Number) : null
const stills = only ? [] : process.argv.slice(2).map(Number), side = join(root, 'film/stills')
await mkdir(side, { recursive: true })
if (!only && !stills.length) await rm(out, { recursive: true, force: true })
await mkdir(out, { recursive: true })
if (stills.length) {
  const page = await open()
  for (const t of stills) { await page.evaluate(t => seek(t), t); await page.screenshot({ path: `${side}/still-${t.toFixed(1).padStart(4, '0')}.png` }) }
  await page.evaluate(async () => { window.plain = true; await seek(36.6) }); await page.screenshot({ path: `${side}/inside.png` })
  await page.evaluate(() => thumbnail()); await page.screenshot({ path: `${side}/thumbnail.png` })
} else {
  const all = await (await open()).evaluate(() => Math.round(window.duration * 60))
  const first = only ? Math.floor(only[0] * FPS) : 0, total = only ? Math.ceil((only[1] - only[0]) * FPS) : all
  await Promise.all(Array.from({ length: WORKERS }, async (_, w) => {
    const page = await open()
    for (let f = first + Math.floor(total * w / WORKERS); f < first + Math.floor(total * (w + 1) / WORKERS); f++) {
      await page.evaluate(t => seek(t), f / FPS)
      await page.screenshot({ path: `${out}/${String(f).padStart(5, '0')}.jpg`, type: 'jpeg', quality: 95 })
    }
  }))
  execFileSync('ffmpeg', ['-y', '-loglevel', 'error', '-framerate', String(FPS), '-i', `${out}/%05d.jpg`, '-i', join(root, 'film/music.wav'),
    '-vf', 'hqdn3d=1.2:1:3:3', '-c:v', 'libx264', '-crf', '25', '-preset', 'medium', '-tune', 'film', '-aq-mode', '3', '-pix_fmt', 'yuv420p', '-c:a', 'aac', '-b:a', '224k', '-shortest', '-movflags', '+faststart', join(root, 'docs/synapse.mp4')], { stdio: 'inherit' })
}
await browser.close()
server.close()
