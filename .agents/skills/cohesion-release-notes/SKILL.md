---
name: cohesion-release-notes
description: Cohesion 정식 릴리스 노트를 작성하거나 버전 배포를 준비할 때 GitHub와 공식 사이트가 공유할 한영 변경 요약을 작성한다.
---

# Cohesion 변경 내역

직전 정식 태그와 배포 후보 사이의 병합 내역과 실제 변경을 확인한다. 사용자가 체감할 변화와 필요한 조치를 먼저 적는다. 설치, 백업과 마이그레이션 안내가 필요한지 확인한다. scripts/release/README.md의 태그 검증 절차를 유지한다. GoReleaser가 이 파일을 기존 자동 변경 목록과 사이트 링크 앞에 붙인다. Go 템플릿 구분자 {{ 또는 }}는 넣지 않는다.

해당 버전의 변경과 함께 `.github/release-notes/vX.Y.Z.md`를 준비한다. 파일명은 실제 정식 태그와 일치해야 한다. 기존 초안이 있으면 변경 사항을 대조해 갱신한다. 본문은 아래 구조의 한 블록으로 작성한다. 예문은 이번 버전의 사실로 바꾼다.

```markdown
<!-- taeu:changelog -->
## Faster folder browsing

- The server reads a shared folder once when several tabs open it at the same time.

## 폴더 탐색 속도 개선

- 같은 계정의 여러 탭에서 같은 폴더를 동시에 열면 서버가 한 번만 읽습니다.
<!-- /taeu:changelog -->
```

두 언어의 제목은 각 한 줄, 목록은 같은 순서로 각각 1~3개를 쓴다. 각 항목은 한 줄의 일반 텍스트로 작성하고 HTML, 링크, 서식, 꺾쇠를 넣지 않는다. 제목과 항목은 영어 다음 한국어 순서로 두고 주석 두 줄을 유지한다.

태그를 만들기 전에 파일 경로, 두 언어의 의미와 항목 수, 대상 커밋에 파일이 포함됐는지 확인한다. 파일이 없으면 기존 릴리스 절차는 그대로 동작한다. 작성 요청만으로 태그를 만들거나 릴리스를 게시하지 않는다.
