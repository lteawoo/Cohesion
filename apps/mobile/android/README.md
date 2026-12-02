# Cohesion Android

Android 8.0 이상에서 사진, 동영상과 파일을 Cohesion 서버에 보낼 수 있습니다. 기존 웹 계정과 쓰기 권한을 사용합니다.

## 빌드

JDK 17과 Android SDK Platform 36이 필요합니다. 이 디렉터리를 Android Studio에서 열거나 터미널에서 실행합니다.

```sh
./gradlew :app:assembleDebug :app:lintDebug
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

릴리스 APK는 `./gradlew :app:assembleRelease`로 빌드합니다. 스토어 배포에 필요한 서명은 별도로 구성합니다.

## 파일 보내기

1. 앱에 HTTPS 서버 주소를 입력하고 Cohesion 계정으로 로그인합니다.
2. 사진이나 파일 앱에서 하나 이상을 선택하고 공유 메뉴에서 **Cohesion**을 누릅니다.
3. 쓰기 가능한 스페이스와 폴더를 선택합니다. 원본 사본 준비가 끝나면 **이 폴더에 업로드**를 누릅니다.
4. **전송 내역**에서 파일별 진행률과 완료 이름을 확인합니다. 동명 파일은 새 이름으로 저장합니다. Android가 전송을 중단했다면 최초에 사용한 서버와 계정으로 로그인한 뒤 **이어서 전송**을 누릅니다.

Android 14 이상에서는 사용자 시작 데이터 전송 작업을 사용합니다. 이전 버전에서는 전송 알림이 있는 포그라운드 서비스를 사용합니다. 원본 사본과 업로드 세션을 기기에 보관해 서버가 확인한 위치부터 재개합니다. 시스템 작업 관리자에서 중지하거나 기기를 재부팅한 뒤에는 전송 내역에서 다시 시작할 수 있습니다. 서버가 만료된 완료 응답을 확인할 수 없으면 대상 폴더를 확인하도록 안내합니다.

**웹에서 파일 탐색**을 선택하면 기본 브라우저에서 기존 웹 탐색기를 엽니다. 브라우저에서도 Cohesion 계정으로 로그인할 수 있습니다.

## 개발 검증

디버그 빌드에서만 에뮬레이터 루프백의 HTTP에 연결할 수 있습니다. `adb reverse`를 이용해 로컬 테스트 서버에 연결합니다.

```sh
adb reverse tcp:3000 tcp:3000
./gradlew :app:assembleDebugAndroidTest
adb install -r app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk
adb shell am instrument -w kr.taeu.cohesion.test/kr.taeu.cohesion.MobileChecks
```
