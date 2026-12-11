import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import test from 'node:test'

test('image-size rejects a zero-length ICNS entry without blocking the event loop', () => {
  const input = Buffer.alloc(24)
  input.write('icns', 0, 'ascii')
  input.writeUInt32BE(input.length, 4)
  input.write('ic07', 8, 'ascii')
  input.writeUInt32BE(8, 12)
  input.write('ic08', 16, 'ascii')
  input.writeUInt32BE(0, 20)

  assertParserTerminates(input)
})

test('image-size rejects a zero-length JXL partial-stream box without blocking', () => {
  const input = Buffer.alloc(40)
  input.writeUInt32BE(12, 0)
  input.write('JXL ', 4, 'ascii')
  input.set([0x0d, 0x0a, 0x87, 0x0a], 8)
  input.writeUInt32BE(20, 12)
  input.write('ftyp', 16, 'ascii')
  input.write('jxl ', 20, 'ascii')
  input.writeUInt32BE(0, 24)
  input.write('jxl ', 28, 'ascii')
  input.writeUInt32BE(0, 32)
  input.write('jxlp', 36, 'ascii')

  assertParserTerminates(input)
})

test('image-size rejects a zero-length recognized HEIF box without blocking', () => {
  const input = Buffer.alloc(28)
  input.writeUInt32BE(20, 0)
  input.write('ftyp', 4, 'ascii')
  input.write('heic', 8, 'ascii')
  input.write('heic', 16, 'ascii')
  input.writeUInt32BE(0, 20)
  input.write('meta', 24, 'ascii')

  assertParserTerminates(input)
})

function assertParserTerminates(input) {
  const child = spawnSync(
    process.execPath,
    [
      '-e',
      `const { imageSize } = require('image-size')
       const assert = require('node:assert/strict')
       assert.throws(() => imageSize(Buffer.from(process.argv[1], 'base64')))`,
      input.toString('base64'),
    ],
    { timeout: 750, encoding: 'utf8' }
  )

  assert.equal(child.error, undefined, child.error?.message)
  assert.equal(child.status, 0, child.stderr)
  assert.notEqual(child.error?.code, 'ETIMEDOUT', 'malicious image blocked the Node.js event loop')
}
