<p align="center">
  <img src="docs/images/logo.svg" alt="Cohesion 로고" width="56" height="56" />
</p>

<h1 align="center">Cohesion</h1>

<p align="center">
  <strong>내 디스크의 폴더를 그대로 쓰는 셀프호스팅 파일 허브</strong><br />
  실행 파일 하나로 브라우저 탐색, 미디어 재생, 링크 공유부터 WebDAV, SFTP, FTP 접속까지 지원합니다.
</p>

<p align="center">
  <strong><a href="https://cohesion.taeu.dev/ko/">cohesion.taeu.dev</a></strong>
</p>

<p align="center">
  <a href="https://github.com/lteawoo/Cohesion/releases/latest"><img src="https://img.shields.io/github/v/release/lteawoo/Cohesion?style=flat-square&label=Release" alt="Release" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-AGPL--3.0--only-blue?style=flat-square" alt="License" /></a>
  <a href="https://github.com/lteawoo/Cohesion/releases/latest"><img src="https://img.shields.io/badge/Platforms-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey?style=flat-square" alt="Platforms" /></a>
</p>

<p align="center">
  <a href="#주요-기능">주요 기능</a> |
  <a href="https://cohesion.taeu.dev/ko/download/">다운로드</a> |
  <a href="https://cohesion.taeu.dev/ko/docs/getting-started/">빠른 시작</a> |
  <a href="https://cohesion.taeu.dev/ko/changelog/">변경 기록</a> |
  <a href="#동작-구조와-보안">동작 구조와 보안</a> |
  <a href="docs/user-guide.md">사용자 가이드</a> |
  <a href="README.md">English</a>
</p>

![이어서 보기와 최근 파일 표지가 표시된 Cohesion 홈 화면](docs/images/home.webp)

- **기존 폴더 그대로 연결.** PC나 서버의 폴더나 드라이브를 스페이스로 등록합니다. 파일을 따로 복사하거나 전용 폴더로 옮기지 않고 원래 위치 그대로 씁니다.
- **단일 실행 파일 구성.** 웹 UI와 SQLite를 실행 파일 하나에 담았습니다. 별도 DB 서버나 추가 데몬 없이 바로 띄웁니다.
- **웹과 파일 클라이언트의 통합 권한.** 브라우저, WebDAV, SFTP, FTP 모두 같은 계정, 스페이스 권한, 용량 한도, 웹 휴지통을 씁니다.

## 주요 기능

### 브라우저에서 바로 여는 미디어와 문서

이미지 확대와 화면 맞춤, PDF 회전과 구간 로딩, CBZ 만화 페이지 넘김, 대용량 텍스트 구간 읽기, 음악과 영상 재생을 브라우저에서 바로 지원합니다. 같은 폴더의 SMI, SRT, VTT 자막을 자동으로 불러오며, FFmpeg를 연동하면 MKV, AVI, MOV, WMV 등 브라우저가 직접 열지 못하는 영상도 실시간 HLS 스트리밍과 수동 화질 전환으로 재생합니다. 보던 영상, PDF, CBZ 위치는 계정에 동기화되어 홈의 이어서 보기에서 그대로 재개합니다.

![자막과 재생 조작부가 표시된 Cohesion 영상 플레이어 화면](docs/images/video-player.webp)

### 계정 없는 파일 공유와 모바일 접근

단일 파일이나 최대 100개 파일 묶음을 만료되는 다운로드 링크로 전달하고, 폴더별 파일 요청 링크로 4 MiB 분할 이어올리기를 받습니다. 수신자는 계정 없이 브라우저에서 바로 내려받거나 올릴 수 있습니다. 같은 Wi-Fi의 스마트폰에서는 상태 표시줄의 QR 코드로 바로 접속해 모바일 화면에서 이어보기와 탐색을 이어갑니다.

<p align="center">
  <img src="docs/images/share.webp" alt="비로그인 묶음 다운로드 공유 화면" height="380" />
  &nbsp;&nbsp;
  <img src="docs/images/mobile.webp" alt="모바일 홈과 이어서 보기 화면" height="380" />
</p>

### 기능 한눈에 보기

| 영역 | 지원 내용 |
| --- | --- |
| 탐색과 이어보기 | 홈(최근 추가, 최근 열람, 영상, PDF, CBZ 이어서 보기), 계정별 즐겨찾기, 전체 스페이스 검색, 앨범 및 목록 보기 |
| 내장 뷰어와 표지 | 이미지, PDF(내장 PDFium 표지), CBZ 만화, 대용량 텍스트, 음원 앨범 아트, EPUB, 오피스 문서 표지 자동 생성 |
| 영상 스트리밍 | SMI, SRT, VTT 자동 자막, FFmpeg 연동 시 MKV, AVI, MOV, WMV 실시간 HLS 스트리밍, 영상 섬네일, 수동 화질 전환 |
| 비로그인 공유 | 만료형 다운로드 링크(단일 또는 2~100개 파일 ZIP 내려받기), 폴더 파일 요청(4 MiB 분할 이어올리기 지원), 내 공유 통합 관리 |
| 파일 프로토콜 | WebDAV(HTTP 포트의 `/dav`), 선택 활성화 SFTP와 FTP, 프로토콜 공통 용량 한도 및 웹 휴지통 복원 |
| 운영과 복구 | 스페이스별 역할 권한, 감사 로그, LAN 휴대폰 접속 QR, 외부 HTTPS 공유 주소, Windows x64 원클릭 FFmpeg 설치, 롤백 지원 인앱 업데이트, CLI 비밀번호 복구 |

## 빠른 시작

### Homebrew (macOS, Linux)

```sh
brew install lteawoo/cohesion/cohesion
brew services start cohesion
```

### Docker Compose

저장소 루트에 `.env` 파일을 만들고 `COHESION_SHARE_PATH`에 호스트의 기존 폴더나 드라이브 경로(예: `/srv/media`, `D:/`)를 적은 뒤 실행합니다. 호스트에 마운트한 SMB 공유 폴더도 같은 방식으로 연결합니다.

```sh
docker compose up -d --build
```

### 릴리스 바이너리와 Linux 패키지

[GitHub Releases](https://github.com/lteawoo/Cohesion/releases/latest)에서 환경에 맞는 `.tar.gz`, `.zip`, `.deb`, `.rpm` 파일을 받아 `./cohesion`(Windows PowerShell은 `.\cohesion.exe`)을 실행합니다.

실행 후 [http://localhost:3000](http://localhost:3000)에서 관리자 계정을 만들고 첫 스페이스를 등록합니다. 업데이트, 외부 HTTPS 공유, systemd 설정, 비밀번호 복구 절차는 [사용자 가이드](docs/user-guide.md)에 있습니다.

## 동작 구조와 보안

Cohesion은 gzip으로 미리 압축한 React 웹 UI와 SQLite 저장소를 정적 Go 단일 바이너리(`CGO_ENABLED=0`)에 담아 실행합니다. 파일시스템 감시와 주기적 재스캔으로 디스크 변경을 반영합니다. 외부 도구는 필수가 아니며, 영상 섬네일이나 HLS 변환이 필요할 때만 FFmpeg와 ffprobe를 설치하면 됩니다. Windows x64 ZIP 설치에서는 관리자 설정 화면에서 체크섬이 검증된 FFmpeg 번들을 버튼 하나로 설치하고 업데이트합니다.

- **서버 측 세션 즉시 폐기.** 로그아웃, 비밀번호 변경, 관리자 복구 시 기존 토큰 버전을 무효화합니다.
- **내부 경로 마운트 차단.** 설정, 비밀 키, SQLite 데이터베이스와 내부 상태 디렉터리는 스페이스로 등록할 수 없습니다.
- **안전한 기본 운영.** 로그인 속도 제한, 계정과 프로토콜 감사 로그, Docker Compose 기본 로컬호스트(`127.0.0.1`) 바인딩을 적용합니다.

## 소스에서 빌드

Node 24, pnpm 10, Go 1.25가 필요합니다.

```sh
pnpm install
pnpm dev      # 프런트엔드 :5173, Go API :3000
pnpm build    # 웹 UI 내장 단일 프로덕션 바이너리 빌드
```

## 문서

- [사용자 가이드](docs/user-guide.md): 설치, Docker Compose, 외부 도구, 휴대폰 접속, 공유, 관리자 복구
- [백엔드 가이드](docs/backend.md): 서버 구조, API, 프로토콜 구현
- [프런트엔드 가이드](docs/frontend.md): 웹 UI 구조와 개발 환경
- [미디어 재생 안내](docs/media-playback.md): 컨테이너별 HLS 재생 경로와 자막 처리 세부 동작
- [이슈 트래커](https://github.com/lteawoo/Cohesion/issues): 버그 제보와 기능 제안

## 라이선스

[GNU Affero General Public License v3.0 only](LICENSE)
