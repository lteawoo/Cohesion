# backend

## 목적

백엔드는 Cohesion의 API 서버이자 파일 공유 런타임이다. 스페이스/파일 관리, 인증/권한, 감사 로그, 서버 설정, 상태 조회와 함께 WebDAV, FTP, SFTP 런타임을 제공한다.

## 스페이스 폴더 목록 전송

로컬 스페이스는 디렉터리 항목을 최대 1,024개씩 읽고 각 묶음에서 숨김 항목과 요청에 필요 없는 파일을 제외한다. 남은 항목이 4,096개 이상이면 256개 이상인 묶음에 대해 파일 크기와 수정 시각을 병렬로 조회할 수 있다. 서버 전체에서 추가 작업을 최대 3개로 제한하며 여유가 없으면 요청을 처리하는 쪽에서 직접 조회한다. 취소하면 진행 중인 파일 정보 조회가 끝난 뒤 부분 목록을 버린다.

로컬 탐색기에서 `X-Cohesion-Listing` 헤더가 있는 요청은 권한과 경로를 개별 확인한 뒤 첫 요청부터 5ms 동안 모은다. 사용자·스페이스·루트·상대 경로가 모두 같은 요청끼리 디렉터리를 한 번 읽고, 응답과 다음 조회용 식별자는 따로 만든다. 단독 요청에도 이 대기 시간이 추가된다.

일부 요청이 취소돼도 다른 요청이 있으면 읽기를 계속한다. 모두 취소되면 읽기를 중단한다. 읽기 시작 후 들어온 요청은 새로 조회하므로 파일 작업 직후 새로고침이 이전 읽기에 합쳐지지 않는다. 폴더 전용 조회와 원격 스토리지에는 적용하지 않는다.

로컬 목록은 디렉터리를 먼저 표시하고 같은 종류 안에서는 이름순으로 정렬한다. 스페이스의 루트 항목은 이름만, 하위 항목은 루트 기준으로 `/`를 사용한 상대 경로를 반환한다. 서버는 디렉터리 접근을 확인한 뒤 상위 경로를 한 번만 변환한다. 시스템 디렉터리 탐색에는 운영체제 경로를 사용한다.

복사·이동 대상 트리는 `/api/spaces/{id}/browse`에 `directoriesOnly=1`을 보낸다. 로컬 스페이스에서는 일반 파일의 크기와 수정 시각을 조회하지 않고 폴더만 반환한다. 기본 조회는 파일을 포함한다. 원격 저장소나 이전 서버가 전체 목록을 보내면 트리에서 폴더만 표시한다.

로컬 스페이스의 폴더 목록은 항목이 1,024개 이상이고 클라이언트가 gzip을 허용하며 비압축 전송을 더 선호하지 않을 때 gzip으로 전송한다. 작은 목록은 비압축 전송이 허용되면 원래 JSON을 보낸다. 두 방식 모두 거부하면 HTTP 406을 반환한다. 이 처리는 파일 다운로드와 미디어 스트리밍에 적용되지 않는다.

## 기술 스택

- Go
- 표준 `net/http` 기반 라우팅
- SQLite
- pnpm workspace 스크립트는 빌드/개발 실행 보조용

## 현재 구조

```text
apps/backend/
├── config/                       # 환경별 설정 파일
├── main.go                       # 서버 조립, 서비스 부팅
├── admin_password.go             # 기존 관리자 비밀번호 복구 CLI
├── cmd/updater/                  # 바이너리 교체, 재기동 검증, 롤백
├── build.js                      # 프론트 번들 포함 프로덕션 빌드
├── dev.js                        # 개발용 실행 보조
├── embed_dev.go
├── embed_prod.go
└── internal/
    ├── account/                  # 사용자/역할/권한 관리
    ├── audit/                    # 감사 로그 저장/조회/export/cleanup
    ├── auth/                     # 로그인, 세션, 권한 매핑
    ├── browse/                   # 시스템 디렉터리 탐색
    │   └── handler/              # /api/browse*
    ├── config/                   # /api/config
    ├── ftp/                      # FTP 런타임
    ├── platform/
    │   ├── database/             # DB 초기화/마이그레이션
    │   ├── logging/              # 운영 로그 포맷
    │   └── web/                  # 공용 HTTP 에러/핸들러 어댑터
    ├── sftp/                     # SFTP 런타임
    ├── spa/                      # SPA 정적 파일 서빙
    ├── libraryindex/             # 검색 색인 동기화, 영상 섬네일 큐와 작업 상태
    ├── space/                    # 스페이스, 파일 작업, 쿼터, 검색, 휴지통
    │   ├── handler/              # file dispatcher + upload/download/mutation/archive handlers
    │   └── store/
    ├── status/                   # /api/status
    ├── system/                   # 재시작/업데이트
    └── webdav/                   # WebDAV 런타임 및 핸들러
```

## 현재 지원 표면

- HTTP API
- WebDAV
- FTP
- SFTP

문서와 운영 가이드는 위 표면만 기준으로 유지한다. 제거되었거나 현재 저장소에 없는 프로토콜/스토리지 추상화는 활성 구조로 취급하지 않는다.

### FTP·SFTP·WebDAV 파일 작업

- 세 프로토콜은 계정 역할의 파일 권한과 스페이스 멤버십을 함께 적용한다. 일반 파일과 디렉터리를 제공하며, 심볼릭 링크와 내부 휴지통·업로드 임시 파일은 탐색 대상에서 제외한다.
- 파일을 쓰고 닫거나 이름을 바꾸거나 삭제하면 브라우저 검색에도 반영된다. FTP와 SFTP의 일반 이름 변경은 대상 이름이 이미 있으면 실패한다. SFTP의 POSIX 이름 변경 확장과 WebDAV의 명시적 Overwrite: T 이동은 기존 대상을 교체한다. 비어 있지 않은 디렉터리는 같은 볼륨에 임시로 보관하고 새 위치로 이동한 뒤 정리한다. 이동 실패 시 이전 대상을 복원한다. 다른 작성자가 그사이 같은 이름을 만들면 새 파일을 보존하고 이전 대상의 보관 경로를 서버 로그에 남긴다.
- 브라우저 업로드와 FTP·SFTP·WebDAV는 같은 스페이스 쿼터를 사용한다. 전송 중에는 기존 대상보다 커지는 바이트만 예약한다. 여기에는 SFTP에서 오프셋을 건너뛴 구간과 WebDAV `COPY`로 복사하는 폴더 전체가 포함된다. 한도를 초과하면 FTP는 552, SFTP는 쓰기 실패, WebDAV는 507을 반환한다.
- 파일은 대상 볼륨에서 준비한 뒤 전송이 끝나면 반영한다. 실패하거나 서버가 연결 중단을 감지하면 기존 파일을 보존하고 예약과 임시 파일을 정리한다. FTP에서 데이터 연결이 정상적으로 닫히면 전송 완료로 처리한다. 전송 중인 파일이 들어 있는 폴더는 전송이 끝난 뒤 이동하거나 삭제할 수 있다.
- 기존 파일을 덮어쓸 때 소유자와 그룹, 접근 권한을 보존한다. 하드 링크로 연결된 파일이나 상속 권한을 유지하며 임시 파일을 만들고 정리할 수 없는 폴더에서는 쓰기가 실패한다. 이어쓰기와 크기 변경에는 서버가 기존 파일을 읽을 수 있어야 한다.
- Windows에서 ACL을 지원하는 볼륨은 전송 중인 데이터에 서버 계정만 접근할 수 있도록 제한한다. 새 파일과 복사된 폴더는 반영 시 대상 폴더의 상속 권한을 적용한다.
- FTP·SFTP·WebDAV에서 명시적으로 삭제한 파일과 폴더는 웹 휴지통에서 원래 경로로 복원할 수 있다. FTP·SFTP는 서버가 내용을 확인할 수 있는 빈 폴더만 삭제한다. 서버가 읽을 수 없는 폴더는 삭제 요청이 실패한다. WebDAV `DELETE`는 폴더의 내용도 함께 휴지통으로 옮긴다.
- FTP의 데이터 전송은 액티브(PORT, EPRT, IPv4 LPRT)와 패시브(PASV, EPSV) 연결을 지원한다. 프로토콜을 중지하거나 서버 설정을 재시작하면 기존 연결과 전송도 종료된다. SFTP는 전송을 마칠 시간을 최대 3초 허용한다.
- SFTP의 파일 크기 변경을 지원한다. 호스트가 관리하는 소유자·접근 모드와 타임스탬프 변경 요청에는 미지원 오류를 반환한다.

## 주요 책임 경계

- `account`
  - 사용자 CRUD
  - 역할/권한 정의
  - 사용자별 스페이스 권한 저장
- `auth`
  - 로그인/세션 사용자 조회
  - 요청 권한 매핑
  - denied 감사 정책 연결
- `space`
  - 스페이스 생성/삭제/이름 변경
  - 브라우징, 업로드, 이동/복사, 다운로드, 휴지통
  - 쿼터 계산
  - 파일 검색
- `audit`
  - 감사 이벤트 저장
  - 조회/export/cleanup API
- `config`, `system`, `status`
  - 서버 설정
  - 재시작/업데이트
  - 런타임 상태 조회
- `webdav`, `ftp`, `sftp`
  - 공유 프로토콜 런타임

## 파일 검색

`GET /api/search/files`는 `q`와 `limit`(기본 80, 한 요청당 최대 400)을 받는다. 다음 페이지는 이전 응답의 `nextCursor`를 같은 조건의 `after`에 전달한다. 조건이 다르거나 형식이 잘못된 커서는 400을 반환한다. 응답의 `items`, `limit`, `hasMore`는 유지하며 마지막 페이지에서는 `nextCursor`를 생략한다.

- `spaceId`는 검색할 로컬 스페이스이고 `folder`는 이 스페이스의 루트 기준 상대 경로다. 지정한 폴더 아래의 항목만 검색한다.
- `kind`는 file, folder, image, video, audio, document, archive 중 하나다. 유형 분류는 확장자를 사용한다. `ext`는 대소문자를 구분하지 않는다.
- `minSize`와 `maxSize`는 양 끝값을 포함한 바이트 수다. 수정 시각은 유닉스 초 기준으로 `from` 이상, `until` 미만이다.
- `sort`는 relevance(기본), name, modTime, size를 지원한다. 관련도 외에는 앞에 `-`를 붙이면 내림차순이다. 동점이면 스페이스 이름, 경로, 스페이스 ID 순으로 비교한다.
- 요청마다 읽기 권한을 확인한다. `readableSpaceIds`는 검색 범위에서 현재 읽을 수 있는 스페이스 ID 목록이다. 커서는 조회 위치만 나타내며 데이터 변경 전 스냅샷을 유지하지 않는다.

## Space file handler 경계

- `internal/space/handler/file_handler.go`
  - `/api/spaces/{id}/files/{action}` dispatcher만 유지한다.
  - denied audit와 search-index dirty marking 같은 cross-cutting 후처리를 연결한다.
- `internal/space/handler/file_upload_handler.go`
  - multipart upload staging, conflict policy, quota reservation/finalize를 담당한다.
- `internal/space/handler/file_download_handler.go`
  - direct download, download ticket, multi-download ticket, ZIP streaming을 담당한다.
- `internal/space/handler/file_mutation_handler.go`
  - rename, create-folder, move/copy, trash lifecycle를 담당한다.
- `internal/space/handler/file_handler_shared.go`
  - path validation, quota invalidation, audit helper, search-index dirty marking, trash helper 같은 공통 로직만 둔다.
- `archive_download_job.go`, `download_ticket.go`
  - archive job/ticket 계약은 유지하고 file action handlers가 이를 조합한다.

## 실행 명령

```bash
# 전체 개발 서버
pnpm dev

# 백엔드만 개발 실행
cd apps/backend && go run .

# 백엔드 테스트
cd apps/backend && go test ./...

# 백엔드 빌드
cd apps/backend && pnpm build

# 릴리즈 설정 점검
pnpm release:check
```

### 로컬 빌드 캐시 정리

개발 서버와 빌드를 멈춘 뒤 저장소 루트에서 `pnpm clean:cache`를 실행한다. 루트와 두 앱의 `.turbo`, `apps/backend/tmp/gocache`만 지운다. 실행 파일, 웹 번들, DB, 비밀 파일과 로그는 유지한다. `pnpm clean`은 실행 파일과 내장 웹까지 지우므로 이후 `pnpm build`로 다시 빌드한다.

일회용 Go 진단 프로그램은 모듈 밖이나 `apps/backend/tmp/_diagnostics/`에 둔다. Git에서 무시하는 `tmp/`도 `go list ./...`에 포함될 수 있다. Go는 밑줄로 시작하는 하위 디렉터리를 패키지 탐색에서 건너뛴다.

## 설정/데이터 메모

- 환경 설정 파일: `apps/backend/config/config.dev.yaml`, `apps/backend/config/config.prod.yaml`
- SQLite 기본 경로는 개발에서 `apps/backend/config/dist/data/cohesion_dev.db`, 프로덕션에서 `<state-root>/data/cohesion.db`다.
- 프로덕션 상태 경로는 `COHESION_STATE_ROOT`로 지정한다. 미지정 시 macOS, Windows, Linux 일반 실행은 `~/.cohesion`을 사용한다. Linux의 `systemd` 및 `package` 설치 채널은 `/var/lib/cohesion`을 사용하며, 일반 실행도 홈 디렉터리를 찾을 수 없거나 root 계정에서 기존 `/var/lib/cohesion` 디렉터리가 있으면 그 경로를 사용한다. Linux Homebrew 서비스는 Formula에서 상태 경로를 지정한다.
- 서버 전송 상태:
  - ZIP 작업 상태와 업로드 용량 예약, 임시 파일 경로는 SQLite에 기록한다.
  - ZIP 파일은 프로덕션 `<state-root>/data/transfers/archives`, 개발 `dist/data/transfers/archives`에 보관한다. 프로세스 재기동 뒤에도 보존 기간이 남은 ZIP은 새 다운로드 요청으로 받을 수 있다.
  - 생성 중이던 ZIP 작업은 실패로 표시되며 탐색기 하단의 작업 패널에서 재시도할 수 있다. 중단된 multipart 업로드의 용량 예약과 기록된 임시 파일도 정리한다. 접근할 수 없는 임시 경로는 다음 정리 주기에 다시 확인한다.
  - 이어올리기 원본은 전송 상태 디렉터리의 `uploads/`에 보존한다. 대상 폴더에 완료용 임시 파일을 복사한 뒤 이름을 바꾸므로 게시 시 파일 한 개 분량의 추가 공간이 필요하다. 서버가 재시작되면 세션과 용량 예약을 복원한다.
  - 마지막 성공 청크로부터 24시간이 지나면 세션이 만료된다. 정리 주기는 1분이다. 완료 결과는 24시간 동안 소유자가 다시 조회할 수 있다.

- 비밀키 초기화:
  - `COHESION_JWT_SECRET`을 지정하면 해당 값을 사용한다. 미지정 시 `COHESION_JWT_SECRET_FILE` 또는 기본 파일을 읽고, 파일에 키가 없으면 첫 기동에서 생성한 키를 같은 파일에 보관해 재사용한다. 기본 프로덕션 파일은 `<state-root>/secrets/jwt_secret`이며 프로덕션 키는 32자 이상이어야 한다.
  - SFTP host key는 `COHESION_SFTP_HOST_KEY_FILE` 우선, 별도 경로를 지정하지 않으면 프로덕션은 `<state-root>/secrets/`, 개발은 사용자 config 경로 또는 실행 파일 기준 `data/`를 사용한다.
- 주요 런타임 설정:
  - HTTP 포트
  - WebDAV on/off
  - FTP on/off 및 포트
  - SFTP on/off 및 포트
  - 감사 로그 보존 일수
  - `public_origin` (`/api/config`의 `publicOrigin`)은 다운로드 및 파일 요청 링크에 사용할 외부 HTTPS origin이다. 호스트와 선택적 포트만 지정한다. 저장 즉시 적용하며, 빈 값이면 현재 브라우저 주소를 사용한다.

## 관리자 비밀번호 복구

`admin_password.go`의 `cohesion admin reset-password`는 기존 설정과 DB를 열어 관리자 비밀번호를 재설정한다. Cohesion이 실행되는 컴퓨터의 대화형 터미널에서 서버와 같은 운영체제 계정과 상태 경로를 사용한다. 기본 Linux 패키지 서비스에는 `sudo -u cohesion env COHESION_STATE_ROOT=/var/lib/cohesion cohesion admin reset-password`를 사용한다.

표시된 데이터베이스 경로를 확인한다. 관리자가 한 명이면 Enter로 선택하고, 여러 명이면 목록에서 대상 아이디를 입력한다. 새 비밀번호를 두 번 입력한다. 입력은 화면에 표시되지 않으며 Ctrl+C로 취소할 수 있다. 완료 메시지가 표시되면 브라우저에서 새 비밀번호로 로그인한다.

## 브라우저 업로드 세션 API

모든 요청은 스페이스 파일 쓰기 권한이 필요하다. 세션 ID는 생성 계정과 스페이스에 귀속된다.

| 요청 | 동작 |
| --- | --- |
| `POST /api/spaces/{spaceId}/files/upload-sessions` | JSON으로 `path`, `filename`, `size`, 선택적 `conflictPolicy`를 보내면 세션 ID와 수신 위치를 반환한다. |
| `GET …/upload-sessions?id={id}` | 수신 위치 또는 완료 결과를 조회한다. |
| `PATCH …/upload-sessions?id={id}` | `Upload-Offset` 헤더와 길이가 정해진 바이너리 본문을 보낸다. 최대 4 MiB이며 위치가 다르면 409를 반환한다. |
| `POST …/upload-sessions?id={id}` | 전체 수신을 확인하고 파일을 게시한다. 대상 이름 충돌 시 같은 세션에 `conflictPolicy=rename\|overwrite\|skip`을 지정해 재시도할 수 있다. |
| `DELETE …/upload-sessions?id={id}` | 수신을 취소하고 임시 파일과 예약을 회수한다. |

## 스페이스별 파일 쓰기 권한

`GET /api/spaces`는 각 스페이스에 `can_write_files`를 반환한다. 계정 역할에 `file.write`가 있고 스페이스에 쓰기 권한이 있으면 참이다. 파일 복사와 이동은 원본과 대상 스페이스 모두에 이 권한이 필요하다.

## 스페이스 색인과 섬네일

서버를 시작하거나 스페이스를 추가하면 `internal/libraryindex`가 디렉터리를 읽어 SQLite 검색 색인을 갱신한다. 웹·파일 요청·FTP·SFTP·WebDAV를 통한 변경은 서버가 색인 서비스에 알린다. 서버 디스크에서 직접 바뀐 파일도 디렉터리 감시와 5분 주기 재검사로 반영한다. 스페이스 루트에 접근할 수 없으면 오프라인으로 표시하고, 다시 접근할 수 있을 때 재검사한다.

색인에서 지원하는 사진·영상을 발견하면 파일 버전에 맞는 섬네일을 예약한다. 워커가 사진을 축소하거나 FFmpeg로 영상 프레임을 추출해 SQLite에 보관한다. 탐색·검색·섬네일 조회는 큐의 순서를 유지한다. 워커는 파일 교체 시 새 버전을 처리하고, 재시작하면 중단된 작업을 이어간다.

- `GET /api/library/processing`은 관리자에게 FFmpeg 감지 상태와 스페이스별 대기·처리 중·미해결 파일 수를 제공한다. `GET /api/library/processing/{id}/failures`는 해당 스페이스의 미해결 파일을 상대 경로와 원인으로 나눠 조회한다. 집계는 영속 워커 상태를 읽으며 개인의 최근 결과 지우기, 활동 이력의 만료와 독립적이다.
- `GET /api/library/activity`는 읽을 수 있는 스페이스에서 실행 중인 작업, 대상 경로, 최근 실행별 성공·실패 수, 목록과 섬네일의 변경 번호를 반환한다. 작업 결과는 권한을 적용한 뒤 정렬한다.
- `POST /api/spaces/{id}/preview-status`는 상대 경로를 최대 128개 받아 준비된 섬네일의 경로와 버전을 반환한다. 읽기 권한이 필요하다.

- `GET /api/spaces/{id}/jobs`는 `file.read`와 해당 스페이스 읽기 권한을 확인한 뒤 색인 진행 상태, 발견한 항목 수, 섬네일 상태별 집계, 폴더별 집계와 최근 실패한 상대 경로를 반환한다. 다른 사용자가 업로드한 파일도 스페이스 집계에 포함된다. 개인 전송 내역과 업로더의 신원은 응답에 포함하지 않는다.
- `POST /api/spaces/{id}/jobs/retry`는 `file.write`와 스페이스 쓰기 권한을 확인한 뒤 해당 스페이스의 실패한 섬네일을 다시 큐에 넣고 204를 반환한다.
- `GET /api/spaces/{id}/preview?path={relativePath}&image=poster`는 현재 파일과 읽기 권한을 확인한 뒤 준비된 JPEG를 반환한다. 대기·처리 중에는 202와 `Retry-After`, 추출 실패·미지원 형식에는 415를 반환한다. 클라이언트가 `modified`와 `size`로 지정한 파일 버전이 바뀌었으면 409를 반환한다.

## 탐색기 파일 미리보기

`GET /api/spaces/{id}/preview?path={relativePath}`는 계정 역할에 `file.read`가 있고 해당 스페이스를 읽을 수 있는 로그인 사용자에게 파일 내용을 반환한다. 같은 경로의 `HEAD`는 본문 없이 응답 헤더를 반환한다. 재생 중 이어지는 범위 요청을 포함해 요청할 때마다 현재 권한을 확인한다. 탐색기와 같은 상대 경로를 사용하며, 심볼릭 링크와 내부 휴지통·업로드 임시 파일은 차단한다.

응답의 `X-Cohesion-Preview-Kind`는 `image`, `pdf`, `text`, `audio`, `video` 중 하나다. PDF는 권한을 확인할 때마다 Range 요청에 응답한다. UTF-8 텍스트는 최대 1 MiB 구간과 다음 바이트 위치를 반환하고, 다음 요청에서 원본 수정 시각과 크기를 대조한다. 사진은 `image=thumb`(256px)과 `image=screen`(1920px)을 지원한다. 이미지 디코딩은 2,400만 픽셀, 서버당 동시 변환 1건으로 제한한다. 이 응답에는 `Content-Disposition: attachment`를 설정한다.

원본 직접 재생 경로는 MP3(`audio/mpeg`), RIFF 정수 PCM WAV(`audio/wav`), H.264 영상과 AAC 오디오 트랙을 담은 MP4(`video/mp4`)를 지원한다. 오디오 트랙이 없는 H.264 MP4도 지원한다. 서버는 컨테이너 메타데이터로 형식을 판별하고 `Content-Disposition: inline`으로 원본을 스트리밍한다. 오디오·비디오에는 이미지·PDF 크기 제한이 적용되지 않는다. 유효한 바이트 범위 요청에는 206과 `Content-Range`를 반환한다. 실제 재생은 브라우저의 디코더 지원과 파일 상태에 따라 달라질 수 있다.

성공한 미리보기 응답에는 형식별 `Content-Type`과 `Cache-Control: private, no-store`를 설정한다. 미지원 형식은 415, 크기 한도 초과는 413을 반환한다.

## 비로그인 파일 요청

쓰기 권한이 있는 계정은 `/api/spaces/{spaceId}/files/file-requests?folder={path}`에서 자신이 만든 활성 링크를 조회하거나 생성한다. 생성 본문은 `days`(1~365일)와 `byteLimit`(바이트)이다. 같은 경로에 `DELETE`와 `id`를 보내면 링크가 닫힌다.

공개 요청은 `/api/file-drop`에 `X-File-Request`를 보낸다. GET은 제목과 만료 시각을 반환한다. 제출자는 독립적인 24바이트 난수를 base64url로 인코딩해 `X-Submission-Key`에 추가한다. POST는 `filename`과 `size`로 제출을 시작하거나 복구한다. GET은 수신 위치, PATCH는 4 MiB 이하의 청크와 `Upload-Offset`, PUT은 완료, DELETE는 취소에 사용한다.

링크마다 수신한 바이트와 진행 중인 예약량을 합산한다. 동시 제출은 최대 32개, 완료 파일은 링크당 최대 10,000개다. 스페이스 할당량도 적용한다. 완료 시 생성자의 쓰기 권한과 만료·폐쇄 상태를 재확인한다. 최종 파일은 대상 폴더 안의 준비 파일에 하드 링크를 만들어 게시하므로 하드 링크를 지원하는 볼륨이 필요하다.

## 비로그인 다운로드 링크

스페이스 `manage`와 전역 `file.read` 권한을 갖춘 계정이 다운로드 링크를 관리한다. `GET /api/spaces`의 `can_manage_download_links`는 로그인 계정이 해당 스페이스에서 링크를 관리할 수 있는지 나타낸다.

| 요청 | 동작 |
| --- | --- |
| `POST /api/spaces/{id}/files/download-links` | 파일 하나의 경로 `path` 또는 같은 폴더 파일 2~100개의 경로 목록 `paths`와 유효 일수 `days`(1~365)를 보내면 생성 시점의 사본과 링크를 만든다. |
| `GET /api/spaces/{id}/files/download-links` | 공간의 활성 링크를 조회한다. 선택적으로 `path`로 파일을 지정한다. |
| `DELETE /api/spaces/{id}/files/download-links?id={linkId}` | 관리자가 링크를 닫는다. 원본을 옮기거나 삭제한 뒤에도 이 요청으로 링크를 종료할 수 있다. |
| `GET /api/shared-file` | `X-Download-Link` 헤더로 이름·크기·만료 시각을 조회한다. 여러 파일을 공유한 경우 `items`에 파일 목록을 반환한다. |
| `POST /api/shared-file` | 폼 본문의 `token`으로 사본을 다운로드한다. 묶음에서는 `item`으로 1부터 시작하는 파일 번호를 지정하거나, 생략해 전체 ZIP을 받는다. |

링크마다 사본 크기만큼 서버 저장 공간이 필요하다. 스페이스에 할당량이 있으면 활성 사본과 생성 중인 사본의 합에도 같은 크기의 별도 한도가 적용된다. 이 한도나 사본 볼륨의 여유 용량을 초과하면 서버가 507을 반환한다. 서버는 사본을 최대 2개까지 동시에 준비하고, 준비 슬롯이 모두 사용 중이면 새 생성 요청에 429를 반환한다. 서버가 재시작되어도 사본과 링크가 유지된다. 새 요청마다 링크 상태와 발급자의 현재 권한을 확인한다. 원본 수정이나 삭제로는 공유가 종료되지 않으므로 공개를 끝낼 때는 링크를 닫는다.

사본은 전송 상태 루트의 `download-links/`에 보관한다. 서버 상태 경로와 스페이스를 별도 디렉터리로 구성하고, 외부에 제공하는 공간의 심볼릭 링크나 마운트가 서버 상태 디렉터리를 가리키지 않도록 한다. 이미 등록된 스페이스가 사본 보관 경로와 겹치면 새 링크 생성 요청은 409를 반환한다. 링크 폐쇄 후 즉시 사본 제거를 시도하며, 기동 시와 1분 주기로 만료된 사본과 정리가 남은 파일을 회수한다.

## 내 공유 API

웹의 내 공유 화면(`myShares`)은 이 API로 로그인 계정이 발급한 항목을 관리한다. 발급 이후에도 해당 스페이스에서 공유 권한이 있어야 한다. 다운로드 링크에는 `file.read`와 스페이스 `manage`, 파일 요청에는 `file.write`와 스페이스 `write` 권한이 필요하다.

| 요청 | 동작 |
| --- | --- |
| `GET /api/me/shares?view=active` | 스페이스 전체의 활성 다운로드 링크와 파일 요청을 `items` 배열로 반환한다. |
| `GET /api/me/shares?view=history` | 최근 90일간의 종료 내역을 종료 시각 내림차순으로 반환한다. |
| `PATCH /api/me/shares/{kind}/{id}` | `expires`에 Unix 초 단위 만료 시각을 보낸다. 만료 시각은 현재보다 늦고 최대 365일 뒤여야 한다. 공개 주소는 그대로 유지된다. |
| `DELETE /api/me/shares/{kind}/{id}` | 활성 공유를 종료하고 새 다운로드나 제출을 차단한다. |
| `DELETE /api/me/shares/history/{kind}/{id}` | 해당 종료 내역을 즉시 삭제한다. |

`kind`는 `download` 또는 `request`다. 각 항목에는 ID와 유형, 이름, 스페이스 ID와 이름, 파일 수 `itemCount`와 바이트 수 `byteCount`가 있다. 묶음은 첫 파일 이름과 전체 수량을 반환한다. 활성 항목은 `token`, `expires`, 설정된 `publicOrigin`을 제공한다. 단일 다운로드와 파일 요청에는 상대 `path`가 있고, 파일 요청에는 `byteLimit`도 있다. 내역에는 `reason`(`revoked` 또는 `expired`)과 `closedAt`만 추가한다. 변경 성공은 204이며 조회할 수 없거나 이미 종료된 활성 항목은 404를 반환한다.

탐색기에서 닫은 항목도 발급자의 내역에 기록된다. 예정 시각에 만료된 항목은 그 시각을 `closedAt`으로 사용한다. 서버는 종료 상태와 내역을 하나의 SQLite 트랜잭션으로 변경한다. 기동 시와 1분 주기로 만료 항목과 90일이 지난 내역을 정리한다. 업그레이드 시점에 활성인 항목부터 내역에 포함된다. 종료 내역에는 공개 토큰, 파일 경로, 사본을 저장하지 않는다. 종료 또는 내역 삭제 뒤에도 원본과 접수된 파일은 남는다.

## Browse API 경계

- `/api/browse/base-directories`, `/api/browse?path=...`
  - 시스템 디렉터리 탐색 전용
  - Space 생성 흐름에서 사용
  - `space.write` 권한 필요
- `/api/spaces/validate-root`
  - Space 생성 직전 root 경로 검증 전용
  - `valid`, `not_found`, `not_directory`, `permission_denied`, `reserved_storage_overlap` 결과를 HTTP 200으로 반환
  - `space.write` 권한 필요
- `/api/spaces/{id}/browse?path=...`
  - 선택한 스페이스 내부 탐색 전용. 파일 목록과 사이드바의 현재 폴더 및 하위 폴더 목록에 같은 응답을 사용한다.
  - 스페이스 권한 기준으로 접근 제어

`/api/browse`를 스페이스 내부 탐색 대체 경로로 쓰지 않는다.

`POST /api/spaces`는 같은 검증을 다시 수행한다. 읽기 권한 거부와 내부 저장 영역 중첩은 각각 `permission_denied`, `reserved_storage_overlap` 코드가 포함된 HTTP 403을 반환한다. 중첩은 내부 저장 영역과 같은 폴더, 상위 폴더, 하위 폴더에 적용되며 읽을 수 있는 폴더는 시스템 디렉터리 탐색에서 계속 열 수 있다. 이미 생성된 Space는 이후 OS 권한이 사라져도 레코드를 유지하고 browse 시점에 현재 접근 오류를 표시한다.

## 운영 로그

- `<runtime-root>`는 `COHESION_RUNTIME_ROOT`로 지정한다. 기본값은 실행 파일이 있는 디렉터리다. PID 파일은 `<runtime-root>/cohesion.pid`, 재시작·업데이트 상태는 기본적으로 `<runtime-root>/data/system-status.json`에 기록한다.
- 운영 로그는 `<runtime-root>/logs/app.log`에 남는다. 업데이터가 백그라운드에서 시작한 프로세스의 표준 출력·오류도 이 파일에 기록한다.
- 접근 로그: `<runtime-root>/logs/access.log`
- 업데이터 로그: `<runtime-root>/logs/updater.log`
- 기본 Air 개발 경로에서는 실행 파일이 `apps/backend/tmp/main.exe`이므로 로그 위치는 `apps/backend/tmp/logs/*`이다.

운영 상태/부팅/경고/오류는 운영 로그에서 보고, 요청 단위 추적은 접근 로그에서 본다.

```bash
# 라이프사이클 이벤트 추적
rg "event=(boot\\.|config\\.loaded|db\\.ready|service\\.ready|server\\.)" apps/backend/tmp/logs/app.log

# 오류 확인
rg "level=(ERROR|FATAL)" apps/backend/tmp/logs/app.log

# 접근 로그 확인
tail -f apps/backend/tmp/logs/access.log
```

## 직접 설치본 업데이트

Linux와 Windows의 직접 설치본은 앱에서 업데이트할 수 있다. `internal/system`이 릴리스와 체크섬을 확인한 뒤 `cmd/updater/`에서 빌드한 `cohesion-updater`에 전환을 넘긴다. 업데이터가 기존 PID의 종료를 기다리고 바이너리를 교체한 다음 기존 인자와 작업 디렉터리로 서버를 시작한다. 새 버전과 상태 응답을 확인할 수 없으면 이전 바이너리를 복원하고 재기동한다.

## 검증 기준

백엔드 변경 후 기본 검증 경로:

```bash
cd apps/backend && go test ./...
pnpm release:check
```

프론트와 계약이 바뀌는 작업이면 프론트 타입체크/테스트도 함께 확인한다.

## 문서 유지보수 체크리스트

- `internal/*`의 안정적인 패키지 경계나 주요 책임이 바뀌면 `docs/backend.md`를 같이 갱신한다.
- 지원 프로토콜, 설정 필드, 로그 경로, 운영 명령이 바뀌면 "현재 지원 표면", "실행 명령", "설정/데이터 메모"를 다시 맞춘다.
- `/api/browse*`, `/api/spaces/*`, `/api/status`, `/api/config` 같은 운영 핵심 경계가 바뀌면 관련 API 설명을 검토한다.

### 선택 설치형 미디어 변환

Windows에서는 실제 설정 파일이 있는 디렉터리의 `media-tools`에 정적 빌드의 `ffmpeg.exe`와 `ffprobe.exe`를 둘 수 있다. 영상 섬네일은 구형 FFmpeg에서 파이프 입력을 사용한다. 설정 폴더의 도구와 서비스 PATH를 변경한 뒤 재시작하면 도구 문제로 실패했던 섬네일을 다시 처리한다. 영상 스트리밍을 사용하려면 서버에 seek 가능한 `fd:` 입력을 지원하는 FFmpeg와 ffprobe(검증 버전 7.1.1)를 설치한 후 서비스를 다시 시작한다. 영상 변환은 H.264 인코더 libx264 또는 libopenh264를, 음원 변환은 AAC 인코더를 사용한다. 도구가 없는 설치에서는 기존 MP3·PCM WAV·H.264 MP4 Range 재생을 사용한다.

권한 검사 후 연 파일을 표준 입력으로 전달한다. 플레이리스트는 전체 길이를 제공한다. 해상도를 지정한 변환은 6초 단위로 구간을 인코딩하고, 호환되는 영상의 원본 해상도 리먹스는 원본 키프레임에 맞춰 영상 트랙을 복사한다. 서비스 인스턴스당 한 번에 한 구간을 처리하며 최근 변환 구간을 최대 64 MiB까지 메모리에 보관한다. 서버를 재시작하면 캐시가 비워진다. 화질 선택은 자동 전환 없이 사용자가 결정한다.
