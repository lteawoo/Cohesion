import { execFileSync } from 'node:child_process';
import { appendFileSync } from 'node:fs';

function failures(jobs) {
  return jobs.filter(job => job.conclusion === 'failure').flatMap(job => {
    const steps = job.steps.filter(step => step.conclusion === 'failure');
    return (steps.length ? steps : [{ name: '단계 정보 없음' }]).map(step => ({
      label: job.name + ' / ' + step.name,
      id: job.id,
    }));
  });
}

// Compare step names, not log text. Never copy raw tool output to the summary.
export function report(repo, current, api) {
  const jobs = (id, attempt) => failures(api('runs/' + id + '/attempts/' + attempt + '/jobs').jobs);
  const failed = jobs(current.id, current.run_attempt);
  const history = new Map();
  let checked = 0;
  let incomplete = false;
  try {
    const recent = api('workflows/' + current.workflow_id + '/runs?per_page=60').workflow_runs;
    for (const run of recent.filter(r => r.run_number < current.run_number).slice(0, 30)) {
      if (run.conclusion === 'failure' || run.run_attempt > 1) {
        const first = jobs(run.id, 1);
        for (const { label } of first) {
          if (!history.has(label)) history.set(label, []);
          history.get(label).push(run.id);
        }
      }
      checked++;
    }
  } catch {
    incomplete = true;
  }
  const base = 'https://github.com/' + repo + '/actions/runs/';
  const lines = [
    '## CI 실패 단계',
    '이번 실행 ' + current.run_attempt + '차 시도와 이전 ' + checked + '건의 첫 시도를 작업·단계 이름으로 비교합니다. 같은 단계라도 원인은 다를 수 있습니다.',
  ];
  if (incomplete) lines.push('이력 조회가 일부 누락되었습니다.');
  if (!failed.length) lines.push('실패 단계를 확인할 수 없습니다. 작업 로그를 확인하세요.');
  for (const { label, id } of failed) {
    const previous = history.get(label) ?? [];
    const links = previous.slice(0, 3).map(run => '[#' + run + '](' + base + run + '/attempts/1)');
    lines.push('- [`' + label.replace(/[`\r\n]/g, '') + '`](' + base + current.id + '/job/' + id +
      ') · 이전 실패 ' + previous.length + '회 ' + links.join(' '));
  }
  return lines.join('\n') + '\n';
}

if (import.meta.main ?? (import.meta.filename === process.argv[1])) {
  const { GITHUB_REPOSITORY: repo, GITHUB_RUN_ID: run, GITHUB_STEP_SUMMARY: file } = process.env;
  const api = endpoint => JSON.parse(execFileSync('gh', ['api', 'repos/' + repo + '/actions/' + endpoint],
    { encoding: 'utf8', timeout: 10000, maxBuffer: 8 << 20 }));
  const text = report(repo, api('runs/' + run), api);
  if (file) appendFileSync(file, text);
  console.log(text);
}
