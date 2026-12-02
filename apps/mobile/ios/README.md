# Cohesion iOS

사진 앱 또는 파일 앱의 공유 메뉴에서 사진, 동영상, 파일을 최대 20개 업로드한다. Cohesion 앱에서 HTTPS 서버에 로그인하고, 파일을 공유할 때 **Cohesion**을 선택한다. 쓰기 가능 스페이스에서 폴더를 고르고 **이 폴더로 업로드**를 누른다. Cohesion 앱의 **파일 전송**에서 파일별 진행률, 서버가 확정한 이름, 오류와 재시도를 확인할 수 있다. **웹 탐색기 열기**는 기존 Cohesion 웹 UI를 브라우저에서 연다. 브라우저와 네이티브 앱은 각각 로그인을 유지한다.

## 빌드

iOS 17 이상을 대상으로 한다. Xcode에서 `Cohesion.xcodeproj`를 열거나 저장소 루트에서 아래 명령을 실행한다. `Cohesion` 스킴은 앱과 공유 확장을 함께 빌드한다.

```sh
DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer \
  xcodebuild -project apps/mobile/ios/Cohesion.xcodeproj -scheme Cohesion \
  -destination 'generic/platform=iOS Simulator' build
```

실기기에 설치하려면 두 대상에 같은 Apple 개발 팀을 지정하고 App Group 및 Keychain Sharing을 프로비저닝한다. 기능 검증에는 기기가 신뢰하는 인증서가 있는 HTTPS Cohesion 서버와 쓰기 가능한 테스트 스페이스를 사용한다.

macOS에서 쿠키, 서버 오류 처리, 배치 복구, 전송 삭제, 세션 교체를 검사하려면 아래 명령을 실행한다.

```sh
mkdir -p apps/mobile/ios/DerivedData
DEVELOPER_DIR=/Applications/Xcode.app/Contents/Developer \
  xcrun swiftc -warnings-as-errors apps/mobile/ios/Shared/Server.swift apps/mobile/ios/Shared/Store.swift \
  apps/mobile/ios/Shared/BackgroundUploads.swift apps/mobile/ios/Tests/main.swift \
  -o apps/mobile/ios/DerivedData/cohesion-ios-tests
apps/mobile/ios/DerivedData/cohesion-ios-tests
```

## 전송과 HTTPS 서버

공유 확장은 받은 파일을 한 개씩 App Group에 준비하고 파일마다 백그라운드 `URLSession`을 연다. 공유를 일부만 처리한 다음 다시 선택하면 이미 대기열에 추가된 작업을 재사용한다. 서버에 4 MiB 단위 파일 요청을 보낸다. 연결이 끊기면 서버 오프셋을 다시 조회한 뒤 같은 업로드 세션을 이어가고, 마지막에 서버가 반환한 완료 결과를 저장한다. 완료 요청 전에 업로드 세션이 만료되면 **전송 다시 확인**으로 처음부터 다시 전송한다. 완료를 요청한 뒤 세션과 완료 기록이 모두 만료되면 원래 대상 폴더에서 파일을 확인한다. 전송 중 앱을 강제 종료한 경우 **전송 다시 확인**으로 서버 상태를 조회한다.

서버 로그인 세션이 폐기되면 같은 서버와 계정으로 다시 로그인한다. 대기 중이거나 인증 오류로 일시 중지된 전송은 다시 시작한다. 일시 중지된 전송에서 **전송 삭제**를 누르면 기기에 준비한 파일이 삭제된다.

작업은 등록할 때의 HTTPS 주소와 계정에 연결된다. 백그라운드 요청에는 시스템 쿠키 저장소가 해당 호스트·TLS 포트·업로드 API 경로에 선택한 접근 쿠키를 사용한다. 로그인과 갱신은 리다이렉트를 거부하며 갱신 쿠키는 Keychain에 저장한다.

사용자가 신뢰하고 API 요청을 리다이렉트 없이 처리하는 서버나 리버스 프록시를 사용한다. iOS의 백그라운드 네트워크는 HTTP 리다이렉트를 자동으로 따른다. 응답이 설정한 원본과 다르면 작업을 중단하지만, 서버나 프록시가 307·308을 보내면 리다이렉트에 앞서 동영상 본문 전달을 차단할 수 없다. [Apple URLSession 리다이렉트 동작](https://developer.apple.com/documentation/foundation/urlsessiontaskdelegate/urlsession(_:task:willperformhttpredirection:newrequest:completionhandler:))

시뮬레이터에서는 Photos가 넘긴 파일의 Home 화면 전환과 연결 중단 후 전송을 확인했다. 실제 iPhone 잠금 화면에서의 전송 완료와 배포 서명은 별도 검증이 필요하다.
