import assert from 'node:assert/strict'
import { describe, it } from 'vitest'
import { formatBackupSize, formatBackupTime } from './backup_format'
import { logDetailEntries, logLevelClass, logSummary } from './log_format'
import { parseTopics } from './realtime_monitor'

describe('operations formatting', () => {
  it('formats backup sizes', () => {
    assert.equal(formatBackupSize(512), '512 B')
    assert.equal(formatBackupSize(2048), '2.0 KB')
    assert.equal(formatBackupSize(5 * 1024 * 1024), '5.0 MB')
    assert.equal(formatBackupSize(-1), 'Unknown')
  })

  it('reports a missing backup time', () => {
    assert.equal(formatBackupTime(undefined), 'Not available')
    assert.equal(formatBackupTime('not-a-date'), 'not-a-date')
  })

  it('summarizes log entries and keeps extra fields as text only', () => {
    assert.equal(logSummary({ id: '1', level: 'info', created: '' }), '(no message)')
    const rows = logDetailEntries({
      id: '1',
      level: 'error',
      created: '2027-01-01T00:00:00Z',
      message: 'boom',
      html: '<img src=x onerror=alert(1)>',
      meta: { a: 1 },
    })
    assert.deepEqual(rows, [
      ['html', '<img src=x onerror=alert(1)>'],
      ['meta', '{"a":1}'],
    ])
    assert.equal(logLevelClass('error'), 'level-error')
    assert.equal(logLevelClass('other'), 'level-info')
  })

  it('parses monitor topics', () => {
    assert.deepEqual(parseTopics(' posts, posts/abc\nposts '), ['posts', 'posts/abc'])
    assert.deepEqual(parseTopics('   '), [])
  })
})
