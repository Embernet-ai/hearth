// encrypted documents: keys, sealing, sharing, signature, wrong key, tampering, recovery
import assert from 'node:assert/strict'
import { createAccount, unlockWithPassphrase, unlockWithRecovery, passphraseWrap, sealDocument, openDocument, recoveryKeyBytes, recoveryKeyText } from '../src/sealed-crypto.js'

const ann = await createAccount('correct horse battery staple')
const bob = await createAccount('another long passphrase')
assert.match(ann.recoveryKey, /^([A-Z2-9]{4}-){12}[A-Z2-9]{1,4}$/)
assert.equal(recoveryKeyText(recoveryKeyBytes(ann.recoveryKey)), ann.recoveryKey)

// the passphrase and the recovery key open the same keys; a wrong one fails
const k1 = await unlockWithPassphrase(ann.record, 'correct horse battery staple')
const k2 = await unlockWithRecovery(ann.record, ann.recoveryKey.toLowerCase())
assert.deepEqual(k1.kemSk, ann.keys.kemSk)
assert.deepEqual(k2.sigSk, ann.keys.sigSk)
await assert.rejects(() => unlockWithPassphrase(ann.record, 'wrong'), /does not open/)
await assert.rejects(() => unlockWithRecovery(ann.record, bob.recoveryKey), /does not open/)

// a new passphrase after recovery
const w = await passphraseWrap(k2, 'a brand new passphrase')
assert.deepEqual((await unlockWithPassphrase({ ...ann.record, pass_wrap: w }, 'a brand new passphrase')).kemSk, ann.keys.kemSk)

const pa = { id: 'ann', kemPublic: ann.record.kem_public }
const pb = { id: 'bob', kemPublic: bob.record.kem_public }
const doc = { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'launch codes 0451' }] }] }

const s1 = await sealDocument({ docId: 'd1', rev: 1, title: 'Plan', doc, me: 'ann', keys: ann.keys, recipients: [pa, pb] })
assert.ok(!s1.envelope.includes('launch'), 'plaintext must not be in the envelope')
assert.ok(!s1.envelope.includes('Plan'), 'the title must not be in the envelope')
const sigPub = Uint8Array.from(Buffer.from(ann.record.sig_public, 'base64'))
const oa = await openDocument({ docId: 'd1', envelope: s1.envelope, me: 'ann', keys: ann.keys, authorSigPublic: sigPub })
assert.equal(oa.title, 'Plan'); assert.deepEqual(oa.doc, doc); assert.equal(oa.verified, true)
const ob = await openDocument({ docId: 'd1', envelope: s1.envelope, me: 'bob', keys: bob.keys, authorSigPublic: sigPub })
assert.deepEqual(ob.doc, doc)

// a person with no wrap, a person with the wrong key, another document id, a flipped bit, a forged signature
const carl = await createAccount('carl')
await assert.rejects(() => openDocument({ docId: 'd1', envelope: s1.envelope, me: 'carl', keys: carl.keys }), /nokey/)
await assert.rejects(() => openDocument({ docId: 'd1', envelope: s1.envelope, me: 'bob', keys: carl.keys }), /does not open/)
await assert.rejects(() => openDocument({ docId: 'd2', envelope: s1.envelope, me: 'ann', keys: ann.keys }), /does not open|does not match/)
const env = JSON.parse(s1.envelope)
const bytes = Buffer.from(env.ct, 'base64'); bytes[3] ^= 1; env.ct = bytes.toString('base64')
await assert.rejects(() => openDocument({ docId: 'd1', envelope: env, me: 'ann', keys: ann.keys }), /does not match/)
const forged = await openDocument({ docId: 'd1', envelope: s1.envelope, me: 'ann', keys: ann.keys, authorSigPublic: Uint8Array.from(Buffer.from(bob.record.sig_public, 'base64')) })
assert.equal(forged.verified, false)

// a save reuses the key and bumps the revision; removing bob re-keys, and his old wrap cannot open the new text
const s2 = await sealDocument({ docId: 'd1', rev: 2, title: 'Plan 2', doc, dek: oa.dek, me: 'ann', keys: ann.keys, recipients: [pa, pb] })
assert.equal((await openDocument({ docId: 'd1', envelope: s2.envelope, me: 'bob', keys: bob.keys })).title, 'Plan 2')
const s3 = await sealDocument({ docId: 'd1', rev: 3, title: 'Plan 3', doc, me: 'ann', keys: ann.keys, recipients: [pa] })
await assert.rejects(() => openDocument({ docId: 'd1', envelope: s3.envelope, me: 'bob', keys: bob.keys }), /nokey/)
assert.notDeepEqual(s3.dek, oa.dek)
console.log('sealed: ok')
