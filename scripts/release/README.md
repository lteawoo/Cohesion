# 릴리즈 전 CI 확인

저장소 루트에서 Node 24와 인증된 GitHub CLI를 사용한다. GitHub Actions 실행 목록을 읽을 수 있어야 한다.

배포 후보를 준비할 때 [cohesion-release-notes](../../.agents/skills/cohesion-release-notes/SKILL.md)로 `.github/release-notes/vX.Y.Z.md`에 한영 요약을 작성한다. 태그와 일치하는 파일만 GitHub 본문 상단에 붙는다. 파일이 없으면 기존 자동 본문과 하단 링크를 유지한다.

1. 배포할 커밋을 체크아웃하고 `git status -sb`로 작업 상태를 확인한다.
2. `node scripts/release/require-ci.mjs`로 현재 커밋의 CI를 조회한다. 이 명령은 태그를 만들지 않는다.
3. 릴리즈 승인을 받은 뒤 `pnpm release:tag vX.Y.Z`에 실제 버전을 넣어 실행한다. 같은 커밋의 최신 main push CI가 성공하면 해당 커밋에 로컬 태그를 만든다.
4. `git show --no-patch vX.Y.Z`로 대상과 버전을 확인한다. `git push origin refs/tags/vX.Y.Z`는 실제 배포를 시작한다.

PR에서 통과한 결과만 있거나 실행 기록이 없으면 중단한다. 대기 중인 CI가 있으면 완료를 기다린다. 실패 또는 취소 시 해당 실행을 조사한다. 조회 오류는 GitHub CLI 로그인, 저장소와 Actions 읽기 권한을 확인한다.

직접 만든 태그까지 로컬에서 막지는 않는다. 이 변경을 포함한 리비전의 Release 워크플로는 의존성 설치 전과 GoReleaser 실행 직전에 다시 검사한다. 이미 실행한 워크플로를 재실행할 때도 동일하게 적용된다.

## 실패 조사

CI의 failure-summary 작업은 실패 단계와 같은 이름의 작업 및 단계가 이전 30회 첫 시도에서 실패한 횟수를 표시한다. 재실행으로 통과해도 첫 실패는 집계한다. 단계가 같아도 원인은 다를 수 있으므로 연결된 원본 로그에서 실패한 테스트를 확인한다.

- `node --test scripts/release/require-ci.test.mjs scripts/ci/failures.test.mjs`로 태그 검사와 실패 집계를 확인한다.
- `apps/backend`에서 `go test -v -count=2 -run 'TestRepresentativeVideoPosters|TestPublishCompleteToolPair' ./internal/space/handler`를 실행한다. fd 입력을 지원하는 FFmpeg와 ffprobe가 없으면 대표 장면 검사가 건너뛰어진다. Windows에서는 CI의 미디어 도구 준비 단계를 따른다.
- `apps/backend`에서 `go test -count=5 -run '^Test(ProtocolClients|FTPTransferRejection)$/^(listener_lifecycle|FTP_binary_modes)$' .`로 제어 채널 거절과 실제 연결 종료를 확인한다.
- 루트에서 `pnpm -C apps/frontend exec vitest run DirectorySetupModal useVideoSubtitles PermissionSettings --sequence.shuffle --sequence.seed=1`의 시드를 바꾸며 반복한다.
