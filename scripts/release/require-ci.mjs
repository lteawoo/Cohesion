import { execFileSync } from 'node:child_process';

function run(command, ...args) {
  return execFileSync(command, args, { encoding: 'utf8', timeout: 30000 }).trim();
}

export function checkRelease({ repo, sha, tag, execute = run }) {
  if (!/^[\w.-]+\/[\w.-]+$/.test(repo) || !/^[a-f0-9]{40}$/.test(sha)) {
    throw new Error('저장소와 커밋을 확인하세요.');
  }
  if (tag !== undefined && !/^v\d+\.\d+\.\d+$/.test(tag)) {
    throw new Error('태그는 v1.2.3 형식이어야 합니다.');
  }
  const endpoint = 'repos/' + repo + '/actions/workflows/ci.yml/runs?event=push&branch=main&head_sha=' + sha + '&per_page=1';
  const [latest] = JSON.parse(execute('gh', 'api', endpoint)).workflow_runs;
  if (latest?.head_sha !== sha || latest.head_branch !== 'main' || latest.event !== 'push'
      || latest.status !== 'completed' || latest.conclusion !== 'success') {
    const reason = latest ? [latest.status, latest.conclusion, latest.html_url].filter(Boolean).join(' ') : '실행 기록 없음';
    throw new Error(sha + ' main CI 성공을 확인할 수 없습니다. ' + reason);
  }
  if (tag !== undefined) execute('git', 'tag', '-a', tag, sha, '-m', tag);
  return latest.html_url;
}

if (import.meta.main ?? (import.meta.filename === process.argv[1])) {
  try {
    const args = process.argv.slice(2);
    if (args.length && (args.length !== 2 || args[0] !== '--tag')) {
      throw new Error('사용법: node scripts/release/require-ci.mjs [--tag v1.2.3]');
    }
    const sha = run('git', 'rev-parse', 'HEAD');
    const repo = process.env.GITHUB_REPOSITORY || run('gh', 'repo', 'view', '--json', 'nameWithOwner', '--jq', '.nameWithOwner');
    console.log('main CI 통과', checkRelease({ repo, sha, tag: args[1] }));
    if (args.length) console.log('로컬 태그 생성 완료', args[1], sha);
  } catch (error) {
    console.error('릴리즈를 중단합니다.', error.message);
    process.exitCode = 1;
  }
}
