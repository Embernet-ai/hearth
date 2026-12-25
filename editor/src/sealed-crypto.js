// Encrypted documents (K36). Everything here runs in the browser; the server only ever stores what these functions return.
// Key exchange is ML-KEM-1024, signatures are ML-DSA-87, the data cipher is AES-256-GCM, the passphrase stretch is Argon2id.
// The design, including lost keys, is in the codex: work/notes/2026-12-25-hearth-encrypted-documents-k36.md
import { ml_kem1024 } from '@noble/post-quantum/ml-kem.js'
import { ml_dsa87 } from '@noble/post-quantum/ml-dsa.js'
import { argon2idAsync } from '@noble/hashes/argon2.js'
import { hkdf } from '@noble/hashes/hkdf.js'
import { sha512 } from '@noble/hashes/sha2.js'
import { sha3_256, sha3_512 } from '@noble/hashes/sha3.js'

const enc = new TextEncoder()
const dec = new TextDecoder()
const ARGON = { m: 65536, t: 3, p: 1 }
export const ALG = 'ML-KEM-1024+AES-256-GCM+ML-DSA-87'

export const b64 = (u8) => {
  let s = ''
  for (let i = 0; i < u8.length; i += 0x8000) s += String.fromCharCode.apply(null, u8.subarray(i, i + 0x8000))
  return btoa(s)
}
export const unb64 = (s) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0))
const rand = (n) => crypto.getRandomValues(new Uint8Array(n))
const cat = (...a) => {
  const o = new Uint8Array(a.reduce((n, x) => n + x.length, 0))
  let i = 0
  for (const x of a) {
    o.set(x, i)
    i += x.length
  }
  return o
}
const u32 = (n) => new Uint8Array([(n >>> 24) & 255, (n >>> 16) & 255, (n >>> 8) & 255, n & 255])

async function aesKey(raw, usage) {
  return crypto.subtle.importKey('raw', raw, 'AES-GCM', false, usage)
}
async function seal(key32, plain, aad) {
  const nonce = rand(12)
  const ct = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv: nonce, additionalData: aad }, await aesKey(key32, ['encrypt']), plain))
  return { nonce, ct }
}
async function open(key32, nonce, ct, aad) {
  return new Uint8Array(await crypto.subtle.decrypt({ name: 'AES-GCM', iv: nonce, additionalData: aad }, await aesKey(key32, ['decrypt']), ct))
}

// ---- account keys ----

export function fingerprint(kemPk, sigPk) {
  const h = sha3_256(cat(kemPk, sigPk))
  const hex = [...h.subarray(0, 16)].map((b) => b.toString(16).padStart(2, '0')).join('')
  return hex.match(/.{4}/g).join(' ')
}

const RK_ALPHABET = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789'
export function recoveryKeyText(raw) {
  // 32 bytes as 52 characters of base32 (no 0 O 1 I), in groups of 4, so it can be read aloud and typed back
  let bits = ''
  for (const b of raw) bits += b.toString(2).padStart(8, '0')
  let out = ''
  for (let i = 0; i < bits.length; i += 5) out += RK_ALPHABET[parseInt(bits.slice(i, i + 5).padEnd(5, '0'), 2)]
  return out.match(/.{1,4}/g).join('-')
}
export function recoveryKeyBytes(text) {
  const s = text.toUpperCase().replace(/[^A-Z0-9]/g, '')
  let bits = ''
  for (const c of s) {
    const i = RK_ALPHABET.indexOf(c)
    if (i < 0) throw new Error('That recovery key has a character that is not part of one.')
    bits += i.toString(2).padStart(5, '0')
  }
  const out = new Uint8Array(32)
  for (let i = 0; i < 32; i++) out[i] = parseInt(bits.slice(i * 8, i * 8 + 8), 2)
  return out
}

async function kekFrom(passphrase, salt, p) {
  return argon2idAsync(enc.encode(passphrase.normalize('NFKC')), salt, { m: p.m, t: p.t, p: p.p, dkLen: 32 })
}

const privBytes = (k) => cat(u32(k.kemSk.length), k.kemSk, u32(k.sigSk.length), k.sigSk)
function privParse(b) {
  let i = 0
  const read = () => {
    const n = (b[i] << 24) | (b[i + 1] << 16) | (b[i + 2] << 8) | b[i + 3]
    i += 4
    const v = b.slice(i, i + n)
    i += n
    return v
  }
  const kemSk = read()
  const sigSk = read()
  return { kemSk, sigSk }
}

const AAD_PRIV = enc.encode('hearth-sealed-private-v1')

// createAccount makes both key pairs and seals the private halves twice: under the passphrase and under a recovery key.
// The record is what the server stores; recoveryKey is shown to the person once and kept nowhere.
export async function createAccount(passphrase) {
  const kem = ml_kem1024.keygen()
  const sig = ml_dsa87.keygen()
  const keys = { kemSk: kem.secretKey, kemPk: kem.publicKey, sigSk: sig.secretKey, sigPk: sig.publicKey }
  const salt = rand(16)
  const rk = rand(32)
  const kek = await kekFrom(passphrase, salt, ARGON)
  const a = await seal(kek, privBytes(keys), AAD_PRIV)
  const b = await seal(rk, privBytes(keys), AAD_PRIV)
  return {
    keys,
    recoveryKey: recoveryKeyText(rk),
    record: {
      kem_public: b64(kem.publicKey),
      sig_public: b64(sig.publicKey),
      fingerprint: fingerprint(kem.publicKey, sig.publicKey),
      alg: ALG,
      pass_wrap: { salt: b64(salt), m: ARGON.m, t: ARGON.t, p: ARGON.p, nonce: b64(a.nonce), ct: b64(a.ct) },
      recovery_wrap: { nonce: b64(b.nonce), ct: b64(b.ct) },
    },
  }
}

function withPublics(rec, priv) {
  return { ...priv, kemPk: unb64(rec.kem_public), sigPk: unb64(rec.sig_public) }
}

export async function unlockWithPassphrase(rec, passphrase) {
  const w = rec.pass_wrap
  const kek = await kekFrom(passphrase, unb64(w.salt), w)
  try {
    return withPublics(rec, privParse(await open(kek, unb64(w.nonce), unb64(w.ct), AAD_PRIV)))
  } catch (_) {
    throw new Error('That passphrase does not open your encryption keys.')
  }
}

export async function unlockWithRecovery(rec, recoveryKey) {
  const w = rec.recovery_wrap
  try {
    return withPublics(rec, privParse(await open(recoveryKeyBytes(recoveryKey), unb64(w.nonce), unb64(w.ct), AAD_PRIV)))
  } catch (e) {
    throw new Error(/character/.test(e.message) ? e.message : 'That recovery key does not open your encryption keys.')
  }
}

// passphraseWrap seals the same private keys under a new passphrase (a changed passphrase after a recovery, or on request).
export async function passphraseWrap(keys, passphrase) {
  const salt = rand(16)
  const kek = await kekFrom(passphrase, salt, ARGON)
  const a = await seal(kek, privBytes(keys), AAD_PRIV)
  return { salt: b64(salt), m: ARGON.m, t: ARGON.t, p: ARGON.p, nonce: b64(a.nonce), ct: b64(a.ct) }
}

// ---- documents ----

const aadDoc = (docId, rev) => enc.encode(`hearth-sealed-doc-v1|${docId}|${rev}`)
const sigInput = (docId, rev, nonce, ct) => sha3_512(cat(enc.encode(`hearth-sealed-sig-v1|${docId}|${rev}|`), nonce, ct))
const wrapInfo = enc.encode('hearth-sealed-wrap-v1')

async function wrapFor(docId, dek, person) {
  const { cipherText, sharedSecret } = ml_kem1024.encapsulate(unb64(person.kemPublic))
  const wk = hkdf(sha512, sharedSecret, enc.encode(docId), wrapInfo, 32)
  const w = await seal(wk, dek, enc.encode('hearth-sealed-wrap-v1|' + person.id))
  return { pid: person.id, kem: b64(cipherText), nonce: b64(w.nonce), dek: b64(w.ct) }
}

// sealDocument returns the envelope text the server stores. recipients lists everybody who may open it, the saver included,
// each {id, kemPublic}. dek is reused when given (an ordinary save), and made fresh for a new document or after a person is removed.
export async function sealDocument({ docId, rev, title, doc, dek, me, keys, recipients }) {
  const key = dek || rand(32)
  const plain = enc.encode(JSON.stringify({ title, doc }))
  const body = await seal(key, plain, aadDoc(docId, rev))
  const wraps = []
  for (const r of recipients) wraps.push(await wrapFor(docId, key, r))
  const sig = ml_dsa87.sign(sigInput(docId, rev, body.nonce, body.ct), keys.sigSk)
  const env = { v: 1, alg: ALG, rev, author: me, nonce: b64(body.nonce), ct: b64(body.ct), wraps, sig: b64(sig) }
  return { envelope: JSON.stringify(env), dek: key }
}

// openDocument decrypts an envelope for the signed-in person and checks the saver's signature against the saver's public key.
export async function openDocument({ docId, envelope, me, keys, authorSigPublic }) {
  const env = typeof envelope === 'string' ? JSON.parse(envelope) : envelope
  if (env.v !== 1 || env.alg !== ALG) throw new Error('This document was encrypted with a version this page does not know.')
  const mine = env.wraps.find((w) => w.pid === me)
  if (!mine) throw new Error('nokey')
  const ss = ml_kem1024.decapsulate(unb64(mine.kem), keys.kemSk)
  const wk = hkdf(sha512, ss, enc.encode(docId), wrapInfo, 32)
  let dek
  try {
    dek = await open(wk, unb64(mine.nonce), unb64(mine.dek), enc.encode('hearth-sealed-wrap-v1|' + me))
  } catch (_) {
    throw new Error('Your key does not open this document. It may have been shared before you reset your keys.')
  }
  const nonce = unb64(env.nonce)
  const ct = unb64(env.ct)
  let verified = false
  if (authorSigPublic) verified = ml_dsa87.verify(unb64(env.sig), sigInput(docId, env.rev, nonce, ct), authorSigPublic)
  let plain
  try {
    plain = await open(dek, nonce, ct, aadDoc(docId, env.rev))
  } catch (_) {
    throw new Error('The stored text does not match its key. It was changed outside Hearth.')
  }
  const p = JSON.parse(dec.decode(plain))
  return { title: p.title, doc: p.doc, dek, rev: env.rev, author: env.author, verified }
}
