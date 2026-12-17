// V25 frontend tests: explorer URL building (web/shared/explorer.ts).
// Base form appends "/" + hash; template form replaces {tx}; empty
// config or hash yields no link. Node's built-in test runner.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { explorerTxUrl } from '../shared/explorer.ts'

test('base form appends the hash', () => {
  assert.equal(
    explorerTxUrl('https://explorer.example/tx', '0xabc'),
    'https://explorer.example/tx/0xabc',
  )
  assert.equal(
    explorerTxUrl('https://explorer.example/tx/', '0xabc'),
    'https://explorer.example/tx/0xabc',
  )
})

test('template form replaces {tx}', () => {
  assert.equal(
    explorerTxUrl('https://explorer.example/tx/{tx}', '0xabc'),
    'https://explorer.example/tx/0xabc',
  )
  assert.equal(
    explorerTxUrl('https://explorer.example/{tx}?tab=logs', '0xabc'),
    'https://explorer.example/0xabc?tab=logs',
  )
})

test('empty config or hash yields no link', () => {
  assert.equal(explorerTxUrl('', '0xabc'), '')
  assert.equal(explorerTxUrl('https://explorer.example/tx/{tx}', ''), '')
})
