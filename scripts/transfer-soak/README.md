# 네 경로의 GiB급 전송 검사

브라우저·FTP·SFTP·WebDAV에서 같은 스페이스에 파일을 동시에 올린다. 경로마다 저장 파일과 클라이언트가 내려받은 파일의 바이트 수와 SHA-256을 비교한다. 완료한 테스트 파일은 회차마다 디스크에서 지워 공간을 회수한다. 일반 CI에서는 이 검사를 실행하지 않는다.

## 실행

macOS 또는 Linux에서 저장소가 요구하는 Node.js, pnpm, Go와 `python3`, `ps`, `lsof`가 필요하다. 테스트 저장 위치에 기본 파일 크기의 6배 이상 여유 공간을 확보한다.

```sh
pnpm install --frozen-lockfile
pnpm exec playwright install chromium

soak_dir=$(mktemp -d)
python3 -B scripts/transfer-soak/build.py "$soak_dir/bin"

python3 -B scripts/transfer-soak/soak.py \
  --binary "$soak_dir/bin/cohesion" --sftp "$soak_dir/bin/sftp" \
  --output "$soak_dir/preflight" --bytes 16777216 --seconds 1 --sample-seconds 1 \
  > "$soak_dir/preflight.jsonl"

python3 -B scripts/transfer-soak/soak.py \
  --binary "$soak_dir/bin/cohesion" --sftp "$soak_dir/bin/sftp" \
  --output "$soak_dir/full" --sample-seconds 6 > "$soak_dir/full.jsonl"

python3 -B scripts/transfer-soak/report.py "$soak_dir/full.jsonl"
```

`build.py`는 프로덕션 앱을 빌드한다. `--source`로 의존성을 설치한 다른 Cohesion worktree를 지정할 수 있다. Go overlay로 테스트 바이너리의 HTTP·FTP·SFTP 리스너 세 곳을 `127.0.0.1`에 바인딩한다. FTP는 능동 모드를 사용하며 클라이언트의 데이터 리스너도 루프백에 바인딩한다. 실행 시작 때 `lsof`로 실제 리스너 주소를 검사한다. 서버 설정, SQLite, 계정, SSH 키, 스페이스는 매번 새 임시 디렉터리에 만든다. 실행이 끝나면 서버와 브라우저 로그를 보관한다.

기본 실행은 난수로 채운 1 GiB 파일을 8 GiB 쿼터의 한 스페이스에 올리고, 첫 회차를 시작한 시점부터 반복해서 최소 1,800초를 채운다. 실행 중인 마지막 회차는 완료할 때까지 기다린다. 브라우저는 Chromium에서 스페이스를 선택해 파일 입력으로 올리고 완료 응답과 파일 목록을 확인한다. 업로드 PATCH 요청마다 70 ms를 기다리며 브라우저 경로의 다운로드는 같은 계정의 HTTP 다운로드 엔드포인트를 사용한다. FTP·SFTP·WebDAV 업로드는 각각 40 MiB/s를 목표로 하며 같은 프로토콜로 다운로드한다.

`--mode soak`로 반복 전송만, `--mode faults`로 실패·복구 검사만 실행할 수 있다. `--quota-files`는 파일 크기 대비 스페이스 쿼터 배수다. `--rate`는 FTP·SFTP·WebDAV 업로드의 초당 목표 바이트 수이고, `--browser-delay-ms`는 브라우저 업로드 PATCH마다 기다리는 시간이다.

## 판정

- `transfer-passed`에 회차, 경로, 업로드·다운로드 바이트 수, SHA-256, 전송 시간을 남긴다. 실패는 `transfer-failed`에 계획 바이트 수와 오류를 남긴다. `round-passed`는 네 경로의 요청 시작부터 가장 먼저 업로드를 마친 시점까지 겹친 구간을 나타낸다. 주기 샘플에는 각 준비 파일의 실제 크기도 남긴다.
- 덮어쓰기의 용량 초과는 네 경로에서 거부되어야 한다. FTP 데이터 소켓 재설정, SFTP 연결 종료, WebDAV 요청 본문 중단에서도 원본의 디스크·원격 SHA-256이 같아야 한다.
- 브라우저 4 MiB와 프로토콜별 1 MiB가 저장된 상태에서 서버를 강제 종료한다. 재시작 후 FTP·SFTP·WebDAV 준비 파일을 회수하고, 브라우저 업로드는 이어올리기 오프셋을 확인한 뒤 소유자 요청으로 취소한다. 네 원본을 다시 대조한다.
- SQLite의 예약·준비 파일 기록·활성 세션과 두 디렉터리의 준비 파일이 0이어야 한다. 반복 전송과 재시작 검사의 끝에서 남은 용량 전체를 예약했다가 취소해 SQLite에 기록되지 않는 프로토콜 예약도 확인한다.
- `ps`의 RSS와 `lsof`의 숫자 파일 디스크립터를 주기 및 회차 종료 시 기록한다. 안정화 후 처음 다섯 회차와 마지막 다섯 회차의 유휴 RSS 중앙값, 샘플 범위, 마지막 유휴 측정값을 비교한다. OS가 집계한 상주 메모리와 표본 시점의 열린 디스크립터이며, Go 힙·클라이언트 메모리·샘플 사이의 순간 최대값은 측정 범위 밖이다.

## v0.10.0 실행 결과

2026-12-01 23:13:02–23:43:36 KST에 macOS arm64에서 커밋 `f528bb2`를 빌드해 1,833.888초 동안 34회 반복했다. 8 GiB 쿼터에서 경로당 1 GiB를 올리고 내려받았다. 136개 파일의 SHA-256이 클라이언트와 실제 저장 파일에서 모두 일치했다.

| 경로 | 성공 | 실패 | 업로드 | 다운로드 |
|---|---:|---:|---:|---:|
| 브라우저 | 34 | 0 | 34 GiB | 34 GiB |
| FTP | 34 | 0 | 34 GiB | 34 GiB |
| SFTP | 34 | 0 | 34 GiB | 34 GiB |
| WebDAV | 34 | 0 | 34 GiB | 34 GiB |
| 합계 | 136 | 0 | 136 GiB | 136 GiB |

각 회차의 네 경로 공통 업로드 구간은 25.606–25.744초였다. 4회차부터 별도로 물리 준비 파일 크기를 샘플링했고, 31개 회차에서 네 경로가 동시에 준비 파일에 쓴 시점을 128번 포착했다. 마지막 회차 후 기존 테스트 파일 3 GiB가 남아 있는 동일 프로세스에서 가용 용량 5 GiB 전체를 예약했다가 취소했다. 최종 SQLite 예약·준비 파일 기록·활성 브라우저 세션·디스크 준비 파일은 모두 0건이었다.

| 서버 측정 | RSS (KiB) | 파일 디스크립터 |
|---|---:|---:|
| 시작 직전 | 121,504 | 19 |
| 회차 종료 34회 | 14,528–49,296 | 17–19 |
| 주기 샘플 303회 | 16,016–68,336 | 17–33 |
| 마지막 회차 종료 | 28,464 | 17 |

처음 다섯 회차와 마지막 다섯 회차의 유휴 RSS 중앙값은 43,728 KiB에서 33,424 KiB로 낮아졌다. 열린 파일 디스크립터는 매 회차 17–19개로 돌아왔다. 이 판정은 표본을 얻은 단일 호스트와 전송 조건에 해당한다.

별도의 1 GiB 입력 검사에서 네 경로의 용량 초과 덮어쓰기와 세 프로토콜의 연결 중단이 원본을 보존했다. 네 경로의 준비 파일이 생긴 상태에서 서버를 강제 종료한 뒤, 재시작한 서버는 프로토콜 준비 파일 세 개를 회수하고 브라우저의 4 MiB 오프셋을 복구했다. 취소 후 원본 네 건의 SHA-256이 일치했고, 8 GiB를 다시 예약·취소한 시점에 SQLite 및 디스크 잔여가 0건이었다.

## 쿼터가 정확히 맞는 스페이스 재현

v0.10.0에서는 프로토콜 파일이 게시된 직후 사용량과 해제 전 예약에 같은 바이트가 잠깐 잡힐 수 있다. 회차에 필요한 크기만 허용한 스페이스에서 동시에 마무리하면, 추가 쓰기가 실제 용량에 들어가도 쿼터 초과로 거부될 수 있다. [후속 이슈 #307](https://github.com/lteawoo/Cohesion/issues/307)

```sh
python3 -B scripts/transfer-soak/soak.py \
  --binary "$soak_dir/bin/cohesion" --sftp "$soak_dir/bin/sftp" \
  --output "$soak_dir/exact-fit" --mode soak --quota-files 4 \
  --bytes 134217728 --rate 4194304 --browser-delay-ms 65 --seconds 120 \
  > "$soak_dir/exact-fit.jsonl"
```

macOS arm64에서 경로와 파일명의 표기를 고정한 상태로 재현했다. 4 GiB 쿼터에서 1 GiB씩 올린 첫 회차와 512 MiB 쿼터에서 128 MiB씩 올린 두 번째 회차를 각각 SFTP가 거부했다. 같은 512 MiB 조건의 별도 실행은 네 회차를 통과해 종료 순서에 따라 증상이 달라짐을 확인했다. 동기화 검사에서는 프로토콜 쓰기 두 건을 사용했다. 2바이트 쿼터에서 첫 번째 1바이트 파일이 게시되고 검색 인덱스를 갱신하는 동안 이전 1바이트 예약이 남아 두 번째 1바이트 쓰기가 거부되는 것을 세 번 확인했다.
