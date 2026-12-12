const assert = require('node:assert/strict');
const fs = require('node:fs');

function counts(rows, mode) {
  assert.deepEqual(rows.map(row => row.i), [10, 50, 100], mode + ': incomplete preview samples');
  for (const row of rows) {
    assert.equal(row.previewMode, '--preview-' + mode);
    assert(Number.isSafeInteger(row.sets) && row.sets > 0, 'invalid Set count');
  }
  return rows.map(row => row.sets);
}

function compare(escapeRows, clickRows) {
  const esc = counts(escapeRows, 'esc');
  const click = counts(clickRows, 'click');
  for (const [mode, samples] of Object.entries({ esc, click })) {
    assert(!(samples[0] < samples[1] && samples[1] < samples[2]),
      mode + ': Set count grew at every checkpoint: ' + samples.join(', '));
  }
  assert(esc[2] <= click[2], 'more Sets after 100 Esc closes than clicks: ' + esc[2] + ' vs ' + click[2]);
}

if (require.main === module) {
  const read = file => fs.readFileSync(file, 'utf8').trim().split(/\r?\n/).map(line => JSON.parse(line));
  compare(read(process.argv[2]), read(process.argv[3]));
}
module.exports = compare;
