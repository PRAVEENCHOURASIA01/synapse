// The Synapse film. Every picture depends only on the time, so it can be rendered frame by frame.
import * as THREE from 'three'
import { Reflector } from 'three/addons/objects/Reflector.js'
import { EffectComposer } from 'three/addons/postprocessing/EffectComposer.js'
import { RenderPass } from 'three/addons/postprocessing/RenderPass.js'
import { UnrealBloomPass } from 'three/addons/postprocessing/UnrealBloomPass.js'
import { ShaderPass } from 'three/addons/postprocessing/ShaderPass.js'
import { OutputPass } from 'three/addons/postprocessing/OutputPass.js'
import { mergeGeometries } from 'three/addons/utils/BufferGeometryUtils.js'

const W = 1920, H = 1080, AMBER = '#ffb224', WHITE = '#f3f4f6'
const clamp = (x, a = 0, b = 1) => Math.min(b, Math.max(a, x)), mix = (a, b, k) => a + (b - a) * k
const out = x => 1 - (1 - clamp(x)) ** 4, soft = x => { x = clamp(x); return x * x * x * (x * (6 * x - 15) + 10) }
const back = x => { x = clamp(x) - 1; return 1 + 2.4 * x ** 3 + 1.4 * x * x }
const span = (t, a, b) => clamp((t - a) / (b - a))
const V = (x, y, z) => new THREE.Vector3(x, y, z)
let seed = 11; const rnd = () => { seed = (seed * 1664525 + 1013904223) >>> 0; return seed / 2 ** 32 }

const renderer = new THREE.WebGLRenderer({ antialias: true, preserveDrawingBuffer: true })
renderer.setSize(W, H, false); renderer.setPixelRatio(1); renderer.toneMapping = THREE.NoToneMapping
document.body.append(renderer.domElement)
const scene = new THREE.Scene(), camera = new THREE.PerspectiveCamera(32, W / H, .05, 400)

// ---- The room: a dark horizon and a polished floor
const HORIZON = 'vec3 room(float y){ float g = exp(-abs(y) * 7.0); return vec3(.0016,.0019,.0028) + g * vec3(.0085,.0115,.0185) + exp(-abs(y)*30.0) * vec3(.004,.0055,.009); }'
const roomLight = { value: 1 }
const sky = new THREE.Mesh(new THREE.SphereGeometry(200, 48, 48), new THREE.ShaderMaterial({ side: THREE.BackSide, depthWrite: false, uniforms: { uLight: roomLight },
  vertexShader: 'varying vec3 d; void main(){ d = position; gl_Position = projectionMatrix * modelViewMatrix * vec4(position,1.); }',
  fragmentShader: HORIZON + 'uniform float uLight; varying vec3 d; void main(){ gl_FragColor = vec4(room(normalize(d).y) * uLight, 1.); }' })); scene.add(sky)
const floor = new Reflector(new THREE.PlaneGeometry(400, 400), { textureWidth: W, textureHeight: H, multisample: 4, clipBias: .001, shader: {
  name: 'floor', uniforms: { color: { value: null }, tDiffuse: { value: null }, textureMatrix: { value: null }, uLight: { value: 1 } },
  vertexShader: 'uniform mat4 textureMatrix; varying vec4 u; varying vec3 w; void main(){ u = textureMatrix * vec4(position,1.); w = (modelMatrix * vec4(position,1.)).xyz; gl_Position = projectionMatrix * modelViewMatrix * vec4(position,1.); }',
  fragmentShader: HORIZON + `uniform sampler2D tDiffuse; uniform float uLight; varying vec4 u; varying vec3 w;
    float n(vec2 p){ return fract(sin(dot(p, vec2(12.9898,78.233))) * 43758.5453); }
    void main(){
      vec2 c = u.xy / u.w; vec3 sum = vec3(0.); float total = 0.;
      float r = n(gl_FragCoord.xy) * 6.2831;
      for (int i = 0; i < 28; i++) { float k = (float(i) + .5) / 28., a = float(i) * 2.39996 + r; vec2 o = vec2(cos(a) * .006, sin(a) * .022) * sqrt(k); float g = 1. - k * .6; sum += texture2D(tDiffuse, c + o).rgb * g; total += g; }
      float dist = length(w.xz - cameraPosition.xz), far = smoothstep(14., 60., dist);
      vec3 v = normalize(cameraPosition - w); float fres = .25 + .5 * pow(1. - abs(v.y), 4.);
      gl_FragColor = vec4(mix(sum / total * fres + vec3(.0008,.001,.0015) * uLight, room(0.) * uLight, far), 1.);
    }` } })
floor.rotation.x = -Math.PI / 2; scene.add(floor)

// ---- Drawing on canvases
const texture = (w, h, draw) => {
  const c = Object.assign(document.createElement('canvas'), { width: w, height: h }), g = c.getContext('2d')
  draw(g, w, h)
  const t = new THREE.CanvasTexture(c); t.colorSpace = THREE.SRGBColorSpace; t.anisotropy = 16; t.minFilter = THREE.LinearMipmapLinearFilter
  return t
}
const spritePlane = (map, w, h) => new THREE.Mesh(new THREE.PlaneGeometry(w, h), new THREE.ShaderMaterial({ transparent: true, depthWrite: false, side: THREE.DoubleSide,
  uniforms: { map: { value: map }, uAlpha: { value: 1 }, uBlur: { value: 0 }, uGain: { value: 1 } },
  vertexShader: 'varying vec2 vUv; void main(){ vUv = uv; gl_Position = projectionMatrix * modelViewMatrix * vec4(position,1.); }',
  fragmentShader: `uniform sampler2D map; uniform float uAlpha, uBlur, uGain; varying vec2 vUv;
    void main(){ vec4 c = vec4(0.); if (uBlur < .01) c = texture2D(map, vUv); else { for (int x = -2; x <= 2; x++) for (int y = -2; y <= 2; y++) c += texture2D(map, vUv + vec2(x, y) * fwidth(vUv) * uBlur * 1.6, uBlur * .75); c /= 25.; }
      gl_FragColor = vec4(c.rgb * uGain, c.a * uAlpha); }` }))
const measure = document.createElement('canvas').getContext('2d')

/** A line of words that arrive one after another. size is the height of the type in the room. */
function title(text, size, { color = WHITE, weight = 600, mono = false, spacing = -.035 } = {}) {
  const group = new THREE.Group(), px = 200, font = `${weight} ${px}px ${mono ? '"Geist Mono"' : 'Geist'}`, k = size / px
  measure.font = font; measure.letterSpacing = `${spacing * px}px`
  const gap = measure.measureText(' ').width, words = text.split(' '), widths = words.map(w => measure.measureText(w).width)
  let x = -(widths.reduce((a, b) => a + b) + gap * (words.length - 1)) / 2
  group.words = words.map((word, i) => {
    const w = widths[i] + 80, h = px * 1.7
    const mesh = spritePlane(texture(Math.ceil(w), h, g => { g.font = font; g.letterSpacing = `${spacing * px}px`; g.fillStyle = color; g.textBaseline = 'middle'; g.fillText(word, 40, h / 2) }), w * k, h * k)
    mesh.position.x = (x + widths[i] / 2) * k; x += widths[i] + gap; group.add(mesh); return mesh
  })
  group.show = (t, a, b, step = .09) => {
    group.visible = t > a && t < b
    if (group.visible) group.words.forEach((m, i) => {
      const k = out((t - a - i * step) / .8), q = clamp((b - t) / .3)
      m.material.uniforms.uAlpha.value = clamp(k * 1.2) * q; m.material.uniforms.uBlur.value = (1 - k) * 5 + (1 - q) * 3.5
      m.position.y = (1 - k) * -size * .28; m.position.z = (1 - k) * size * .5
    })
  }
  scene.add(group); return group
}
const at = (g, x, y, z = 0, ry = 0) => { g.position.set(x, y, z); g.rotation.y = ry; return g }

// ---- The mark: a four-pointed spark
const starShape = new THREE.Shape(); starShape.moveTo(0, 1)
;[[.1, .29, .29, .1, 1, 0], [.29, -.1, .1, -.29, 0, -1], [-.1, -.29, -.29, -.1, -1, 0], [-.29, .1, -.1, .29, 0, 1]].forEach(c => starShape.bezierCurveTo(...c))
const starGeo = new THREE.ShapeGeometry(starShape, 24)
const star = gain => { const m = new THREE.Mesh(starGeo, new THREE.MeshBasicMaterial({ color: new THREE.Color(AMBER).multiplyScalar(gain), side: THREE.DoubleSide, transparent: true })); scene.add(m); return m }
const glows = []
const glow = size => {
  const m = new THREE.Mesh(new THREE.PlaneGeometry(1, 1), new THREE.ShaderMaterial({ transparent: true, depthWrite: false, depthTest: false, blending: THREE.AdditiveBlending, uniforms: { uA: { value: 1 } },
    vertexShader: 'varying vec2 p; void main(){ p = position.xy * 2.; gl_Position = projectionMatrix * modelViewMatrix * vec4(position,1.); }',
    fragmentShader: 'uniform float uA; varying vec2 p; void main(){ float r = length(p), e = max(1. - r, 0.); gl_FragColor = vec4(vec3(1.,.42,.045) * (exp(-r * r * 42.) * .8 + exp(-r * 7.) * .16) * e * e * uA, 1.); }' }))
  m.renderOrder = -1; m.scale.setScalar(size); glows.push(m); scene.add(m); return m
}

// ---- The network, grown outward from one spark
function network(count, rx, ry, rz) {
  const nodes = [{ p: V(0, 0, 0), d: 0, kids: 0, dir: V(0, 0, 0) }], parts = [], joints = []
  const goals = Array.from({ length: count }, () => { let p; do p = V(rnd() * 2 - 1, rnd() * 2 - 1, rnd() * 2 - 1); while (p.length() > 1); return p.multiply(V(rx, ry, rz)) }).sort((a, b) => a.length() - b.length())
  for (const p of goals) {
    let best = null, cost = 1e9
    for (const n of nodes) { const c = n.p.distanceTo(p) + n.d * .22 + n.kids * .35; if (c < cost) { cost = c; best = n } }
    const len = best.p.distanceTo(p); if (len < .12) continue
    const bend = best.dir.clone().multiplyScalar(len * .4).add(V(rnd() - .5, rnd() - .5, rnd() - .5).multiplyScalar(len * .45))
    const curve = new THREE.QuadraticBezierCurve3(best.p, best.p.clone().lerp(p, .45).add(bend), p)
    const node = { p, d: best.d + len, kids: 0, dir: p.clone().sub(best.p).normalize() }; best.kids++
    const seg = 14, rad = Math.max(.006, .024 / (1 + best.d * .55)), geo = new THREE.TubeGeometry(curve, seg, rad, 5)
    const dist = new Float32Array(geo.attributes.position.count), branch = new Float32Array(dist.length), tag = rnd()
    for (let i = 0; i <= seg; i++) for (let j = 0; j <= 5; j++) { dist[i * 6 + j] = mix(best.d, node.d, i / seg); branch[i * 6 + j] = tag }
    geo.setAttribute('aDist', new THREE.BufferAttribute(dist, 1)); geo.setAttribute('aTag', new THREE.BufferAttribute(branch, 1))
    parts.push(geo); nodes.push(node); joints.push(node)
  }
  const uniforms = { uGrow: { value: 0 }, uTime: { value: 0 }, uAlpha: { value: 1 }, uPulse: { value: 1 } }
  const light = `uniform float uGrow, uTime, uAlpha, uPulse;
    vec3 shade(float d, float tag, float cam){
      float front = exp(-abs(uGrow - d) * 5.), p = 0.;
      for (int i = 0; i < 3; i++) { float x = d - mod(uTime * 2.6 + float(i) * 2.7 + tag * .5, 8.1); p += exp(-x * x * 22.) + .35 * exp(-max(-x, 0.) * 3.) * step(x, 0.); }
      float fog = exp(-max(cam - 5., 0.) * .06);
      return (vec3(.105,.125,.165) + vec3(1.25,.58,.10) * p * uPulse * 1.1 + vec3(1.8,1.,.32) * front) * fog * uAlpha; }`
  const group = new THREE.Group()
  group.add(new THREE.Mesh(mergeGeometries(parts), new THREE.ShaderMaterial({ uniforms, transparent: true, blending: THREE.AdditiveBlending, depthWrite: false,
    vertexShader: 'attribute float aDist, aTag; varying float d, g, c; void main(){ d = aDist; g = aTag; vec4 m = modelViewMatrix * vec4(position,1.); c = -m.z; gl_Position = projectionMatrix * m; }',
    fragmentShader: light + 'varying float d, g, c; void main(){ if (d > uGrow) discard; gl_FragColor = vec4(shade(d, g, c), 1.); }' })))
  const dots = new THREE.BufferGeometry().setFromPoints(joints.map(n => n.p)); dots.setAttribute('aDist', new THREE.Float32BufferAttribute(joints.map(n => n.d), 1))
  group.add(new THREE.Points(dots, new THREE.ShaderMaterial({ uniforms, transparent: true, blending: THREE.AdditiveBlending, depthWrite: false,
    vertexShader: 'attribute float aDist; varying float d, c; void main(){ d = aDist; vec4 m = modelViewMatrix * vec4(position,1.); c = -m.z; gl_PointSize = clamp(95. / c, 2., 46.); gl_Position = projectionMatrix * m; }',
    fragmentShader: light + 'varying float d, c; void main(){ if (d > uGrow) discard; float r = length(gl_PointCoord - .5) * 2.; gl_FragColor = vec4(shade(d, 0., c) * (smoothstep(1., .0, r) * .9 + smoothstep(.4, .2, r) * 1.6), 1.); }' })))
  group.uniforms = uniforms; group.reach = Math.max(...nodes.map(n => n.d)); scene.add(group); return group
}

// ---- A real session on a screen
const COLS = 74, ROWS = 22, CW = 26, CH = 53, PAD = 74, TW = COLS * CW + PAD * 2, TH = ROWS * CH + PAD * 1.7, PANEL = 8.2
class Session {
  constructor(rec) {
    this.rec = rec; this.next = 0; this.dirty = true
    this.term = new Terminal({ cols: rec.cols, rows: rec.rows, scrollback: 0, allowProposedApi: true })
    this.canvas = Object.assign(document.createElement('canvas'), { width: TW, height: TH }); this.g = this.canvas.getContext('2d')
    this.map = new THREE.CanvasTexture(this.canvas); this.map.colorSpace = THREE.SRGBColorSpace; this.map.anisotropy = 16
    this.group = new THREE.Group(); this.mesh = spritePlane(this.map, PANEL, PANEL * TH / TW); this.group.add(this.mesh); scene.add(this.group)
    this.height = PANEL * TH / TW
  }
  async play(local) {
    let data = ''
    while (this.next < this.rec.events.length && this.rec.events[this.next][0] <= local) data += this.rec.events[this.next++][1]
    if (data) { await new Promise(r => this.term.write(data, r)); this.dirty = true }
    if (this.dirty) { this.draw(); this.map.needsUpdate = true; this.dirty = false }
  }
  draw() {
    const g = this.g, buf = this.term.buffer.active
    g.clearRect(0, 0, TW, TH); g.beginPath(); g.roundRect(4, 4, TW - 8, TH - 8, 34)
    const back = g.createLinearGradient(0, 0, 0, TH); back.addColorStop(0, '#15171c'); back.addColorStop(1, '#0d0f13'); g.fillStyle = back; g.fill()
    const edge = g.createLinearGradient(0, 0, TW * .6, TH); edge.addColorStop(0, '#6d7583'); edge.addColorStop(.5, '#2c3038'); edge.addColorStop(1, '#3a3f49'); g.strokeStyle = edge; g.lineWidth = 3.5; g.stroke()
    g.textBaseline = 'middle'
    for (let y = 0; y < ROWS; y++) {
      const line = buf.getLine(y); if (!line) continue
      for (let x = 0; x < COLS; x++) {
        const c = line.getCell(x), s = c?.getChars(); if (!c || (!s && !c.isInverse())) continue
        const px = PAD + x * CW, py = PAD * .85 + y * CH, fg = c.isFgPalette() ? c.getFgColor() : -1
        let color = fg === 3 ? AMBER : fg === 1 ? '#ff7a70' : fg === 2 ? '#7ddc9a' : '#e6e8ec'
        g.globalAlpha = c.isDim() ? .5 : 1
        if (c.isInverse()) { g.fillStyle = '#e6e8ec'; g.fillRect(px, py, CW, CH); color = '#0d0f13' }
        g.fillStyle = color
        if (s === '✦') { g.save(); g.translate(px + CW / 2, py + CH / 2); const r = 15; g.beginPath(); g.moveTo(0, -r); for (const [a, b, d, e, X, Y] of [[.12, -.3, .3, -.12, 1, 0], [.3, .12, .12, .3, 0, 1], [-.12, .3, -.3, .12, -1, 0], [-.3, -.12, -.12, -.3, 0, -1]]) g.bezierCurveTo(a * r, b * r, d * r, e * r, X * r, Y * r); g.fill(); g.restore() }
        else if (s === '▌') g.fillRect(px + 2, py + 2, 7, CH - 4)
        else if (s && s !== ' ') { g.font = `${c.isBold() ? 700 : 430} 42px "Geist Mono", Menlo`; g.fillText(s, px, py + CH / 2 + 2) }
      }
    }
    g.globalAlpha = 1
  }
}

// ---- Typing, seen from very close
const macro = V(200, 3, 0), CELL = 1.02
function typing({ text, at: times, enter }) {
  const group = new THREE.Group(); group.position.copy(macro); scene.add(group)
  const letter = (ch, color, weight = 560) => spritePlane(texture(220, 340, g => { g.font = `${weight} 300px "Geist Mono"`; g.fillStyle = color; g.textBaseline = 'middle'; g.textAlign = 'center'; g.fillText(ch, 110, 175) }), 1.24, 1.916)
  const letters = [...text].map((ch, i) => { const m = letter(ch, WHITE); m.position.x = (i + 2) * CELL; group.add(m); return m })
  const angle = new THREE.Mesh(new THREE.ShapeGeometry((() => { const s = new THREE.Shape(); [[-.24, .42], [-.08, .42], [.28, 0], [-.08, -.42], [-.24, -.42], [.11, 0]].forEach(([x, y], i) => i ? s.lineTo(x, y) : s.moveTo(x, y)); return s })()), new THREE.MeshBasicMaterial({ color: WHITE, transparent: true })); group.add(angle)
  const spark = star(1.1), halo = glow(5); group.add(spark, halo)
  const cursor = new THREE.Mesh(new THREE.PlaneGeometry(.92, 1.62), new THREE.MeshBasicMaterial({ color: WHITE, transparent: true })); cursor.position.z = -.02; group.add(cursor)
  // The mark changes as soon as the line reads like a request.
  const turn = times[text.startsWith('what') ? 6 : 6] + .05, last = times.length - 1
  return { group, enter, turn, x(t) { // where the camera looks: a smoothed version of the cursor
      let sum = 0, n = 0; for (let k = -12; k <= 12; k++) { const u = t + k * .045, w = 1 - Math.abs(k) / 13; sum += w * this.head(u); n += w } return sum / n },
    head(t) { if (t < times[0]) return 1.4; for (let i = last; i >= 0; i--) if (t >= times[i]) return i + 3; return 2 },
    draw(t) {
      let typed = 0; while (typed <= last && times[typed] <= t) typed++
      letters.forEach((m, i) => { m.visible = i < typed; const k = out((t - times[i]) / .22); m.material.uniforms.uAlpha.value = k; m.position.y = (1 - k) * -.12; m.scale.setScalar(mix(1.12, 1, k)) })
      cursor.position.x = (typed + 2) * CELL; cursor.material.opacity = t > enter - .1 ? .25 : (t - (times[typed - 1] ?? 0) < .35 || Math.floor(t * 2.5) % 2 === 0) ? 1 : .12
      const k = back((t - turn) / .42), on = t > turn
      angle.visible = !on; spark.visible = on; spark.scale.setScalar(.56 * Math.max(k, .001)); spark.rotation.z = (1 - k) * 2.2
      halo.visible = on; halo.scale.setScalar(4.2 + 7 * Math.exp(-(t - turn) * 5)); halo.material.opacity = .32 + .68 * Math.exp(-(t - turn) * 4)
    } }
}

// ---- Photos and a folder
const photoArt = [
  g => { const s = g.createLinearGradient(0, 0, 0, 300); s.addColorStop(0, '#6fb7e8'); s.addColorStop(1, '#d9f0f7'); g.fillStyle = s; g.fillRect(0, 0, 640, 480); g.fillStyle = '#2f8fb0'; g.fillRect(0, 250, 640, 110); g.fillStyle = '#58b7c4'; g.fillRect(0, 330, 640, 40); g.fillStyle = '#f0d9ab'; g.beginPath(); g.moveTo(0, 370); g.quadraticCurveTo(330, 335, 640, 390); g.lineTo(640, 480); g.lineTo(0, 480); g.fill(); g.fillStyle = '#fff'; g.beginPath(); g.arc(500, 90, 34, 0, 7); g.fill() },
  g => { const s = g.createLinearGradient(0, 0, 0, 480); s.addColorStop(0, '#33245e'); s.addColorStop(.45, '#d5566a'); s.addColorStop(.68, '#ffb35c'); g.fillStyle = s; g.fillRect(0, 0, 640, 480); g.fillStyle = '#ffe6a8'; g.beginPath(); g.arc(320, 305, 66, 0, 7); g.fill(); g.fillStyle = '#2a1840'; g.fillRect(0, 320, 640, 160); g.fillStyle = '#ffb35c99'; for (let i = 0; i < 9; i++) g.fillRect(320 - 80 + i * 6, 334 + i * 15, 160 - i * 12, 5) },
  g => { g.fillStyle = '#b9d6e6'; g.fillRect(0, 0, 640, 480); g.fillStyle = '#7fa3b8'; g.beginPath(); g.moveTo(0, 270); g.lineTo(150, 150); g.lineTo(290, 270); g.lineTo(440, 120); g.lineTo(640, 280); g.lineTo(640, 330); g.lineTo(0, 330); g.fill(); g.fillStyle = '#2b5f78'; g.fillRect(0, 320, 640, 160); for (const [x, h] of [[170, 150], [330, 190], [480, 130]]) { g.fillStyle = '#fff'; g.beginPath(); g.moveTo(x, 330 - h); g.lineTo(x, 322); g.lineTo(x + h * .5, 322); g.fill(); g.fillStyle = '#7b3f2f'; g.beginPath(); g.moveTo(x - 46, 330); g.lineTo(x + 90, 330); g.lineTo(x + 66, 360); g.lineTo(x - 26, 360); g.fill() } },
  g => { g.fillStyle = '#f3e3c8'; g.fillRect(0, 0, 640, 480); ['#d9534f', '#f0ad4e', '#3b8f7a', '#3f6fb5'].forEach((c, i) => { g.fillStyle = c; g.beginPath(); g.moveTo(i * 160, 90); g.lineTo(i * 160 + 160, 90); g.lineTo(i * 160 + 144, 190); g.lineTo(i * 160 + 16, 190); g.fill(); for (let k = 0; k < 9; k++) { g.fillStyle = ['#e8743b', '#d8b13a', '#6b9b3f', '#b5394a'][(k + i) % 4]; g.beginPath(); g.arc(i * 160 + 36 + (k % 3) * 42, 300 + Math.floor(k / 3) * 42, 20, 0, 7); g.fill() } }) },
  g => { const s = g.createLinearGradient(0, 0, 0, 480); s.addColorStop(0, '#f7c58b'); s.addColorStop(1, '#fbe8d0'); g.fillStyle = s; g.fillRect(0, 0, 640, 480); g.fillStyle = '#8d5a3b'; for (let i = 0; i < 5; i++) g.fillRect(150 + i * 34, 340 - i * 52, 340 - i * 68, 54); g.beginPath(); g.arc(320, 84, 26, 0, 7); g.fill(); g.fillStyle = '#6a7f45'; g.fillRect(0, 392, 640, 88) },
]
const rounded = draw => (g, w, h) => { g.beginPath(); g.roundRect(3, 3, w - 6, h - 6, 34); g.save(); g.clip(); draw(g, w, h); g.restore(); g.strokeStyle = '#ffffffb0'; g.lineWidth = 5; g.stroke() }

// ---- Set everything up
const lines = {}, S = {}
let net, small, sparkMain, sparkGlow, type1, type2, photos, folder, wifi, laptop, logo, logoGlow, timing, composer, look, bloom
window.ready = (async () => {
  await Promise.all(['600 40px Geist', '500 40px Geist', '430 40px "Geist Mono"', '700 40px "Geist Mono"', '560 40px "Geist Mono"'].map(f => document.fonts.load(f)))
  timing = await (await fetch('timing.json')).json()
  for (const n of ['space', 'photos', 'notes']) S[n] = new Session(await (await fetch(`recordings/${n}.json`)).json())
  net = network(430, 7.5, 3.6, 5); small = network(230, 2.5, 1.35, .7)
  sparkMain = star(1.2); sparkGlow = glow(3)
  type1 = typing(timing.typing[0]); type2 = typing(timing.typing[1])
  const L = (k, ...a) => lines[k] = title(...a)
  L('know', 'You know what you want.', .5); L('now', 'Now your terminal does too.', .78)
  L('works', 'It works it out.', .74); L('yes', 'You say yes.', .74); L('answer', 'There’s your answer.', .74)
  L('does', 'It gets things done.', .74); L('wifi', 'Now turn off the Wi-Fi.', .86); L('nothing', 'Nothing changes.', .74)
  L('never', 'It never leaves your computer.', .72)
  L('name', 'Synapse', 1.75, { weight: 650, spacing: -.05 }); L('tag', 'Your terminal. Your model. Your computer.', .42, { weight: 500, spacing: -.015, color: '#c3c8d1' })
  L('url', 'praveenchourasia01.github.io/synapse', .235, { mono: true, weight: 430, spacing: 0, color: '#8b919d' })
  L('real', 'Real sessions, at real speed.', .17, { weight: 450, spacing: 0, color: '#9aa0ac' })

  photos = photoArt.map(a => { const m = spritePlane(texture(640, 480, rounded(a)), 1.5, 1.125); m.material.uniforms.uGain.value = .82; scene.add(m); return m })
  folder = new THREE.Group(); scene.add(folder)
  folder.add(folder.rear = spritePlane(texture(800, 620, g => { g.fillStyle = '#5d6676'; g.beginPath(); g.roundRect(20, 40, 330, 160, 40); g.fill(); g.beginPath(); g.roundRect(20, 96, 760, 504, 44); g.fill() }), 2.9, 2.25))
  folder.add(folder.front = spritePlane(texture(800, 500, g => { const s = g.createLinearGradient(0, 0, 0, 500); s.addColorStop(0, '#b9c1ce'); s.addColorStop(1, '#828c9d'); g.fillStyle = s; g.beginPath(); g.roundRect(20, 20, 760, 460, 44); g.fill(); g.fillStyle = '#12151a'; g.font = '600 118px Geist'; g.letterSpacing = '-4px'; g.textAlign = 'center'; g.textBaseline = 'middle'; g.fillText('Goa', 400, 262) }), 2.9, 1.81))
  folder.front.position.set(0, -.2, .3); folder.rear.renderOrder = 1; folder.front.renderOrder = 4

  wifi = new THREE.Group(); scene.add(wifi)
  const bar = geo => { const m = new THREE.Mesh(geo, new THREE.MeshBasicMaterial({ color: WHITE })); wifi.add(m); return m }
  wifi.arcs = [bar(new THREE.SphereGeometry(.24, 32, 32)), ...[.85, 1.5, 2.15].map(r => { const g = new THREE.TorusGeometry(r, .135, 20, 64, Math.PI * .5); g.rotateZ(Math.PI * .25); const caps = [.25, .75].map(a => { const c = new THREE.SphereGeometry(.135, 20, 20); c.translate(Math.cos(a * Math.PI) * r, Math.sin(a * Math.PI) * r, 0); return c }); return bar(mergeGeometries([g, ...caps])) })]

  laptop = new THREE.Group(); scene.add(laptop)
  const outline = (w, h, r, th) => { const s = new THREE.Shape(), p = (s, w, h, r) => { s.moveTo(-w / 2 + r, -h / 2); s.lineTo(w / 2 - r, -h / 2); s.quadraticCurveTo(w / 2, -h / 2, w / 2, -h / 2 + r); s.lineTo(w / 2, h / 2 - r); s.quadraticCurveTo(w / 2, h / 2, w / 2 - r, h / 2); s.lineTo(-w / 2 + r, h / 2); s.quadraticCurveTo(-w / 2, h / 2, -w / 2, h / 2 - r); s.lineTo(-w / 2, -h / 2 + r); s.quadraticCurveTo(-w / 2, -h / 2, -w / 2 + r, -h / 2) }; p(s, w, h, r); const hole = new THREE.Path(); p(hole, w - th * 2, h - th * 2, r - th); s.holes.push(hole); return new THREE.ExtrudeGeometry(s, { depth: .05, bevelEnabled: false, curveSegments: 12 }) }
  laptop.mat = new THREE.MeshBasicMaterial({ color: '#c9ced8', transparent: true })
  laptop.add(new THREE.Mesh(outline(5.9, 3.75, .26, .055), laptop.mat))
  const base = new THREE.Mesh(outline(6.5, 3.1, .22, .05), laptop.mat); base.rotation.x = -Math.PI / 2 + .02; base.position.set(0, -1.95, 1.55); laptop.add(base)

  logo = star(1.08); logoGlow = glow(7)
  composer = new EffectComposer(renderer, new THREE.WebGLRenderTarget(W, H, { samples: 4, type: THREE.HalfFloatType }))
  composer.addPass(new RenderPass(scene, camera)); composer.addPass(bloom = new UnrealBloomPass(new THREE.Vector2(W, H), .3, .75, 1.0)); composer.addPass(new OutputPass())
  composer.addPass(look = new ShaderPass({ uniforms: { tDiffuse: { value: null }, uTime: { value: 0 }, uFade: { value: 1 }, uFlash: { value: 0 } },
    vertexShader: 'varying vec2 vUv; void main(){ vUv = uv; gl_Position = projectionMatrix * modelViewMatrix * vec4(position,1.); }',
    fragmentShader: `uniform sampler2D tDiffuse; uniform float uTime, uFade, uFlash; varying vec2 vUv;
      float n(vec2 p){ return fract(sin(dot(p, vec2(12.9898,78.233)) + uTime * 13.7) * 43758.5453); }
      void main(){ vec2 c = vUv - .5; float r = dot(c, c); vec2 o = c * r * .006;
        vec3 v = vec3(texture2D(tDiffuse, vUv + o).r, texture2D(tDiffuse, vUv).g, texture2D(tDiffuse, vUv - o).b);
        v *= 1. - r * .55; v += (n(gl_FragCoord.xy) - .5) * .016; v += uFlash * vec3(1., .82, .5) * exp(-r * 9.);
        gl_FragColor = vec4(v * uFade, 1.); }` }))
  window.duration = timing.bar * timing.bars
})()

const aim = (px, py, pz, lx, ly, lz) => { camera.position.set(px, py, pz); camera.lookAt(lx, ly, lz); camera.updateMatrixWorld() }
const hideAll = () => { for (const o of [net, small, sparkMain, sparkGlow, type1.group, type2.group, folder, wifi, laptop, logo, logoGlow, ...photos, ...Object.values(S).map(s => s.group), ...Object.values(lines)]) o.visible = false; floor.visible = true; camera.fov = 32 }

function panel(s, t, a, b, { y = .25, x = 0, z = 0, ry = 0 } = {}) {
  const k = out((t - a) / 1.1); s.group.visible = true; s.group.position.set(x, y + s.height / 2 - (1 - k) * .7, z); s.group.rotation.set((1 - k) * -.25, ry, 0)
  s.mesh.material.uniforms.uAlpha.value = clamp((t - a) / .35) * clamp((b - t) / .25)
}

window.seek = async t => {
  hideAll()
  const B = timing.bar; let flash = 0, fade = 1
  if (t < 8.4) {                                  // A spark, and what grows from it
    const grow = soft(span(t, 2.6, 8.0)), pull = soft(span(t, 3.2, 8.2)), dive = span(t, 7.75, 8.4) ** 3
    net.visible = t > 2.4; net.position.set(0, 3.4, 0); net.rotation.y = t * .07 - .3; net.scale.setScalar(1)
    net.uniforms.uGrow.value = grow * (net.reach + 1); net.uniforms.uTime.value = t; net.uniforms.uAlpha.value = 1; net.uniforms.uPulse.value = 1
    const beat = Math.exp(-((t % (B / 2)) * 4)), born = back((t - .5) / .9)
    sparkMain.visible = sparkGlow.visible = t > .5
    sparkMain.position.set(0, 3.4, 0); sparkGlow.position.copy(sparkMain.position); sparkMain.scale.setScalar(Math.max(.001, born * (.17 + .03 * beat))); sparkMain.rotation.z = (1 - born) * 2
    sparkGlow.scale.setScalar(born * (1.7 + beat * .9)); sparkGlow.material.opacity = .85
    at(lines.know, 0, 2.62, .2); lines.know.show(t, 1.25, 4.1)
    at(lines.now, 0, 3.3, 2.4); lines.now.show(t, 5.0, 7.7)
    const d = mix(mix(7.6, 16.5, pull), 1.2, dive)
    aim(Math.sin(t * .11 - .25) * d * .28, mix(3.15, 3.6, pull), d, 0, mix(3.05, 3.3, pull) + dive * .1, 0)
    lines.now.scale.setScalar(clamp((d - 2.4) / 14.1, .3, 1)) // the camera pulls back while this is read
    flash = dive * .9; fade = clamp(t / .8)
  } else if (t < 12 || t >= 19.2 && t < 21.6) {   // Close on the words
    const m = t < 12 ? type1 : type2, a = t < 12 ? 8.4 : 19.2, x = m.x(t) * CELL, p = span(t, a, m.enter), rush = span(t, m.enter - .22, m.enter) ** 2
    const look = mix(Math.min(x - 2.2, 4.1), x - 2.9, soft((t - m.turn - .2) / .9)); m.group.visible = true; m.draw(t); floor.visible = false
    aim(macro.x + look - 2 + p * 2, macro.y + mix(-1.1, .4, p), mix(11.2, 12.6, p) - rush * 3, macro.x + look, macro.y + .02, 0)
    camera.rotateZ(mix(-.035, .02, p)); flash = Math.exp(-(t - a) * 9) * .35 + Math.exp(-Math.abs(t - m.enter) * 26) * .3 + (t > m.turn ? Math.exp(-(t - m.turn) * 8) * .16 : 0)
  } else if (t < 19.2) {                          // The first session
    const s = S.space, l = t - 12, k = soft(l / 3.6); await s.play(s.rec.typed + l); panel(s, t, 11.85, 19.2)
    for (const [n, a, b] of [['works', 12.25, 14.35], ['yes', 14.45, 16.75], ['answer', 16.85, 19.1]]) { at(lines[n], 0, 5.86, 0); lines[n].show(t, a, b) }
    at(lines.real, 0, .62, 3.4); lines.real.show(t, 13, 18.6, .03)
    aim(mix(-7.2, 1.1, k) + l * .06, mix(1.7, 2.9, k), mix(13.2, 14.4, k) - l * .07, mix(-.5, 0, k), mix(2.5, 2.78, k), 0)
    flash = Math.exp(-l * 7) * .25
  } else if (t < 26.4) {                          // It moves the photos
    const s = S.photos, l = t - 21.6, k = soft(l / 4.6), run = 21.6 + 2.66; await s.play(s.rec.typed + l); panel(s, t, 21.45, 26.4, { x: -1.7, z: -1.6, ry: .2 })
    s.mesh.material.uniforms.uGain.value = mix(1, .62, soft((t - run) / .8))
    folder.visible = true; const f = back((t - 21.9) / .7), hit = i => run + .15 + i * .3 + .62
    let bump = 0; photos.forEach((_, i) => { if (t > hit(i)) bump += Math.exp(-(t - hit(i)) * 9) * .06 })
    folder.position.set(3.05, 1.42, 1.7); folder.rotation.y = -.28; folder.scale.setScalar(Math.max(.001, f) * (1 + bump))
    photos.forEach((m, i) => {
      const k0 = back((t - 22.9 - i * .08) / .7), u = soft((t - run - .15 - i * .3) / .62)
      m.visible = k0 > .01 && u < 1; m.renderOrder = u > .55 ? 2 : 5
      const a = V(-4.45 + i * 1.33, 1.72 + Math.sin(i * 2.1) * .2 + Math.sin(t * 1.3 + i) * .05, 2.2 + Math.cos(i * 1.7) * .3), c = V(3.05, 1.55, 1.85), h = V(mix(a.x, c.x, .65), 4.9, 2.8)
      m.position.set(0, 0, 0).addScaledVector(a, (1 - u) ** 2).addScaledVector(h, 2 * u * (1 - u)).addScaledVector(c, u * u)
      m.rotation.set(0, mix(-.12, -.28, u), mix(Math.sin(i * 3.3) * .1, .5, u * (1 - u) * 2)); m.scale.setScalar(Math.max(.001, k0) * mix(1, .62, u)); m.material.uniforms.uAlpha.value = clamp(k0 * 1.5) * clamp((26.4 - t) / .25)
    })
    for (const m of [folder.front, folder.rear]) m.material.uniforms.uAlpha.value = clamp((26.4 - t) / .25)
    at(lines.does, 0, 5.75, .5); lines.does.show(t, run - .1, 26.3)
    aim(mix(3.4, -1.5, k), mix(2.4, 2.9, k), 14.6 - l * .16, mix(.6, .3, k), 2.8, 0); flash = Math.exp(-l * 7) * .25
  } else if (t < 28.8) {                          // The Wi-Fi goes out, arc by arc
    const l = t - 26.4; wifi.visible = true; wifi.position.set(0, 1.35, 0); wifi.rotation.y = mix(-.5, .28, l / 2.4); wifi.scale.setScalar(.98)
    wifi.arcs.forEach((m, i) => { const off = 27.0 + (3 - i) * .3, k = t < off ? 1 : Math.exp(-(t - off) * 7) * (.5 + .5 * Math.sin(t * 90)) * .7; m.material.color.set('#e9eef8').multiplyScalar(mix(.028, 1.25, clamp(k))) })
    at(lines.wifi, 0, 4.75, 0); lines.wifi.show(t, 26.5, 28.75, .07)
    aim(mix(-1.8, 1.2, l / 2.4), 2.2, 13 - l * .35, 0, 2.6, 0)
  } else if (t < 33.6) {                          // And it still answers
    const s = S.notes, l = t - 28.8, k = soft(l / 4); await s.play(s.rec.typed + l); panel(s, t, 28.6, 33.6)
    at(lines.nothing, 0, 5.86, 0); lines.nothing.show(t, 30.9, 33.5)
    aim(mix(6.8, -1, k), mix(1.9, 2.9, k), 14.4 - l * .07, mix(.4, 0, k), 2.78, 0)
  } else if (t < 38.4) {                          // Everything stays inside
    const l = t - 33.6, gone = soft(span(t, 37.5, 38.4)); laptop.visible = small.visible = true; laptop.position.set(0, 2.32, 0); small.position.set(0, 2.32, .03); small.scale.setScalar(mix(1, .02, gone)); laptop.mat.opacity = 1 - gone
    laptop.rotation.y = small.rotation.y = 0; const g = small.uniforms; g.uGrow.value = out(l / 1.7) * (small.reach + 1); g.uTime.value = t; g.uAlpha.value = 1.15; g.uPulse.value = 1.1
    laptop.mat.color.set('#c9ced8').multiplyScalar(.75)
    at(lines.never, 0, 5.1, 0); lines.never.show(t, 34.0, window.plain ? 0 : 37.7)
    sparkMain.visible = sparkGlow.visible = true; sparkMain.position.set(0, 2.32, .1); sparkGlow.position.set(0, 2.32, .1); sparkMain.rotation.z = 0; sparkMain.scale.setScalar(.13 + gone * .2); sparkGlow.scale.setScalar(1.2 + gone * 3); sparkGlow.material.opacity = .8
    const k = soft(l / 4.8); aim(mix(-6, 2.2, k), mix(3.6, 2.6, k), mix(13.4, 12.8, k), 0, mix(2.5, 2.7, k), .3)
  } else {                                        // The name
    const l = t - 38.4, k = out(l / 1.3), up = soft(span(l, .15, 1.2)); logo.visible = logoGlow.visible = true
    logo.position.set(0, mix(3.1, 4.65, up), 0); logoGlow.position.copy(logo.position); logo.scale.setScalar(mix(.33, .72, k)); logo.rotation.z = (1 - out(l / 1.8)) * -Math.PI; logoGlow.scale.setScalar(4.4 + 7 * Math.exp(-l * 3)); logoGlow.material.opacity = .55 + .45 * Math.exp(-l * 3)
    at(lines.name, 0, 2.95, 0); lines.name.show(t, 38.95, 60); at(lines.tag, 0, 1.78, .1); lines.tag.show(t, 39.8, 60, .1); at(lines.url, 0, 1.12, .2); lines.url.show(t, 41.4, 60)
    aim(Math.sin(l * .12 - .4) * 1.6, 3.0, 13.2 - l * .12, 0, 2.95, 0); flash = Math.exp(-l * 4) * .5; fade = clamp((window.duration - t - .05) / 1)
  }
  if (window.pose) await window.pose()
  for (const g of glows) { g.quaternion.copy(camera.quaternion); g.material.uniforms.uA.value = g.material.opacity }
  sky.position.set(camera.position.x, 0, camera.position.z); camera.updateProjectionMatrix(); look.uniforms.uTime.value = t; look.uniforms.uFade.value = fade; look.uniforms.uFlash.value = flash
  composer.render()
}

// The picture people see before they press play.
window.thumbnail = async () => {
  window.pose = async () => {
    hideAll(); const s = S.space; await s.play(99); panel(s, 9, 0, 99, { x: 3.8, y: .35, z: -1.7, ry: -.42 }); s.mesh.material.uniforms.uGain.value = 1
    net.visible = true; net.position.set(1.5, 3.6, -8); net.uniforms.uGrow.value = 99; net.uniforms.uTime.value = 3.1; net.uniforms.uAlpha.value = .55
    logo.visible = logoGlow.visible = true; logo.position.set(-5.0, 4.7, 1); logo.rotation.z = 0; logo.scale.setScalar(.42); logoGlow.position.copy(logo.position); logoGlow.scale.setScalar(3.4); logoGlow.material.opacity = .6
    if (!lines.t1) { lines.t1 = title('Just tell', .8, { weight: 650, spacing: -.045 }); lines.t2 = title('your terminal.', .8, { weight: 650, spacing: -.045 }) }
    at(lines.t1, -4.14, 3.62, 1); lines.t1.show(9, 0, 99); at(lines.t2, -3.17, 2.78, 1); lines.t2.show(9, 0, 99)
    aim(0, 2.9, 14, 0, 2.75, 0)
  }
  await window.seek(42); look.uniforms.uFlash.value = 0; look.uniforms.uFade.value = 1; composer.render(); window.pose = null
}
if (location.search === '?play') ready.then(() => { const t0 = performance.now(), go = async () => { await seek((performance.now() - t0) / 1000); requestAnimationFrame(go) }; go() })
