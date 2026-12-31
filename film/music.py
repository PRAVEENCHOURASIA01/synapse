"""Writes music.wav, the soundtrack. Every sound is synthesized here.
    uv run --with numpy --with scipy python music.py"""
import json, wave
import numpy as np
from scipy.signal import butter, sosfilt, fftconvolve, lfilter

SR = 48000
T = json.load(open('timing.json')); BAR = T['bar']; BEAT = BAR / 4; LENGTH = BAR * T['bars']
N = int(SR * (LENGTH + 5)); rng = np.random.default_rng(3)
bus = {k: np.zeros((N, 2)) for k in ('drums', 'bass', 'music', 'fx')}; room = np.zeros((N, 2)); echo = np.zeros((N, 2))

hz = lambda n: 440 * 2 ** ((np.asarray(n) - 69) / 12)
tt = lambda d: np.arange(int(SR * d)) / SR
def lp(x, f, o=2): return sosfilt(butter(o, min(f, SR * .45), 'low', fs=SR, output='sos'), x, axis=0)
def hp(x, f, o=2): return sosfilt(butter(o, f, 'high', fs=SR, output='sos'), x, axis=0)
def bp(x, a, b): return sosfilt(butter(2, [a, b], 'band', fs=SR, output='sos'), x, axis=0)
def ends(x, a=.004, r=.05):
    x = x.copy(); n = int(a * SR); m = int(r * SR); s = (slice(None),) + (None,) * (x.ndim - 1)
    x[:n] *= np.linspace(0, 1, n)[s]; x[-m:] *= np.linspace(1, 0, m)[s] ** 1.5; return x
def put(name, x, at, gain=1., pan=0., wet=0., delay=0.):
    if x.ndim == 1: x = np.stack([x * np.cos((pan + 1) * np.pi / 4), x * np.sin((pan + 1) * np.pi / 4)], 1) * 1.41
    i = max(0, int(at * SR)); x = x[:N - i] * gain
    bus[name][i:i + len(x)] += x; room[i:i + len(x)] += x * wet; echo[i:i + len(x)] += x * delay

# ---- Instruments
def keys(n, d=2.6, v=.7):
    """A soft electric piano: a tine, a warm body, a little tremolo between the ears."""
    t, f = tt(d), hz(n); amp = np.exp(-t * (1.0 + n * .012)); out = 0
    for det in (-.6, .6):
        w = 2 * np.pi * (f + det * .35) * t
        out = out + np.sin(w + (1.5 * v) * np.exp(-t * 3.2) * np.sin(w) + .32 * v * np.exp(-t * 13) * np.sin(w * 14.02))
    out = lp(out * amp * .5, 5200) + .22 * np.sin(np.pi * f * t) * amp
    trem = .16 * np.sin(2 * np.pi * 4.3 * t)
    return ends(np.stack([out * (1 + trem), out * (1 - trem)], 1), .003, .25)
def string(n, d=1.6, bright=.5, damp=.996):
    """A plucked string: noise going round a loop that softens it."""
    f = hz(n); p = SR / f - .5; k = int(p); frac = p - k; size = int(SR * d)
    burst = lp(rng.uniform(-1, 1, k + 1), 1200 + 7000 * bright, 1); x = np.zeros(size); x[:k + 1] = burst - burst.mean()
    a = np.zeros(k + 3); a[0] = 1; g = damp ** (110 / f); a[k] -= g * .5 * (1 - frac); a[k + 1] -= g * .5; a[k + 2] -= g * .5 * frac
    y = lfilter([1], a, x); y = hp(y, 90); return ends(y / (np.abs(y).max() + 1e-9), .001, .3)
def saws(notes, d, dark=700, bright=700, voices=5, attack=.6):
    t = tt(d); x = np.zeros((len(t), 2))
    for n in notes:
        for v in range(voices):
            f = hz(n + (v - (voices - 1) / 2) * .055); ph = (f * t + rng.random()) % 1; dt = f / SR; w = 2 * ph - 1
            m = ph < dt; q = ph[m] / dt; w[m] -= q + q - q * q - 1; m = ph > 1 - dt; q = (ph[m] - 1) / dt; w[m] -= q * q + q + q + 1
            pan = (v / (voices - 1) * 2 - 1) * .85; x[:, 0] += w * np.cos((pan + 1) * np.pi / 4); x[:, 1] += w * np.sin((pan + 1) * np.pi / 4)
    x /= len(notes) * voices ** .5; k = np.linspace(0, 1, len(t))[:, None] ** 1.6
    return ends(lp(x, dark, 2) * (1 - k) + lp(x, bright, 2) * k, attack, .5)
def choir(notes, d):
    t = tt(d); out = np.zeros((len(t), 2))
    for n in notes:
        for side in (0, 1):
            vib = 1 + .0045 * np.sin(2 * np.pi * (4.8 + rng.random() * .6) * t + rng.random() * 6) * np.minimum(1, t / .8)
            ph = np.cumsum(hz(n + rng.uniform(-.07, .07)) * vib) / SR; x = sum(np.sin(2 * np.pi * ph * k) / k for k in range(1, 22))
            out[:, side] += bp(x, 560, 920) + .55 * bp(x, 1000, 1400) + .16 * bp(x, 2500, 3100) + .12 * lp(x, 400)
    return ends(out / len(notes), .7, .9)
def low(n, d, drive=1.6):
    t = tt(d); w = 2 * np.pi * hz(n) * t; x = np.sin(w) + .35 * np.sin(2 * w) * np.exp(-t * 4) + .14 * np.sin(3 * w) * np.exp(-t * 7)
    return ends(np.tanh(x * drive) / drive * np.exp(-t * .55), .006, .06)
def kick(): t = tt(.42); return ends(np.tanh(1.5 * np.sin(2 * np.pi * (47 * t + 4.4 * (1 - np.exp(-t * 38)))) * np.exp(-t * 8)) + .22 * hp(rng.normal(size=len(t)), 2500) * np.exp(-t * 420), .0005, .08)
def clap():
    t = tt(.32); n = np.stack([bp(rng.normal(size=len(t)), 900, 5200) for _ in 'lr'], 1)
    e = sum(np.where(t > o, np.exp(-(t - o) * 260), 0) for o in (0, .011, .023)) * .6 + np.where(t > .03, np.exp(-(t - .03) * 19), 0); return ends(n * e[:, None], .0005, .05)
def shaker(v=1): t = tt(.09); return ends(bp(rng.normal(size=len(t)), 5200, 11500) * np.minimum(1, t / .012) * np.exp(-t * 48) * v, .001, .02)
def snap(): t = tt(.16); return ends((np.sin(2 * np.pi * 1750 * t) * .5 + bp(rng.normal(size=len(t)), 1300, 3400)) * np.exp(-t * 46), .0005, .03)
def sweep(d, a, b, up=True):
    t = tt(d); k = t / d; x = np.stack([rng.normal(size=len(t)) for _ in 'lr'], 1); out = np.zeros_like(x); parts = 14
    for i in range(parts):
        c = a * (b / a) ** (i / (parts - 1)); w = np.exp(-((k * (parts - 1) - i) ** 2) / 1.6); out += bp(x, c * .72, min(c * 1.4, 20000)) * w[:, None]
    return ends(out * ((k ** 2.2) if up else (1 - k) ** 2.2)[:, None], .01, .02)
def boom(d=2.2): t = tt(d); return ends(np.tanh(1.3 * np.sin(2 * np.pi * (36 * t + 6 * (1 - np.exp(-t * 14)))) * np.exp(-t * 2.1)), .001, .4)
def bell(n, d=3.): t = tt(d); f = hz(n); return ends(sum(a * np.sin(2 * np.pi * f * r * t) * np.exp(-t * q) for r, a, q in ((1, 1, 1.7), (2.756, .32, 3.4), (5.4, .13, 6.5), (.5, .25, 1.4))), .001, .4)
def key(): t = tt(.045); return ends(bp(rng.normal(size=len(t)), 1800, 6500) * np.exp(-t * 210) + .5 * np.sin(2 * np.pi * rng.uniform(175, 215) * t) * np.exp(-t * 95), .0004, .01)

# ---- The tune: E-flat major. Cm9, Abmaj9, Eb, Bb6/9
Cm, Ab, Eb, Bb = (36, [58, 62, 63, 67]), (32, [55, 58, 60, 63]), (39, [55, 58, 62, 65]), (34, [57, 60, 62, 65])
SONG = [Ab, Cm, Ab, Bb, Bb, Cm, Ab, Eb, Bb, Cm, Ab, None, Cm, Ab, Eb, Bb, Ab, Eb, Eb]
MELODY = {5: [(0, 75), (1.5, 74), (2, 70), (3, 67)], 6: [(0, 72), (1.5, 70), (2, 67), (3.5, 70)], 7: [(0, 75), (1, 77), (1.5, 79), (3, 74)], 9: [(0, 79), (1.5, 77), (2, 75), (3, 74)], 10: [(0, 75), (1.5, 74), (2, 72), (3, 70)], 14: [(0, 79), (1.5, 77), (2, 74), (3, 82)], 15: [(0, 81), (1, 77), (2, 74), (3, 77)]}
kicks = []
for b, chord in enumerate(SONG):
    at = b * BAR
    if chord is None:
        put('music', keys(48, 5, .3), at, .20, 0, .9); put('music', keys(55, 5, .3), at + BEAT * 2, .10, .2, .9); continue
    root, notes = chord
    full, half, open_ = b in (5, 6, 7, 9, 10, 14, 15), b in (12, 13), b < 5
    # chords
    if open_ and b < 3:
        for i, n in enumerate(notes): put('music', keys(n, 4, .45), at + i * .045 + .0, .20, (i - 1.5) * .22, .55, .12)
        put('bass', low(root + 12, BAR), at, .10)
    if b in (3, 4, 8):
        for h in ((0, 1.5, 3) if b != 4 else (0, 1, 2, 2.5, 3, 3.5)):
            for i, n in enumerate(notes): put('music', keys(n, 1.1, .6), at + h * BEAT, .13, (i - 1.5) * .25, .3, .1)
    if full or half:
        for h, d, v in ((0, 1.6, .85), (1.5, .9, .6), (2.5, 1.5, .75)):
            for i, n in enumerate(notes): put('music', keys(n, d, v), at + h * BEAT + rng.uniform(0, .006), .13 if full else .11, (i - 1.5) * .28, .28, .06)
    if b >= 16:
        for i, n in enumerate(notes + [notes[0] + 12]): put('music', keys(n, 5, .5), at + i * .06, .17 if b < 18 else .11, (i - 2) * .2, .6, .1)
    # air behind everything
    dark, bright = (330, 520) if b < 3 else (450, 1900) if b < 5 else (2200, 2600) if full else (700, 1400) if half or b == 8 else (1500, 900)
    put('music', saws([n for n in notes], BAR + .5, dark, bright, attack=.5 if not full else .06), at, .085 if b < 5 else .105 if full else .08, 0, .35)
    if b in (6, 7, 10, 14, 15, 16, 17): put('music', choir([n + 12 for n in notes[:3]], BAR + .8), at - .05, .06, 0, .6)
    # plucked strings, running
    if 3 <= b < 17:
        run = [notes[0], notes[2], notes[3], notes[1] + 12, notes[3], notes[2], notes[0] + 12, notes[2]]
        for s in range(16):
            if (b < 5 or b == 8) and s % 2: continue
            v = (.075 if b < 5 else .13) * (1 if s % 4 == 0 else .62 + .2 * rng.random())
            put('music', string(run[s % 8] + 12, 1.1, .35 + .3 * (full), .993), at + s * BEAT / 4 + (s % 2) * .012, v, .55 * (-1) ** s, .22, .22)
    # low end and drums
    if full:
        for h, d in ((0, 1.3), (1.5, .45), (2.5, .9), (3.5, .42)): put('bass', low(root + (12 if h == 3.5 else 0) + (12 if root < 34 else 0), d * BEAT), at + h * BEAT, .30)
        for h in (0, 1.5, 2.5): put('drums', kick(), at + h * BEAT, .62); kicks.append(at + h * BEAT)
        for h in (1, 3): put('drums', clap(), at + h * BEAT, .25, 0, .22); put('drums', snap(), at + h * BEAT + .004, .10, .15, .2)
        for s in range(16): put('drums', shaker(1 if s % 4 == 2 else .45 + .2 * rng.random()), at + s * BEAT / 4 + (s % 2) * .014, .15, .3 if s % 2 else -.2, .03)
        if b in (7, 10, 15):
            for s in (13, 14, 15): put('drums', clap(), at + s * BEAT / 4, .06 + .03 * (s - 13), .2, .2)
    elif half:
        put('bass', low(root + (12 if root < 34 else 0), BAR * .95), at, .24)
        for h in ((0, 2.5) if b == 12 else (0, 1.5, 2.5)): put('drums', kick(), at + h * BEAT, .46); kicks.append(at + h * BEAT)
        for h in (1, 3): put('drums', snap(), at + h * BEAT, .13, .1, .35)
        if b == 13:
            for s in range(0, 16, 2): put('drums', shaker(.7), at + s * BEAT / 4, .08, .25)
    elif b >= 16: put('bass', low(root + (12 if root < 34 else 0), BAR), at, .22 if b < 18 else .12)
    for h, n in MELODY.get(b, []): put('music', bell(n, 1.8), at + h * BEAT, .085, .12, .5, .35); put('music', keys(n, 1.6, .9), at + h * BEAT, .12, -.1, .3, .25)

# ---- Sounds that belong to the pictures
put('fx', bell(82, 3.5), .5, .06, 0, .8, .3); put('fx', bell(87, 3.5), .62, .035, .2, .8, .3)          # the spark
for i in range(26): put('fx', string(int(rng.choice([75, 77, 79, 82, 84, 87, 89, 91])), .8, .7, .99), 2.7 + 5.2 * (i / 26) ** .75, .022 + .0009 * i, rng.uniform(-.9, .9), .5, .3)   # it grows
put('fx', sweep(1.9, 300, 9000), 8.4 - 1.9, .20, 0, .2); put('fx', boom(), 8.4, .30, 0, .1)
put('fx', sweep(1.6, 400, 12000), 12 - 1.6, .16, 0, .2)
for at, g in ((12, .5), (21.6, .32), (33.6, .5), (38.4, .55)): put('fx', boom(), at, g, 0, .12); put('fx', sweep(1.4, 9000, 500, False), at, .13, 0, .4)
put('fx', sweep(.9, 500, 9000), 21.6 - .9, .10, 0, .2); put('fx', sweep(1.5, 300, 11000), 33.6 - 1.5, .15, 0, .2); put('fx', sweep(1.1, 400, 7000), 38.4 - 1.1, .13, 0, .2)
for line in T['typing']:
    for i, at in enumerate(line['at']): put('fx', key(), at, .15 * rng.uniform(.75, 1), rng.uniform(-.25, .25), .06)
    put('fx', key(), line['enter'] - .02, .32, 0, .1); put('fx', low(43, .16), line['enter'] - .02, .16)
    m = line['at'][6] + .05; put('fx', bell(87, 1.6), m, .06, 0, .6, .4); put('fx', bell(94, 1.6), m + .05, .035, .3, .6, .4)
for i in range(5):                                                                                       # photos land in the folder
    at = 21.6 + 2.66 + .15 + i * .3; put('fx', sweep(.5, 700, 3800), at + .08, .06, -.6 + i * .2, .1); put('fx', low(50, .14), at + .6, .17, .4); put('fx', key(), at + .6, .14, .4, .1)
for i in range(4): put('fx', keys(63 - [0, 3, 5, 8][i], .9, .2), 27.0 + i * .3, .17, 0, .7); put('fx', snap(), 27.0 + i * .3, .05, 0, .5)    # the Wi-Fi goes out
for i, n in enumerate((75, 79, 82, 87)): put('fx', bell(n, 4.5), 38.95 + i * .15, .075, (i - 1.5) * .3, .8, .3)                           # the name
put('fx', bell(94, 4), 41.4, .025, .2, .9, .3)

# ---- Mixing
def verb(seconds, dark):
    t = tt(seconds); x = np.stack([rng.normal(size=len(t)) for _ in 'lr'], 1) * np.exp(-t * 6.9 / seconds)[:, None] * np.minimum(1, t / .02)[:, None]
    x = hp(lp(x, dark, 1), 220); return x / np.sqrt((x ** 2).sum(0))
hall = np.stack([fftconvolve(room[:, c], verb(2.9, 5200)[:, c])[:N] for c in (0, 1)], 1)
d = int(SR * BEAT * .75); e = hp(lp(echo, 3800), 300); tapped = np.zeros((N, 2))
for k in range(1, 6): tapped[d * k:] += (e if k % 2 else e[:, ::-1])[:N - d * k] * .45 ** k
time = np.arange(N) / SR; duck = np.ones(N)
for k in kicks:
    i = int(k * SR); m = min(int(.32 * SR), N - i); x = np.arange(m) / m; duck[i:i + m] = np.minimum(duck[i:i + m], .42 + .58 * x ** .7)
duck = duck[:, None]
music = hp(bus['music'], 130) * (.35 + .65 * duck)
full = bus['drums'] * .95 + bus['bass'] * .72 * (.2 + .8 * duck) + music + bus['fx'] + (hall * .62 + tapped * .8) * (.5 + .5 * duck)
full = hp(full, 28); full = full + .55 * bp(full, 1500, 5000) + .5 * hp(full, 6000, 1) - .16 * bp(full, 200, 420)
def glue(x, limit=.17, ratio=2.4):
    env = np.sqrt(lp((x ** 2).mean(1), 9, 1).clip(1e-10)); return x * np.where(env > limit, (env / limit) ** (1 / ratio - 1), 1)[:, None]
x = glue(full / np.percentile(np.abs(full), 99.9) * .75)
x = np.tanh(x * 1.25)
from scipy.ndimage import minimum_filter1d, uniform_filter1d
peak = np.abs(x).max(1); g = np.minimum(1, .84 / (peak + 1e-9)); g = uniform_filter1d(minimum_filter1d(g, 480), 480); x = (x * g[:, None])[:int(SR * LENGTH)]
x *= np.clip((LENGTH - time[:len(x)]) / 1.3, 0, 1)[:, None] ** .8
with wave.open('music.wav', 'wb') as w: w.setnchannels(2); w.setsampwidth(2); w.setframerate(SR); w.writeframes((x * 32767).astype('<i2').tobytes())
for n in (51, 63, 75): s_ = string(n, 1.5); F = np.abs(np.fft.rfft(s_, 1 << 19)); f = np.arange(len(F)) * SR / (1 << 19); w_ = (f > hz(n) * .94) & (f < hz(n) * 1.06); print('string', n, 'cents off %.1f' % (1200 * np.log2(f[w_][F[w_].argmax()] / hz(n))))
mono = x.mean(1); print('peak %.2f' % np.abs(x).max(), 'width %.2f' % (np.std(x[:, 0] - x[:, 1]) / np.std(mono)))
for b in range(0, 19): 
    s = x[int(b * BAR * SR):int((b + 1) * BAR * SR)].mean(1); F = np.abs(np.fft.rfft(s)) ** 2; f = np.fft.rfftfreq(len(s), 1 / SR)
    print(b, 'rms %.1f' % (20 * np.log10(s.std() + 1e-9)), ['%.0f' % (10 * np.log10(F[(f >= a) & (f < c)].sum() + 1e-9) - 10 * np.log10(F.sum())) for a, c in ((20, 120), (120, 500), (500, 2000), (2000, 6000), (6000, 16000))])
