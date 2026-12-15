# Lightica iPhone 앱

`apps/mobile`(Expo, iOS)을 팀 서버에 붙여 빌드한 앱입니다(LIGH-834). upstream 앱에 다음을 더했습니다.

- **Lightica 브랜드**: 앱 이름, 아이콘, 런치 화면, 로그인 화면 로고, 화면 문구의 제품 이름.
- **빠른 추가**: 두 가지 동작입니다. **Add Task**는 기본값이 채워진 새 이슈 화면을 엽니다(Spotlight 검색, Siri, 단축어 앱 갤러리). **Quick Add Task**는 앱을 열지 않고 이슈를 만듭니다(단축어·자동화에서 제목을 넘길 때).
- **할 일 추가 위젯**(LIGH-1482): 홈 화면·잠금 화면 위젯. 누르면 Add Task와 같은 새 이슈 화면이 키보드가 올라온 채로 열립니다.
- **할 일 추가 제어 항목**(LIGH-1550)은 iOS 18부터 잠금 화면 아래 버튼과 제어 센터, 지원 기기의 동작 버튼에 연결할 수 있습니다.
- **루틴 알림**: 정해 둔 시각에 매일 알림을 띄웁니다(LIGH-1222). 폰이 직접 예약하는 로컬 알림이라 서버·푸시 인증서·네트워크가 필요 없습니다.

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
- 기본 서버 주소는 tailnet 주소라서 **iPhone에서 Tailscale이 켜져 있어야** 로그인과 빠른 추가가 됩니다. Tailscale 없이 쓰려면 아래 "tailnet 밖에서 쓰기"대로 빌드합니다.
- 무료 Apple ID로 서명한 빌드는 7일 뒤 다시 설치해야 합니다. 그 밖의 준비물은 `apps/mobile/README.md`와 같습니다.
- `EXPO_PUBLIC_APP_BRAND`를 주지 않는 upstream 스크립트(`ios:device:prod:release` 등)는 그대로 Multica 앱을 만듭니다. 브랜드가 옵트인이라 upstream 설정 테스트와 브랜드 동기화 검사가 그대로 통과합니다.

## tailnet 밖에서 쓰기 (Cloudflare Access 서비스 토큰)

공개 주소(`lightsoft/access/README.md`의 Cloudflare Tunnel + Access)는 브라우저 로그인만 통과시키므로, 앱은 **Access 서비스 토큰**을 요청 헤더(`CF-Access-Client-Id`, `CF-Access-Client-Secret`)로 보내 통과합니다. 통과한 뒤에도 앱 로그인(이메일 코드)은 그대로 필요합니다. 서버·DB 변경은 없습니다.

현재 구성(2026-12-09): 서비스 토큰 `lightica-mobile`(만료 2027-12-09), Access 앱 "Lightica"의 정책 "Lightica 모바일 앱(서비스 토큰)"(Service Auth, 이 토큰만 포함). 기존 Allow 정책은 그대로입니다. 토큰 값은 금고의 `LIGHTICA_CF_ACCESS`에 `ID:SECRET` 한 줄로 들어 있습니다.

새로 만들 때는 Zero Trust → Access → Service Auth에서 토큰을 만들고(Client Secret은 이때 한 번만 보입니다), Access 앱에 Action **Service Auth**, Include **Service Token** 정책을 추가한 뒤, 값을 금고에 넣습니다.

빌드는 값이 환경변수로만 들어가게 합니다. 파일에 적지 않습니다.

```bash
cd apps/mobile
assentd run --need LIGHTICA_CF_ACCESS --reason "Lightica iPhone 앱 빌드" -- sh -c '
  EXPO_PUBLIC_API_URL=https://lightica.lightsoft.dev \
  EXPO_PUBLIC_WEB_URL=https://lightica.lightsoft.dev \
  EXPO_PUBLIC_CF_ACCESS_CLIENT_ID="${LIGHTICA_CF_ACCESS%%:*}" \
  EXPO_PUBLIC_CF_ACCESS_CLIENT_SECRET="${LIGHTICA_CF_ACCESS#*:}" \
  pnpm ios:lightica:device:release'
```

- 셸에 이미 있는 값이 `.env.lightica`보다 우선하므로 주소도 이 명령에서 바뀝니다. 이 빌드는 tailnet 안팎 어디서나 같은 주소로 붙습니다.
- 토큰은 앱 번들에 들어갑니다. 앱을 팀 밖에 배포하지 않는다는 전제이고, 새더라도 서버 로그인 화면까지만 열립니다. 의심되면 Cloudflare에서 토큰을 폐기하고 새 토큰으로 다시 빌드합니다. 토큰 만료일이 지나도 다시 빌드해야 합니다.
- 헤더는 JS의 API 요청, WebSocket, 단축어 동작이 직접 붙입니다(`apps/mobile/lightsoft/edge-access.ts`). 이미지·첨부처럼 네이티브가 직접 받는 요청은 Access가 첫 응답에 주는 세션 쿠키(`CF_Authorization`)로 통과합니다. curl로는 쿠키만으로 통과하는 것을 확인했고, 앱 안의 이미지는 실제 기기에서 확인이 필요합니다.

## 빠른 추가 (단축어)

먼저 앱에 로그인하고 워크스페이스를 한 번 엽니다. 이때 기본값이 저장됩니다.

**Add Task (새 이슈 화면 열기)**

- Spotlight에서 "Lightica" 또는 "Add Task"를 검색하거나, Siri에게 "Lightica에 할 일 추가"라고 말하거나, 단축어 앱 갤러리의 Lightica 항목을 누릅니다.
- 앱이 열리고 새 이슈 화면이 뜹니다. 프로젝트·상태·담당자는 기본값으로 채워져 있고, 저장 전에 바꿀 수 있습니다.
- 앱의 + 버튼으로 여는 새 이슈 화면은 지금처럼 빈 값에서 시작합니다. 기본값은 단축어로 열 때(`?quick_add=1`)만 채웁니다.

**Quick Add Task (앱을 열지 않고 추가)**

1. 단축어 앱 → 새 단축어 → 동작 추가에서 **Lightica → Quick Add Task**를 고릅니다.
2. "제목"을 **매번 묻기**로 두거나, 앞 단계(텍스트 받아쓰기, 공유 시트 입력 등)의 결과를 넣습니다. "내용"은 선택입니다.
3. 홈 화면, 동작 버튼, 잠금 화면 위젯으로 실행합니다. 결과로 이슈 번호(예: `LIGH-900`)를 돌려주므로 다음 동작에서 쓸 수 있습니다.

기본값은 앱의 **Settings → Quick add**에서 바꿉니다. 프로젝트, 상태, 담당자(멤버·에이전트·스쿼드) 세 가지이고, 바꾼 값은 다음 실행부터 적용됩니다.

- 첫 기본값은 `.env.lightica`의 `EXPO_PUBLIC_QUICK_ADD_DEFAULT_PROJECT`, `EXPO_PUBLIC_QUICK_ADD_DEFAULT_AGENT`와 이름이 정확히 같은 프로젝트·에이전트이고, 상태는 Todo입니다. 이름이 맞는 것이 없으면 비워 둡니다. 이미 기본값이 저장된 기기는 이 값을 다시 읽지 않습니다.
- 기본값은 서버가 아니라 **기기(Keychain)에 워크스페이스별로** 저장됩니다. 서버 API와 DB는 바꾸지 않았고, 이슈는 기존 `POST /api/issues`로 만듭니다.
- 대상 워크스페이스는 앱에서 마지막으로 연 워크스페이스입니다.
- 에이전트가 담당자이고 상태가 Todo면, 앱에서 만든 이슈와 똑같이 그 에이전트의 실행이 시작됩니다.

### 알아 둘 점

- iPhone이 잠겨 있으면 로그인 토큰을 읽지 못해 "잠금을 해제한 뒤 다시 실행" 오류가 납니다(토큰의 Keychain 보호 수준이 upstream 기본값인 "잠금 해제 중"이라서입니다).
- 로그인 세션은 앱을 열 때만 갱신됩니다. 앱을 오래 열지 않아 세션이 만료되면 "로그인이 만료되었습니다"가 나오고, 앱을 열어 다시 로그인하면 됩니다.
- 동작 이름과 안내 문구는 한국어입니다. 앱 화면은 upstream이 지원하는 언어(영어·중국어)만 있습니다.

## 할 일 추가 위젯과 잠금 화면 버튼

Lightica 빌드에는 **할 일 추가** 위젯이 들어 있습니다(LIGH-1482). 위젯을 누르면 앱이 열리고 **Add Task**와 같은 새 이슈 화면이 뜹니다. 제목 칸에 커서가 있고 키보드가 올라온 상태이며, 프로젝트·상태·담당자는 Settings → Quick add의 기본값으로 채워집니다. 저장한 뒤의 동작도 Add Task와 같습니다.

- **홈 화면(작게)**: 홈 화면을 길게 누름 → 왼쪽 위 **편집** → **위젯 추가** → "Lightica" 검색 → **할 일 추가** → **위젯 추가**.
- **잠금 화면(원형·직사각형)**: 잠금 화면을 길게 누름 → **사용자화** → 잠금 화면 → 위젯 칸 → Lightica.
- 위젯 안에서 바로 글자를 입력할 수는 없습니다. iOS 위젯은 버튼과 토글만 지원합니다.

### 잠금 화면 아래 버튼 (iOS 18 이상)

1. Lightica를 한 번 열어 로그인하고 워크스페이스를 선택합니다.
2. 잠금 화면을 길게 누르고 **사용자화**에서 잠금 화면을 고릅니다.
3. 아래쪽에서 바꿀 버튼의 **−**를 누른 뒤 **+** → **Lightica** → **할 일 추가** → **완료**를 누릅니다.
4. 잠금 화면에서 새 버튼을 길게 누르고 잠금을 풀면 위젯과 같은 새 이슈 화면이 열립니다. 제목을 입력하고 저장하기 전에는 이슈가 생기지 않습니다.

제어 센터에서는 **+** → **제어 항목 추가**에서 Lightica를 검색합니다. 동작 버튼을 지원하는 기기에서는 **설정 → 동작 버튼 → 제어 항목**에서 고를 수 있습니다.

| 잠금 화면 사용자화 (오른쪽 아래) | 제어 센터 (왼쪽 위) | 할 일 입력 |
|---|---|---|
| ![잠금 화면에 배치한 위젯 두 개와 제어 항목](screenshots/1-lock-screen.jpg) | ![제어 센터에 추가한 더하기 버튼](screenshots/2-control-center.jpg) | ![제목 입력 칸과 키보드](screenshots/3-add-task.jpg) |

이전 시험 빌드에서 추가한 버튼이 반응하지 않으면 Lightica를 한 번 열고 제어 항목을 지웠다가 다시 추가합니다. 그래도 열리지 않으면 **단축어 실행** 제어 항목에 Lightica의 **Add Task** 동작을 넣은 단축어를 연결할 수 있습니다.

### 동작 방식

- 제어 항목은 iOS 18부터 위젯과 같은 확장에 등록됩니다. [Apple의 안내](https://developer.apple.com/documentation/widgetkit/creating-controls-to-perform-actions-across-the-system)에 따라 `LighticaControlIntent.swift`를 앱과 확장에 모두 넣습니다. 확장에만 있으면 목록에 보여도 앱을 열지 못할 수 있습니다. `OpenIntent`가 잠금 해제 후 앱을 열고 앱에서 위젯과 같은 `<번들 ID>://new-task` 링크를 처리합니다. `OpenURLIntent`는 유니버설 링크용이라 이 커스텀 스킴에는 쓰지 않습니다.
- 위젯은 앱과 다른 프로세스에서 돌아서 앱의 Keychain(현재 워크스페이스)을 읽지 못합니다. 그래서 위젯은 워크스페이스 없이 `<번들 ID>://new-task`를 열고, 앱이 `app/+native-intent.ts`(→ `lightsoft/widget/link.ts`)에서 이 링크를 마지막으로 연 워크스페이스의 `/<워크스페이스>/new-issue?quick_add=1`로 바꿉니다. Add Task가 여는 링크와 같습니다. 로그인하지 않았거나 고른 워크스페이스가 없으면 첫 화면(로그인·워크스페이스 선택)이 열립니다.
- 앱이 꺼져 있다가 링크로 켜지면, upstream의 `app/(app)/_layout.tsx`는 저장된 세션을 복원하는 동안 로그인 화면으로 보내 링크를 버렸습니다. 세션 복원이 끝날 때까지 기다리게 고쳤습니다(위젯과 Add Task 모두 해당).
- 위젯 확장은 `lightsoft/widget/plugin.js`가 prebuild 때마다 `ios/LighticaWidget/`에 다시 쓰고, Xcode 타깃은 처음 한 번만 추가합니다. 기존 `ios/`가 있어도 `scripts/ios-run.sh`의 prebuild로 붙습니다. **Lightica 빌드에만** 붙고 upstream Multica 빌드에는 붙지 않습니다.
- 위젯의 번들 ID는 `<앱 번들 ID>.widget`(예: `dev.lightsoft.lightica.mobile.widget`)입니다. 기기에 설치할 때 자동 서명이 이 ID도 등록합니다. 무료 Apple ID는 7일에 앱 ID 10개까지라 하나를 더 씁니다.
- 위젯 문구는 `apps/mobile/lightsoft/widget/native/ko.lproj/Localizable.strings`에서 번역합니다. 앱의 `ko.lproj/Localizable.strings`(단축어)와 경로가 겹치지 않도록 프로젝트 루트 기준으로 참조합니다(`plugin.js` 머리말).

## 루틴 알림 (매일 예약 알림)

앱의 **Settings → Routine reminders**에서 이름과 시각을 넣어 알림을 만듭니다. 매일 그 시각에 iPhone 알림이 뜹니다. 목록의 스위치로 잠시 끄고, 행을 눌러 고치거나 지웁니다.

- **처음 저장할 때** iOS가 알림 허용을 묻습니다. 거절했다면 화면 위에 안내와 "Open Settings" 버튼이 나오고, 설정 앱에서 켠 뒤 앱으로 돌아오면 저장해 둔 알림이 바로 예약됩니다.
- **로컬 알림만 씁니다.** 서버 API·DB 변경, 푸시 인증서(APNs), 유료 서비스가 없습니다. 비행기 모드에서도 울립니다. 대신 이 폰에서만 울리고 다른 기기와 동기화되지 않습니다.
- 목록은 기기(Keychain)에 저장되고, 예약은 그 목록에서 다시 만듭니다. 앱을 열 때와 앱이 다시 앞으로 올 때마다 이 기능이 만든 예약을 지우고 다시 겁니다. 그래서 백업 복원 등으로 iOS가 예약을 잃어도 앱을 한 번 열면 돌아옵니다. 다른 알림은 건드리지 않습니다(식별자 접두사 `lightica-routine:`).
- 시각은 기기 시간대 기준입니다. 해외에 가면 그곳 시각으로 울립니다.
- iOS는 앱당 대기 중인 로컬 알림을 64개까지만 보관하므로, 루틴은 30개까지만 만들 수 있게 막았습니다.
- 요일 지정은 아직 없습니다(매일만). 앱이 열려 있을 때도 배너가 뜹니다.
- 알림을 눌렀을 때는 앱만 열립니다.

### 푸시 권한(entitlement)을 빼는 이유

expo-notifications를 설치하면 prebuild가 iOS entitlements에 `aps-environment`를 자동으로 넣습니다. 로컬 알림에는 필요 없고, 이 값이 있으면 서명할 때 Push Notifications capability가 필요해집니다(무료 개인 팀은 서명 실패). 그래서 `apps/mobile/lightsoft/routine-reminders/plugin.js`가 이 값을 지웁니다. 나중에 서버 푸시를 붙일 때는 이 플러그인을 빼면 됩니다. 빌드 뒤 `ios/Lightica/Lightica.entitlements`가 빈 `<dict/>`인지로 확인합니다.

### 새 네이티브 모듈

expo-notifications는 네이티브 모듈이라, **이 기능이 들어간 빌드를 새로 설치해야** 알림이 동작합니다. JS만 바뀐 빌드와 달리 기존 앱에 코드만 덮어서는 안 됩니다. 버전은 SDK와 맞춘 `~57.0.22`이고, lockfile은 `57.0.22`로 고정했습니다. 더 높은 패치는 expo-constants를 한 벌 더 끌어와서(앱은 57.0.21) 네이티브 모듈이 두 벌이 됩니다. SDK를 올릴 때는 `pnpm exec expo install expo-notifications`로 함께 올립니다.

## 코드 위치

| 내용 | 위치 |
|---|---|
| 브랜드 스위치, 문구의 제품 이름 치환 | `apps/mobile/lightsoft/brand.ts` |
| Expo 설정(이름·아이콘·번들 ID·플러그인) | `apps/mobile/lightsoft/app-config.js` |
| 런치 화면 | `apps/mobile/lightsoft/launch-screen-plugin.js` |
| 아이콘·런치 이미지 생성 | `lightsoft/desktop/make-icons.sh` → `apps/mobile/assets/lightica/` |
| 로고 컴포넌트 | `apps/mobile/components/brand/lightica-logo.tsx` |
| 접근 프록시 헤더(서비스 토큰) | `apps/mobile/lightsoft/edge-access.ts` |
| 기본값 문서·저장·첫 기본값 | `apps/mobile/lightsoft/quick-add/{config,store,use-quick-add-seed}.ts` |
| 단축어 동작(Swift)과 앱 타깃에 넣는 플러그인 | `apps/mobile/lightsoft/quick-add/native/`, `apps/mobile/lightsoft/quick-add/plugin.js` |
| 설정 화면과 피커 | `apps/mobile/app/(app)/[workspace]/more/settings/quick-add.tsx`, `quick-add-picker/` |
| 홈 화면·잠금 화면 위젯(Swift), 확장 타깃을 넣는 플러그인 | `apps/mobile/lightsoft/widget/native/`, `apps/mobile/lightsoft/widget/plugin.js` |
| 위젯 링크를 새 이슈 화면으로 바꾸기 | `apps/mobile/lightsoft/widget/link.ts`, `apps/mobile/app/+native-intent.ts` |
| 루틴 알림: 목록 문서·예약 계획(순수 함수) | `apps/mobile/lightsoft/routine-reminders/config.ts` |
| 루틴 알림: 권한·예약·앞 화면 표시 | `apps/mobile/lightsoft/routine-reminders/scheduler.ts` |
| 루틴 알림: 저장과 예약 반영(순서 보장) | `apps/mobile/lightsoft/routine-reminders/store.ts` |
| 루틴 알림: 실행·복귀 때 다시 반영 | `apps/mobile/lightsoft/routine-reminders/use-routine-reminders.ts` |
| 루틴 알림: 푸시 entitlement 제거 플러그인 | `apps/mobile/lightsoft/routine-reminders/plugin.js` |
| 루틴 알림 화면(목록, 추가·편집 시트) | `apps/mobile/app/(app)/[workspace]/more/settings/routine-reminders.tsx`, `routine-reminder.tsx` |
| 문구 | `apps/mobile/locales/*/lightsoft.json` |

upstream 파일에는 연결 코드만 넣었습니다: `app.config.ts`, `app/(app)/_layout.tsx`(세션 복원 대기), `app/(app)/[workspace]/_layout.tsx`, `more/settings.tsx`, `(auth)/login.tsx`, `(auth)/verify.tsx`, `lib/i18n/resources.ts`, `lib/i18n/singleton.ts`, `data/api.ts`, `data/realtime/ws-client.ts`, `vitest.config.ts`, `package.json`(스크립트, `expo-notifications` 의존성), 루트 `.gitignore`, `pnpm-lock.yaml`. 릴리스 merge에서 충돌이 나면 이 지점부터 확인하세요.

Swift 동작은 JS 없이 실행되므로 앱이 expo-secure-store로 쓴 Keychain 항목(토큰, 현재 워크스페이스, 기본값 문서)을 직접 읽습니다. 키 이름과 저장 형식이 어긋나면 `apps/mobile/lightsoft/quick-add/config.test.ts`가 실패합니다. expo-secure-store를 올린 뒤 이 테스트가 깨지면 `LighticaQuickAddCore.swift`의 `keychainServices`를 맞춥니다.

## 확인

```bash
pnpm --filter @multica/mobile typecheck
pnpm --filter @multica/mobile lint
pnpm --filter @multica/mobile test
bash apps/mobile/lightsoft/quick-add/native/test.sh   # Swift 요청·오류 처리 (macOS + Xcode)
bash apps/mobile/lightsoft/widget/native/test.sh /path/to/Lightica.app   # 빌드 후 앱·확장 인텐트와 스킴 확인
```

단축어 동작 자체(App Intents 등록, Keychain 읽기)는 실제 기기나 시뮬레이터에 설치해 단축어 앱에서 확인합니다.

### 동작 이름과 Siri 문구의 언어

동작 이름과 문구의 원문은 영어이고(`LighticaQuickAddIntent.swift`), 번역은 `apps/mobile/lightsoft/quick-add/native/<언어>.lproj/`에 둡니다. `AppShortcuts.strings`는 Siri·Spotlight 문구, `Localizable.strings`는 입력 항목 이름입니다. 언어를 추가하려면 폴더를 하나 더 만들면 됩니다.

Spotlight·Siri·갤러리에 나오는 앱 단축어는 **Add Task** 하나입니다. 이 동작은 앱을 연 뒤 번들 ID를 스킴으로 쓰는 링크(`<번들 ID>://<워크스페이스>/new-issue?quick_add=1`)를 엽니다. 번들 ID 스킴은 Expo가 모든 빌드에 등록하므로 같은 기기에 설치된 다른 변형(Multica, Dev 빌드)이 링크를 가로채지 않습니다. 앱이 꺼져 있었어도 expo-linking이 이 링크를 보관했다가 라우터의 첫 경로로 넘깁니다.

iOS는 기기 언어의 문구가 없으면 앱 단축어를 등록하지 않습니다. 그래서 한국어 기기에는 `ko.lproj/AppShortcuts.strings`가 꼭 있어야 합니다. 플러그인은 이 파일들을 언어별 파일이 아니라 지역화 리소스 하나(variant group)로 프로젝트에 넣습니다. `AppShortcuts.strings` 리소스가 둘 이상이면 Xcode가 문구 데이터 생성을 경고 없이 건너뜁니다. 빌드 뒤에는 앱 번들의 `Metadata.appintents/root.ssu.yaml`에 `locale: ko`가 있는지로 확인합니다.
