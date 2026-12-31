"""Writes music.wav, the soundtrack: everything is synthesized here.  uv run --with numpy python music.py"""
import json, wave
import numpy as np

SR, BAR = 48000, 8 / 3
BEAT, LENGTH = BAR / 4, 22 * BAR
rng = np.random.default_rng(7)
mix, wet = np.zeros((int(SR * (LENGTH + 4)), 2)), np.zeros((int(SR * (LENGTH + 4)), 2))

def hz(n): return 440 * 2 ** ((n - 69) / 12)

def put(sig, at, gain=1.0, pan=0.0, send=0.4):
    i = int(at * SR); sig = sig[: len(mix) - i]
    st = np.stack([sig * np.sqrt((1 - pan) / 2), sig * np.sqrt((1 + pan) / 2)], 1) * gain
    mix[i:i + len(sig)] += st; wet[i:i + len(sig)] += st * send

def piano(note, dur=3.0, bright=1.0):
    t = np.arange(int(SR * dur)) / SR; f = hz(note); s = 0
    for k in range(1, 9):
        fk = f * k * np.sqrt(1 + 0.0004 * k * k)
        if fk > 9000: break
        s = s + np.sin(2 * np.pi * fk * t + k) * np.exp(-t * (0.9 + 0.55 * k)) * bright ** (k - 1) / k ** 1.7
    knock = rng.normal(size=len(t)) * np.exp(-t * 260) * 0.05
    return (s + knock) * np.minimum(1, t / 0.004) * np.minimum(1, (dur - t) / 0.15)

def pad(notes, dur, bright=3):
    t = np.arange(int(SR * dur)) / SR; s = np.zeros(len(t))
    for n in notes:
        for d in (-0.06, 0.05):
            for k in range(1, bright + 1):
                s += np.sin(2 * np.pi * hz(n + d) * k * t + rng.uniform(0, 6)) / k ** 2.1
    env = np.minimum(1, t / 0.9) * np.minimum(1, (dur - t) / 0.9)
    return s * env / len(notes)

def bass(note, dur):
    t = np.arange(int(SR * dur)) / SR
    return (np.sin(2 * np.pi * hz(note) * t) + .25 * np.sin(4 * np.pi * hz(note) * t)) * np.minimum(1, t / .02) * np.exp(-t * .8) * np.minimum(1, (dur - t) / .1)

def kick():
    t = np.arange(int(SR * .4)) / SR
    return np.sin(2 * np.pi * (46 * t + 5 * (1 - np.exp(-t * 32)))) * np.exp(-t * 9)

def snap():
    t = np.arange(int(SR * .16)) / SR; n = rng.normal(size=len(t)); n = n - np.convolve(n, np.ones(12) / 12, 'same')
    return n * np.exp(-t * 34)

def hat():
    t = np.arange(int(SR * .05)) / SR; n = np.diff(rng.normal(size=len(t) + 1)); return n * np.exp(-t * 95)

def click():
    t = np.arange(int(SR * .03)) / SR
    return (rng.normal(size=len(t)) * .5 + np.sin(2 * np.pi * rng.uniform(1500, 2100) * t)) * np.exp(-t * rng.uniform(190, 260))

def rise(dur):
    t = np.arange(int(SR * dur)) / SR; n = np.cumsum(rng.normal(size=len(t))); n = n - np.convolve(n, np.ones(300) / 300, 'same')
    return n / np.abs(n).max() * (t / dur) ** 3

D, Bm, G, A = (50, [62, 66, 69, 73]), (47, [62, 66, 69, 71]), (43, [59, 62, 66, 71]), (45, [61, 64, 69, 71])
CHORDS = [D, D, Bm, G, D, Bm, G, A, G, D, Bm, G, None, Bm, G, D, A, Bm, G, D, D, D]
MOTIF = [(0, 2), (1, 3), (1.5, 1), (2.5, 2), (3, 0)]

put(piano(74, 3) * .5, 0.0, .16); put(piano(74, 3) * .5, BAR / 2, .12)
for b, c in enumerate(CHORDS):
    at = b * BAR
    if c is None:  # the Wi-Fi goes off: the music stops, one note stays
        put(piano(38, 5, .8), at, .30, 0, .9); put(piano(50, 5), at, .16, 0, .9); continue
    root, notes = c
    full, soft = 4 <= b < 12 or 14 <= b < 19, 13 <= b < 14
    if b >= 1 and b < 20: put(pad([n - 12 for n in notes], BAR + .9), at, .05 if b < 4 or soft else .085, 0, .6)
    if 1 <= b < 4 or soft:
        for i, n in enumerate(notes[:3]): put(piano(n, 3.5), at + i * .035, .15, (i - 1) * .25, .7)
        put(piano(root, 4, .7), at, .2, 0, .5)
    if full:
        for beat, i in MOTIF: put(piano(notes[i] + (12 if beat in (1.5, 3) else 0), 2.2), at + beat * BEAT, .17, (i - 1.5) * .25, .5)
        put(bass(root - 12, BEAT * 1.6), at, .34, 0, .05); put(bass(root - 12, BEAT * .9), at + 2.5 * BEAT, .26, 0, .05)
        for beat in (0, 2.5): put(kick(), at + beat * BEAT, .5, 0, .04)
        for beat in (1, 3): put(snap(), at + beat * BEAT, .12, .05, .35)
        for e in range(8): put(hat(), at + e * BEAT / 2, .035 if e % 2 else .02, .3, .1)
for b, up in ((3.25, .75), (13.25, .75)): put(rise(up * BAR), b * BAR, .07, 0, .5)
end = 19 * BAR
for i, n in enumerate([38, 50, 57, 62, 66, 69, 74]): put(piano(n, 7, .9), end + i * .045, .2, (i - 3) * .12, .9)
for i, n in enumerate([81, 78, 74]): put(piano(n, 5), end + BAR * .75 + i * BEAT, .1, .2, .9)

# Keys, at the moments they were really pressed.
for name, bar, start in (('space', 4, .62), ('photos', 9, .68), ('notes', 13, .7)):
    rec = json.load(open(f'recordings/{name}.json')); last = 0
    for t, _ in rec['events']:
        if start + .1 < t < rec['typed'] - .3 and t - last > .03:
            put(click(), bar * BAR + t - start + .35, .10, rng.uniform(-.2, .2), .08); last = t
    put(click(), bar * BAR + rec['typed'] - start + .35, .2, 0, .15)
for i in range(29): put(click(), 2 * BAR + .55 + i * .95 / 29, .06, 0, .08)

t = np.arange(int(SR * 2.6)) / SR
room = rng.normal(size=(len(t), 2)) * np.exp(-t * 2.4)[:, None]
room = np.apply_along_axis(lambda c: np.convolve(c, np.ones(5) / 5, 'same'), 0, room); room /= np.sqrt((room ** 2).sum(0))
size = 1 << int(np.ceil(np.log2(len(wet) + len(room))))
rev = np.fft.irfft(np.fft.rfft(wet, size, axis=0) * np.fft.rfft(room, size, axis=0), size, axis=0)[: len(mix)]
final = (mix + rev * .55)[: int(SR * LENGTH)]
fade = np.minimum(1, (LENGTH - np.arange(len(final)) / SR) / 1.6)[:, None]
final = np.tanh(final / np.percentile(np.abs(final), 99.9) * .85) * fade * .89
with wave.open('music.wav', 'wb') as w:
    w.setnchannels(2); w.setsampwidth(2); w.setframerate(SR); w.writeframes((final * 32767).astype('<i2').tobytes())
