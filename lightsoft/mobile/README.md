# Lightica iPhone 앱

`apps/mobile`(Expo, iOS)을 팀 서버에 붙여 빌드한 앱입니다(LIGH-834). upstream 앱에 두 가지를 더했습니다.

- **Lightica 브랜드**: 앱 이름, 아이콘, 런치 화면, 로그인 화면 로고, 화면 문구의 제품 이름.
- **빠른 추가**: 단축어 앱과 Siri에서 쓰는 "할 일 추가" 동작. 앱을 열지 않고 이슈를 만듭니다.

스토어·TestFlight에는 올리지 않았습니다. 지금은 Mac에서 직접 빌드해 iPhone에 설치합니다.

## 빌드와 설치

```bash
pnpm install
cd apps/mobile
pnpm ios:lightica:device:release   # 연결된 iPhone에 Release 빌드 설치
pnpm ios:lightica                  # 시뮬레이터, Debug (Metro 필요)
```

- iPhone은 USB가 아니어도 됩니다. Xcode에 한 번 페어링했고 Mac과 같은 네트워크에 있으면 Wi-Fi로 설치됩니다. `xcrun devicectl list devices`에서 `available (paired)`로 보이는 기기가 대상이고, 여러 대면 `--device <이름 또는 UDID>`를 붙입니다.
- 스크립트는 `apps/mobile/.env.lightica`를 읽습니다. 서버 주소(`EXPO_PUBLIC_API_URL`), 브랜드 스위치(`EXPO_PUBLIC_APP_BRAND=lightica`), 빠른 추가의 첫 기본값이 들어 있습니다.
- 개인 설정은 `apps/mobile/.env.lightica.local`(git 제외)에 둡니다. 예: `EXPO_APPLE_TEAM_ID`(Apple ID가 여러 팀에 속할 때), `EXPO_BUNDLE_IDENTIFIER_PROD`(기본 번들 ID `dev.lightsoft.lightica.mobile`로 서명할 수 없을 때).
- 서버 주소가 tailnet 주소라서 **iPhone에서 Tailscale이 켜져 있어야** 로그인과 빠른 추가가 됩니다.
- 무료 Apple ID로 서명한 빌드는 7일 뒤 다시 설치해야 합니다. 그 밖의 준비물은 `apps/mobile/README.md`와 같습니다.
- `EXPO_PUBLIC_APP_BRAND`를 주지 않는 upstream 스크립트(`ios:device:prod:release` 등)는 그대로 Multica 앱을 만듭니다. 브랜드가 옵트인이라 upstream 설정 테스트와 브랜드 동기화 검사가 그대로 통과합니다.

## 빠른 추가 (단축어)

1. 앱에 로그인하고 워크스페이스를 한 번 엽니다. 이때 기본값이 저장됩니다.
2. 단축어 앱 → 새 단축어 → 동작 추가에서 **Lightica → 할 일 추가**를 고릅니다.
3. "제목"을 **매번 묻기**로 두거나, 앞 단계(텍스트 받아쓰기, 공유 시트 입력 등)의 결과를 넣습니다. "내용"은 선택입니다.
4. 홈 화면, 동작 버튼, 잠금 화면 위젯, Siri("Lightica에 할 일 추가")로 실행합니다. 결과로 이슈 번호(예: `LIGH-900`)를 돌려주므로 다음 동작에서 쓸 수 있습니다.

기본값은 앱의 **Settings → Quick add**에서 바꿉니다. 프로젝트, 상태, 담당자(멤버·에이전트·스쿼드) 세 가지이고, 바꾼 값은 다음 실행부터 적용됩니다.

- 첫 기본값은 `.env.lightica`의 `EXPO_PUBLIC_QUICK_ADD_DEFAULT_PROJECT`, `EXPO_PUBLIC_QUICK_ADD_DEFAULT_AGENT`와 이름이 정확히 같은 프로젝트·에이전트이고, 상태는 Todo입니다. 이름이 맞는 것이 없으면 비워 둡니다. 이미 기본값이 저장된 기기는 이 값을 다시 읽지 않습니다.
- 기본값은 서버가 아니라 **기기(Keychain)에 워크스페이스별로** 저장됩니다. 서버 API와 DB는 바꾸지 않았고, 이슈는 기존 `POST /api/issues`로 만듭니다.
- 대상 워크스페이스는 앱에서 마지막으로 연 워크스페이스입니다.
- 에이전트가 담당자이고 상태가 Todo면, 앱에서 만든 이슈와 똑같이 그 에이전트의 실행이 시작됩니다.

### 알아 둘 점

- iPhone이 잠겨 있으면 로그인 토큰을 읽지 못해 "잠금을 해제한 뒤 다시 실행" 오류가 납니다(토큰의 Keychain 보호 수준이 upstream 기본값인 "잠금 해제 중"이라서입니다).
- 로그인 세션은 앱을 열 때만 갱신됩니다. 앱을 오래 열지 않아 세션이 만료되면 "로그인이 만료되었습니다"가 나오고, 앱을 열어 다시 로그인하면 됩니다.
- 동작 이름과 안내 문구는 한국어입니다. 앱 화면은 upstream이 지원하는 언어(영어·중국어)만 있습니다.

## 코드 위치

| 내용 | 위치 |
|---|---|
| 브랜드 스위치, 문구의 제품 이름 치환 | `apps/mobile/lightsoft/brand.ts` |
| Expo 설정(이름·아이콘·번들 ID·플러그인) | `apps/mobile/lightsoft/app-config.js` |
| 런치 화면 | `apps/mobile/lightsoft/launch-screen-plugin.js` |
| 아이콘·런치 이미지 생성 | `lightsoft/desktop/make-icons.sh` → `apps/mobile/assets/lightica/` |
| 로고 컴포넌트 | `apps/mobile/components/brand/lightica-logo.tsx` |
| 기본값 문서·저장·첫 기본값 | `apps/mobile/lightsoft/quick-add/{config,store,use-quick-add-seed}.ts` |
| 단축어 동작(Swift)과 앱 타깃에 넣는 플러그인 | `apps/mobile/lightsoft/quick-add/native/`, `apps/mobile/lightsoft/quick-add/plugin.js` |
| 설정 화면과 피커 | `apps/mobile/app/(app)/[workspace]/more/settings/quick-add.tsx`, `quick-add-picker/` |
| 문구 | `apps/mobile/locales/*/lightsoft.json` |

upstream 파일에는 연결 코드만 넣었습니다: `app.config.ts`, `app/(app)/[workspace]/_layout.tsx`, `more/settings.tsx`, `(auth)/login.tsx`, `(auth)/verify.tsx`, `lib/i18n/resources.ts`, `lib/i18n/singleton.ts`, `vitest.config.ts`, `package.json`(스크립트), 루트 `.gitignore`. 릴리스 merge에서 충돌이 나면 이 지점부터 확인하세요.

Swift 동작은 JS 없이 실행되므로 앱이 expo-secure-store로 쓴 Keychain 항목(토큰, 현재 워크스페이스, 기본값 문서)을 직접 읽습니다. 키 이름과 저장 형식이 어긋나면 `apps/mobile/lightsoft/quick-add/config.test.ts`가 실패합니다. expo-secure-store를 올린 뒤 이 테스트가 깨지면 `LighticaQuickAddCore.swift`의 `keychainServices`를 맞춥니다.

## 확인

```bash
pnpm --filter @multica/mobile typecheck
pnpm --filter @multica/mobile lint
pnpm --filter @multica/mobile test
bash apps/mobile/lightsoft/quick-add/native/test.sh   # Swift 요청·오류 처리 (macOS + Xcode)
```

단축어 동작 자체(App Intents 등록, Keychain 읽기)는 실제 기기나 시뮬레이터에 설치해 단축어 앱에서 확인합니다.
