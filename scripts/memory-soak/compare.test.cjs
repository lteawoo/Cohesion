const { test } = require('node:test');
const assert = require('node:assert/strict');
const compare = require('./compare.cjs');

function samples(mode, values) {
  return values.map((sets, index) => ({ previewMode: '--preview-' + mode, i: [10, 50, 100][index], sets }));
}

const click = samples('click', [89, 89, 89]);
const esc = samples('esc', [89, 89, 89]);

test('미리보기 종료 후 선택 객체 수가 유지된다', () => compare(esc, click));
test('이전 Esc 누적과 양쪽에서 함께 늘어나는 회귀를 감지한다', () => {
  const retained = [98, 138, 188];
  assert.throws(() => compare(samples('esc', retained), click), /grew/);
  assert.throws(() => compare(samples('esc', retained), samples('click', retained)), /grew/);
  assert.throws(() => compare(samples('esc', [89, 89, 90]), click), /more Sets/);
});
test('누락된 표본이나 잘못된 비교 대상을 통과시키지 않는다', () => {
  assert.throws(() => compare(esc.slice(1), click));
  assert.throws(() => compare(esc, esc));
  assert.throws(() => compare(esc, samples('click', [89, 89, null])));
});
