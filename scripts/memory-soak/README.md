# 스페이스와 전송 기록의 메모리 회귀 검사

macOS 또는 Linux에서 저장소의 Go, Node.js, pnpm과 Python 3, lsof, Playwright Chromium 및 WebM 썸네일용 ffmpeg를 준비한다. 루트에서 실행한다. 두 검사는 각각 임시 DB와 임시 폴더를 사용한다. 브라우저 검사는 빌드한 서버를 빈 포트로 실행한다. 힙에는 세션 정보가 남을 수 있으므로 결과는 로컬에서만 확인한다.

```sh
pnpm install --frozen-lockfile
pnpm exec playwright install chromium
pnpm build
out=$(mktemp -d)
echo "$out"
(cd apps/backend && COHESION_SOAK_OUTPUT="$out/go" go test -count=1 -timeout=90m -v -run '^TestMemorySoak$' .) >"$out/go.log" 2>&1
node scripts/memory-soak/browser.cjs "$out/browser" >"$out/browser.jsonl"
```

각 검사는 약 한 시간 걸린다. 준비 상태만 확인하려면 Go 명령에 `-short`, 브라우저 명령 끝에 `--short`를 추가한다. 새 실행마다 빈 상위 폴더를 사용한다. 일반 테스트에서는 출력 경로를 지정하지 않아 장시간 검사가 생략된다.

## 서버

1,000회에 걸쳐 스페이스 10,000개를 생성하고 목록과 사용량을 조회한 뒤 삭제한다. 매 회차 업로드 세션을 취소하고 WebDAV로 파일을 쓰고 읽어 내용을 비교한다. 기본 실행에서는 인덱싱 워커가 꺼져 있어 변경 알림이 대기열에 남는다.

감시 핸들과 인덱스 갱신을 함께 검사할 때는 아래 명령으로 실행한다. 수정 전후에 같은 모드를 사용한다. macOS에서는 공유 폴더의 상위 경로를 감시할 때 같은 경로에 있는 파일도 열릴 수 있다. 유휴 시 파일 수가 늘면 `lsof -nP -p <테스트 프로세스 PID>`로 파일 경로를 확인한다.

```sh
(cd apps/backend && COHESION_SOAK_INDEX=1 COHESION_SOAK_OUTPUT="$out/index" go test -count=1 -timeout=90m -v -run '^TestMemorySoak$' .) >"$out/index.log" 2>&1
```

```sh
grep 'sample ' "$out/go.log"
go tool pprof -top -inuse_space -base "$out/go/heap-0100.pb.gz" "$out/go/heap-1000.pb.gz"
go tool pprof -top "$out/go/goroutine-1000.pb.gz"
```

각 행은 회차, 경과 초, GC 후 힙 바이트와 객체 수, 고루틴 수, 열린 파일 수 순이다. 처음 100회로 유휴 범위를 정한다. 이후 50회 간격으로 고루틴과 열린 파일 수가 이 범위에서 한 개 이상 계속 벗어나는지 확인한다. 힙과 객체 수가 삭제된 ID 수에 비례해 계속 늘면 프로파일에서 할당 지점을 찾는다.

## 브라우저

그리드 선택 상태가 미리보기를 닫을 때마다 남는지 확인하려면 같은 이미지를 100회 열고 닫는다. 각 명령은 별도 브라우저를 사용한다.

```sh
node scripts/memory-soak/browser.cjs "$out/esc" --preview-esc > "$out/esc.jsonl"
node scripts/memory-soak/browser.cjs "$out/click" --preview-click > "$out/click.jsonl"
node scripts/memory-soak/compare.cjs "$out/esc.jsonl" "$out/click.jsonl"
```

10·50·100회에 출력하는 `sets`는 GC 후 페이지 전체의 Set 개수다. Esc에서만 반복 횟수에 비례해 늘면 두 모드의 힙 스냅샷에서 이전 선택 객체를 잡고 있는 이벤트 리스너와 콜백을 비교한다.

### 자동 회귀 검사

GitHub Actions의 Memory regression은 한국 시간 월요일 04시 17분에 예약된다. 관련 파일을 바꾼 PR과 수동 실행에서도 macOS 인덱서의 감시 해제·검색 갱신을 경쟁 검사로 3회 확인하고 두 미리보기 모드를 비교한다. 매주 실행하는 범위는 단축 검사다. 60분 검사는 별도로 진행한다.

표본이 누락되거나, 한 모드의 Set 수가 세 시점마다 연속으로 늘거나, 100회 종료 후 Esc가 버튼보다 많으면 실패한다. 페이지 전체를 세므로 실패 시 스냅샷의 참조 경로를 로컬에서 확인한다. CI에서는 집계만 출력하고 임시 힙 파일을 삭제한다.

### 60분 혼합 검사

폴더를 500회 왕복하고 이미지 500회와 동영상 100회를 열고 닫는다. 소형 업로드 1,000건에 Playwright가 HTTP 500을 반환한다. 브라우저 오류가 없어야 하고 마지막 전송 기록은 24건이어야 한다. 서버가 실제로 실패하는 상황은 이 검사에서 다루지 않는다.

10회마다 GC 후 힙과 DOM 노드, 리스너 수를 기록한다. Chromium 개발자 도구의 Memory에서 50·250·500회 힙 스냅샷을 불러와 Blob과 전송 파일명(probe-로 시작하는 txt 파일)의 잔존 수를 비교한다. 준비 구간 이후에도 같은 객체가 회차에 비례해 늘면 보유 경로를 확인한다. 시작과 끝의 힙 차이가 10%를 넘으면 중간 표본에서 증가가 지속되는지도 확인한다.
