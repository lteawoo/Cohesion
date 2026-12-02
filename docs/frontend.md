# frontend

## 목적

프론트엔드는 Cohesion의 웹 운영 화면이다. 로그인, 스페이스 브라우징, 검색, 상태 표시, 설정 화면을 제공하며 개발 환경에서는 Vite dev server로 실행된다.

## 기술 스택

- React 19
- TypeScript
- Vite 7
- Ant Design 6
- React Router 7
- Zustand
- i18next
- Vitest + Testing Library

## 현재 구조

```text
apps/frontend/src/
├── api/                  # 백엔드 REST API 래퍼
├── assets/               # 글로벌 CSS 등 정적 자산
├── components/           # 레이아웃/공용 UI 컴포넌트
│   ├── common/
│   └── layout/
├── features/             # 기능별 모듈
│   ├── auth/             # 인증 컨텍스트/가드
│   ├── browse/           # 스페이스 브라우저, 파일 작업, 전송 오케스트레이션, 휴지통
│   ├── downloadLinks/    # 단일 파일 및 묶음 다운로드 링크
│   ├── fileRequests/     # 파일 요청 링크와 공개 제출
│   ├── myShares/         # 내 공유 목록 및 관리
│   ├── search/           # 검색 응답 타입/훅/유틸
│   ├── space/            # 스페이스 타입/공유 상태
│   └── status/           # 서버 상태/버전 표시
├── i18n/                 # 다국어 리소스
├── pages/                # 라우트 단위 화면
│   ├── Login/
│   └── Settings/
├── stores/               # 전역 상태 저장소
├── test/                 # 테스트 부트스트랩
├── theme/                # 테마 설정
├── App.tsx
├── RootProviders.tsx
└── main.tsx
```

## 화면 경계

- `Login`
  - 초기 admin setup 여부 확인
  - 로그인/리다이렉트 처리
- 메인 레이아웃
  - 사이드바 스페이스 목록과 현재 폴더 탐색
  - 헤더 검색
  - 브라우즈/상태 진입점
  - 내 공유 진입점
- `Settings`
  - 내 프로필
  - 일반 설정
  - 화면 설정
  - 서버 설정
  - 스페이스 관리
  - 권한 관리
  - 계정 관리
  - 감사 로그
  - 정보

## 상태 관리 기준

- 인증/세션: `features/auth`
- 스페이스 목록과 선택 상태: `stores/spaceStore.ts`
- 브라우즈 상태와 파일 목록: `stores/browseStore.ts`
- 전송 이력과 세션 복원 상태: `stores/transferCenterStore.ts`
- 설정/테마/컨텍스트 메뉴는 별도 store로 분리

## Space 생성 검증 경계

- `features/space/components/DirectorySetupModal.tsx`
  - Space 생성 모달은 선택된 root 경로에 대해 로컬 `idle -> validating -> valid/invalid` 상태를 유지한다.
  - 검증 중이거나 루트가 유효하지 않으면 생성 버튼을 비활성화한다.
  - `reserved_storage_overlap` 결과는 내부 저장 영역과 겹치지 않는 폴더를 고르도록 안내한다. 트리에서 다른 폴더를 선택하면 선택한 경로를 다시 검증한다.
- `stores/spaceStore.ts`
  - `validateSpaceRoot(path)`가 `/api/spaces/validate-root`를 호출해 create-flow 전용 root 검증 결과를 가져온다.
  - 최종 `createSpace()` 실패가 동일 root validation code를 반환하면 모달은 닫히지 않고 같은 inline validation 표면으로 복귀한다.

## Browse 전송 경계

- `features/browse/hooks/useFileOperations.tsx`
  - `FolderContent`와 브라우즈 화면이 사용하는 façade다.
  - move/copy/rename/trash 같은 파일 작업 API와 transfer hooks 조합만 담당한다.
- `features/browse/hooks/useUploadTransfers.ts`
  - 파일별 큐, 취소, 이름 충돌 선택 및 원본 재선택을 담당한다.
- `features/browse/hooks/resumableUpload.ts`
  - 8 MiB 초과 파일을 4 MiB 단위로 보낸다. 같은 탭의 전송 센터에서 원본 이름·크기·수정 시각을 확인하고 원래 스페이스의 서버 수신 위치부터 재개한다. 작은 파일은 기존 multipart 경로를 사용한다.
- `features/browse/hooks/useArchiveTransfers.ts`
  - archive prepare queue, polling, cancel, retry, browser handoff를 담당한다.
- `features/browse/hooks/useDirectDownloadTransfers.ts`
  - direct single-file download ticket handoff와 pending cancel을 담당한다.
- `features/browse/hooks/useTransferHydration.ts`
  - reload 후 persisted transfer reconciliation과 archive 재연결을 담당한다.
- `features/browse/hooks/transferOperationsShared.ts`
  - transfer hook 사이에서 공유하는 타입/경량 helper만 둔다.

`transferCenterStore`는 transfer row 표시와 session persistence를 소유하고, queue/polling/AbortController 같은 실행 제어는 browse hooks가 소유한다.

새 UI를 추가할 때는 가능한 한 기존 store와 feature 경계를 재사용하고, 화면 전용 상태만 컴포넌트 로컬 state로 유지한다.

## 스페이스 탐색

데스크톱 사이드바와 모바일 탐색 메뉴에 읽을 수 있는 스페이스를 모두 표시한다. 스페이스 이름을 선택하면 루트가 열린다. 한 단계 위로 이동하는 `..` 행에 실제 상위 폴더 이름이 표시되며, 그 아래에 강조된 현재 폴더와 직계 하위 폴더 목록이 이어진다. 직계 하위 폴더의 아이콘과 이름은 깊이에 관계없이 한 번만 8px 들여쓴다. 루트에서는 스페이스 이름 자체가 현재 위치이며 직계 하위 폴더가 그 아래에 이어진다. 루트 바로 아래에서는 `..` 옆에 스페이스 이름이 표시된다. 긴 이름은 여러 줄로 나타나고, 활성 스페이스 이름은 그 스페이스의 폴더 목록을 스크롤하는 동안 위에 남는다.

모바일에서 스페이스와 폴더를 연달아 선택할 수 있다. 탐색 메뉴를 닫으면 마지막으로 선택한 폴더의 파일 목록을 확인할 수 있다. 본문과 탐색 메뉴는 같은 폴더 응답을 사용한다. 스페이스 생성과 복사·이동 대상 선택에는 기존 폴더 트리를 사용한다.

## 탐색기에서 파일 열기

파일이나 폴더 하나를 선택한 뒤 상단 툴바 또는 우클릭 메뉴에서 **열기**를 선택한다. 파일을 열면 파일명이 제목으로 표시된다. 스페이스의 현재 폴더에서 데스크톱은 파일을 두 번 클릭하거나 `Enter`를 누르면 탐색기 본문 전체에 파일 뷰어가 열리고, 모바일은 한 번 탭하면 전체 화면으로 열린다. 데스크톱의 한 번 클릭과 모바일의 길게 누르기는 파일 선택에 사용한다.

미리보기에서는 현재 정렬 순서에 따라 이전·다음 파일로 이동한다. 상단의 뒤로 버튼, Esc 또는 브라우저 뒤로 가기로 목록의 기존 스크롤 위치와 처음 연 파일의 포커스로 돌아간다. 이전·다음 파일을 여러 번 열어도 한 번에 목록으로 복귀한다. 사진 목록은 최대 256px 축소본을 사용한다. 사진을 열면 화면용으로 최대 1920px까지 축소하며 작은 GIF·WebP는 원본 재생을 유지한다. UTF-8 텍스트는 최대 1 MiB씩 읽으며 **더 읽기**와 **이전 구간**으로 이동한다. PDF는 필요한 파일 범위를 요청해 페이지 단위로 표시한다. **다운로드**는 기존 탐색기 다운로드를 시작하며, 미리보기를 지원하지 않는 형식이나 크기 한도를 넘는 파일에도 사용할 수 있다.

MP3, PCM WAV, H.264 영상과 AAC 음성이 담긴 MP4는 브라우저 기본 플레이어로 열린다. 플레이어에서 재생 시간 확인, 재생·일시 정지, 원하는 시점으로 이동이 가능하다. 브라우저가 원본에서 필요한 범위를 읽고, 사용자가 재생을 눌렀을 때 재생을 시작한다. 파일을 읽던 중 세션 갱신에 성공하면 이전 위치와 재생 상태를 복원한다. 다른 파일로 이동하거나 미리보기를 닫으면 재생과 로딩이 멈춘다. 재생할 수 없는 파일은 **다운로드**로 열 수 있다.

검색 결과에서 파일을 한 번 클릭하거나 탭하면 같은 미리보기가 열린다. 키보드로는 결과에 포커스를 두고 `Enter`를 누른다. 미리보기에서 스페이스와 상위 폴더를 확인하며, 이전·다음 버튼이나 미리보기 도구에 포커스가 있을 때 좌우 방향키로 현재 표시된 결과의 파일 사이를 이동한다. 닫기 버튼이나 `Esc`로 닫으면 검색어, 더 불러온 결과, 스크롤 및 처음 연 파일의 포커스가 유지된다. **폴더 위치 열기**를 선택하면 해당 파일의 상위 폴더를 연다. 검색에서 폴더 결과를 열면 해당 폴더로 바로 이동한다.

## 스페이스 휴지통과 용량

탐색기 휴지통에서 웹, FTP, SFTP, WebDAV로 삭제한 항목을 확인하고 복원할 수 있다. 탐색기에 표시되는 스페이스 할당량은 브라우저와 FTP, SFTP, WebDAV 전송에 공통으로 적용된다.

## 공개 링크 주소

**설정 → 서버 → 외부 공유 HTTPS 주소**에서 지정한 `public_origin`은 다운로드 링크, 파일 요청, 내 공유에 적용된다. 프론트는 API의 `publicOrigin`과 `/share#토큰` 또는 `/request#토큰`으로 주소를 구성한다. 설정이 비어 있으면 현재 브라우저의 origin을 사용한다. 설정을 저장하면 이후 복사하는 링크부터 새 주소를 쓴다.

## 파일 요청 화면

폴더 도구 모음의 **파일 요청**에서 유효 기간과 총 수신 한도를 지정한다. 외부 수신자에게 전달할 때는 수신자가 접속할 수 있는 HTTPS 주소로 링크를 복사한다.

제출 화면은 로그인 없이 열리며 자신의 파일만 제출할 수 있다. 탭의 `sessionStorage`에 요청별 제출 키와 원본 파일의 이름·크기·수정 시간을 보관한다. 같은 탭에서 새로고침한 뒤 **이어올리기**를 누르고 원본을 선택하면 서버가 확인한 오프셋에서 재개한다. 완료 또는 취소하면 브라우저의 제출 기록을 지운다.

## 다운로드 링크 화면

스페이스 관리자는 파일 메뉴 또는 같은 폴더의 파일 2~100개 선택 메뉴에서 다운로드 링크를 만들고, 스페이스의 링크 목록에서 주소를 복사하거나 공유를 종료한다. 링크를 받은 사람은 `/share#토큰`에서 로그인 없이 파일명·크기·만료일을 확인한다. 여러 파일을 공유하면 개별 파일과 전체 ZIP을 받을 수 있다. 공개 화면은 헤더로 정보를 조회하고 폼 POST로 브라우저의 다운로드를 시작한다. 큰 파일의 내용을 웹 앱 메모리에 올리지 않는다.

## 내 공유 화면

메인 사이드바와 모바일 탐색 메뉴의 **내 공유**에서 접근 가능한 스페이스에 자신이 만든 다운로드 링크와 파일 요청을 관리한다. **사용 중**과 **내역**에서 이름·스페이스로 검색하고 유형과 상태 또는 종료 사유를 필터링한다. 현재 보기와 필터는 주소에 반영된다.

사용 중인 공유는 주소를 복사하거나 기기 시간대로 표시된 만료 시각을 변경할 수 있다. **지금 종료**하면 기존 주소의 새 다운로드 또는 제출이 차단된다. **내역**은 종료 시각부터 90일 동안 유지되며, 파일 수·용량이나 최종 접수 건수·용량을 최근 종료순으로 보여준다. **내역 삭제**는 선택한 기록만 지운다.

## 서버 업데이트와 계정 복구

**설정 → 정보**에서 설치 채널에 맞는 업데이트 안내를 보여준다. Linux와 Windows의 직접 설치본에서는 서버가 `cmd/updater/`의 업데이터에 교체를 넘기고, 웹 화면에서 진행 상태를 표시한다. 관리자 비밀번호 복구는 서버 컴퓨터에서 `admin_password.go`의 `cohesion admin reset-password` 명령으로 실행한다.

## API 연동 기준

- 프론트는 `/api/*` 백엔드 REST 경로를 호출한다.
- 개발 환경에서는 Vite가 `/api`를 백엔드로 프록시한다.
- API 호출 코드는 `src/api/*`에 두고, 화면 컴포넌트에서 직접 `fetch`를 중복 구현하지 않는다.

## 테스트/검증 명령

```bash
# 프론트 개발 서버
pnpm --dir apps/frontend dev

# 타입체크
pnpm --dir apps/frontend typecheck

# 테스트
pnpm --dir apps/frontend test

# 린트
pnpm --dir apps/frontend lint

# 프로덕션 빌드
pnpm --dir apps/frontend build
```

## 구현 규칙 메모

- 타입 정의는 현재 코드 규칙대로 `interface`와 `type`을 구분해 사용한다.
- 공용 API 계약은 `src/api/*`, 기능 로직은 `src/features/*`, 라우트 조합은 `src/pages/*`에 둔다.
- 브라우즈, 검색, 설정처럼 운영 핵심 경로를 바꿀 때는 회귀 테스트를 함께 추가하는 것을 기본으로 본다.
- UI 변경은 실제 렌더 기준으로 확인하고, 기존 Ant Design 패턴과 현재 스타일 변수 체계를 유지한다.

## 문서 유지보수 체크리스트

- `src/features/*`, `src/pages/*`, `src/stores/*`의 안정적인 경계가 바뀌면 `docs/frontend.md`를 같이 갱신한다.
- 로그인, 메인 레이아웃, 설정 화면의 라우트/권한/섹션 구조가 바뀌면 "화면 경계" 설명을 다시 확인한다.
- 프론트 실행, 테스트, 빌드 명령이 바뀌면 이 문서의 "테스트/검증 명령"을 먼저 맞춘다.

### 영상 화질 선택

호환되는 영상은 원본으로 열린다. 서버에 변환 도구가 있으면 플레이어에서 480p·720p·1080p 등 원본의 짧은 변 이하 해상도를 직접 고를 수 있다. 전환 후 보던 시점과 일시 정지 여부를 복원한다. 세로 영상도 화면 비율을 유지한다. 원본 코덱을 처리할 수 없는 기기는 HLS 호환 재생을 사용한다. 해상도 자동 전환은 제공하지 않는다.

### 영상 자막

개인 스페이스에서 영상과 같은 폴더에 이름이 일치하는 자막을 두면 플레이어에 **자막** 메뉴가 나타난다. 예를 들어 `여행.mp4`는 `여행.smi`, `여행.ko.srt`, `여행.en.vtt`와 연결된다. 처음에는 자막이 꺼져 있다. 자막을 선택하면 파일을 읽으며, 여러 언어가 들어 있는 SMI는 **자막 언어**에서 전환한다. 재생 위치나 화질을 바꿔도 선택은 유지된다.

자막 파일은 최대 4 MiB이며 UTF-8과 한글 CP949를 지원한다. SRT·SMI는 브라우저에서 WebVTT로 변환하므로 자막 표시에 FFmpeg는 필요하지 않다.
