import test from 'node:test';
import assert from 'node:assert/strict';
import { report } from './failures.mjs';

const current = { id: 3, run_number: 3, run_attempt: 2, workflow_id: 7 };
const job = { id: 42, name: 'validate', conclusion: 'failure', steps: [{ name: 'Run tests', conclusion: 'failure' }] };

test('links current failure and counts prior first-attempt failures even if reruns passed', () => {
  const data = {
    'runs/3/attempts/2/jobs': { jobs: [job] },
    'workflows/7/runs?per_page=60': { workflow_runs: [
      current, { id: 2, run_number: 2, run_attempt: 2, conclusion: 'success' },
      { id: 1, run_number: 1, run_attempt: 1, conclusion: 'failure' },
    ] },
    'runs/2/attempts/1/jobs': { jobs: [job] },
    'runs/1/attempts/1/jobs': { jobs: [{ ...job, name: 'other' }] },
  };
  const result = report('owner/project', current, key => data[key]);
  assert.match(result, /validate \/ Run tests/);
  assert.match(result, /3\/job\/42/);
  assert.match(result, /이전 실패 1회/);
  assert.match(result, /2\/attempts\/1/);
  assert.doesNotMatch(result, /누락/);
});

test('missing history is visible and does not hide the current failure', () => {
  const result = report('owner/project', current, key => {
    if (key.endsWith('/jobs')) return { jobs: [job] };
    throw Error('offline');
  });
  assert.match(result, /누락/);
  assert.match(result, /3\/job\/42/);
});
