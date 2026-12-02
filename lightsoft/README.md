# Lightsoft 팀 웹 클라이언트

이 브랜치(`lightsoft/dev`)는 팀 전용 기능을 넣는 작업 브랜치입니다. 기준은 **운영 Multica가 쓰는 upstream 릴리스 태그**입니다.
매일 05:00 자동 작업이 upstream 최신 릴리스를 이 브랜치에 merge하고, 이 브랜치로 운영 backend를 다시 빌드해 올립니다(`lightsoft/ops/README.md`). upstream `main`은 이 브랜치에 merge하지 마세요. 운영 API보다 앞서서 404가 납니다.
팀 웹 클라이언트는 따로 띄우고, **API와 DB는 Mac Studio에서 도는 운영 Multica를 씁니다.** 운영 backend 이미지는 이 브랜치로 빌드한 것입니다(아래 "포크 backend").

| | 주소 | 내용 |
|---|---|---|
| 운영 (원본) | https://mac-studio.taile83671.ts.net:3443 | self-host Multica (compose 프로젝트 `multica`) |
| **팀 클라이언트** | https://mac-studio.taile83671.ts.net:3444 | 이 브랜치로 빌드한 웹 (compose 프로젝트 `multica-team-web`) |
| 팀 클라이언트 (tailnet 밖) | 예: https://lightica.lightsoft.dev | 같은 팀 웹. Cloudflare Tunnel + Access 뒤, Access 계정으로 자동 로그인 (`lightsoft/access/README.md`, LIGH-253) |

쿠키가 같은 호스트에 저장되므로, 운영(:3443)에 로그인했다면 팀 클라이언트(:3444)에서도 로그인된 상태입니다.

## 구성

```
브라우저 ──https──▶ tailscale serve :3444
                    ├─ /                            → 127.0.0.1:13000  (multica-team-web-web-1, 이 브랜치의 Dockerfile.web 빌드)
                    ├─ /api /ws /v1 /health         → 127.0.0.1:8080   (운영 backend, 이 브랜치로 빌드한 이미지)
                    ├─ /lightsoft-term              → 127.0.0.1:13200  (프로젝트 터미널 게이트웨이, launchd)
                    ├─ /lightsoft-secrets           → 127.0.0.1:13300  (시크릿 매니저, launchd)
                    ├─ /lightsoft-usage             → 127.0.0.1:13500  (구독 한도, launchd. LIGH-113)
                    └─ /lightica                    → 127.0.0.1:13400  (Lightica 릴리스 피드, launchd. LIGH-191)
```

- tailnet 밖 접속(Cloudflare Tunnel + Access, Access 계정으로 자동 로그인)은 `lightsoft/access/README.md`에 설정 순서·로그인 규칙·끄는 법이 있습니다. 브라우저 전용이고, 터미널은 그 경로로 열지 않습니다.
- 프로젝트 터미널(owner/admin 전용)은 `lightsoft/terminal/README.md`에 설치·규칙이 있습니다. 팀 클라이언트 이미지와 별개로 `bash lightsoft/terminal/install.sh`로 갱신합니다.
- 팀 데스크톱 앱 **Lightica**(팀 클라이언트 서버에 붙는 서명·공증된 macOS 앱)의 빌드·배포는 `lightsoft/desktop/README.md`에 있습니다. 릴리스는 `lightsoft/desktop/release.sh`가 `/lightica/` 피드에 게시하고, 설치된 앱은 그 피드에서 새 버전을 찾습니다.
- 팀 빌드 버전은 `<upstream 릴리스>-<YYYYMMDD>[.N]`(예: `0.11.0-20261119`)이고 `lightsoft/version.sh` 한 곳에서 계산합니다. Lightica와 번들 CLI가 이 버전을 씁니다.
- 구독 한도(팀 → 구독 한도)는 `lightsoft/usage/README.md`에 설치·계정 설정·규칙이 있습니다. Claude Max와 Codex 계정의 세션·주간 한도 사용률과 추이를 보여 줍니다. 서비스는 `bash lightsoft/usage/install.sh`로 갱신하고, 화면은 팀 클라이언트 이미지에 들어 있습니다.
- 시크릿 매니저(팀 → 시크릿)는 `lightsoft/secrets/README.md`에 설치·규칙·에이전트 사용법이 있습니다. 서비스는 `bash lightsoft/secrets/install.sh`로 갱신하고, 화면은 팀 클라이언트 이미지에 들어 있습니다. 마스터 키(`~/.multica/secrets/master.key`)는 DB와 따로 오프라인에 보관합니다.

- 컨테이너 안에서 서버 측 API 요청은 `REMOTE_API_URL=http://host.docker.internal:8080`으로 보냅니다. 운영 compose 네트워크에는 붙지 않습니다.
- 운영 backend는 WebSocket Origin을 `~/.multica/server/.env`의 `CORS_ALLOWED_ORIGINS`로 검사합니다. 여기에 `https://mac-studio.taile83671.ts.net:3444`, `http://localhost:13000`, `http://localhost:13100`을 추가했습니다(LIGH-99).

## 변경 사항 배포 (팀 클라이언트 갱신)

`lightsoft/dev`에 push하면 다음 날 05:00 자동 작업이 다시 빌드합니다. 바로 반영하려면:

```bash
cd ~/lightsoft-projects/multica-custom      # lightsoft/dev 브랜치
git pull
TEAM_WEB_VERSION="lightsoft-dev-$(git rev-parse --short HEAD)" \
  docker compose -f lightsoft/docker-compose.team-web.yml up -d --build
```

- 멈추기: `docker compose -f lightsoft/docker-compose.team-web.yml down`
- 로그 보기: `docker logs -f multica-team-web-web-1`
- Tailscale 노출 해제: `tailscale serve --https=3444 off`

## 로컬 개발 (hot reload)

```bash
make web-dev    # http://localhost:13100, API는 운영 127.0.0.1:8080
```

- 이 설정은 로컬 전용 `.env`(git 제외)에 들어 있습니다: `REMOTE_API_URL=http://127.0.0.1:8080`, `FRONTEND_PORT=13100`.
- `pnpm dev:web`만 실행하면 3000번으로 떠서 운영 웹과 겹칩니다. 반드시 `make web-dev`로 실행하세요.

## 팀 기능

### 채팅 모델·effort 선택 (LIGH-104)

- 채팅 입력창에서 그 채팅에만 적용할 모델과 effort를 고릅니다. 에이전트 기본 설정은 바뀌지 않습니다. 대상 런타임은 Claude Code, Codex, pi입니다.
- 고른 값은 다음 메시지를 보낼 때 그 태스크의 `context`(`lightsoft_model_selection` 키)에 기록됩니다. 이후 메시지는 같은 세션의 마지막 값을 따릅니다. DB 스키마는 바꾸지 않습니다. 데몬도 바꾸지 않습니다. 서버가 claim 응답의 `model`/`thinking_level`을 이 값으로 바꿔 줍니다.
- **포크 backend가 있어야 동작합니다.** 운영 backend가 upstream 이미지면 `GET /api/lightsoft/capabilities`가 404를 돌려주고, 선택기가 숨겨집니다(아래 "포크 backend").
- 포크 코드는 새 파일에 모았습니다: `server/internal/{handler,service}/lightsoft_chat_model.go`, `server/pkg/db/queries/lightsoft_chat_model.sql`, `packages/core/chat/model-selection.ts`, `packages/core/api/lightsoft-chat-model-selection.ts`, `packages/views/chat/components/chat-model-selection-picker.tsx`.
- upstream 파일에는 연결 코드만 몇 줄 넣었습니다: `chat.go`, `task.go`, `daemon.go`, `router.go`, `client.ts`, `use-chat-controller.ts`, `chat-page.tsx`, `chat-window.tsx`. 릴리스 merge에서 충돌이 나면 이 지점부터 확인하세요.

### 한글 등 비라틴 입력 상태에서도 단축키 동작 (LIGH-346)

- 한글 입력 상태에서 `ㄷ`을 누르면 `E` 단축키가 동작합니다. 비라틴 글자(한글, 키릴, 그리스, 가나 등)는 `KeyboardEvent.key` 대신 물리 키(`code`, 예: `KeyE`)로 해석합니다. 라틴 배열(AZERTY, Dvorak, 독일어 등)은 지금처럼 입력된 글자 그대로 씁니다.
- 설정의 단축키 녹화도 같은 규칙이라, 한글 상태에서 녹화해도 `E`로 저장됩니다. 예전에 `ㄷ`처럼 한글로 저장된 단축키도 계속 동작합니다.
- 코드는 `packages/core/shortcuts/definitions.ts`의 `eventKey` 한 곳입니다. 글자를 직접 비교하던 곳(첨부 미리보기 `G`/`I`, 산출물 개요 `G`, 피커의 `Ctrl+N/J/P/K`)은 `shortcutFromEvent(e)?.key`로 바꿨습니다. 릴리스 merge에서 충돌이 나면 이 파일들부터 확인하세요.
- 데스크톱 앱 고정 단축키(`⌘W` 탭 닫기, `⌘R` 새로고침 차단, `⇧⌘N` 새 창)도 같은 규칙입니다(`apps/desktop/src/main/keyboard-shortcuts.ts`의 `letterKey`). 고치기 전에는 한글 상태의 `⌘W`가 기본 메뉴의 창 닫기로 넘어갔습니다. 숫자·기호 고정 단축키(`⌘1`~`⌘9`, 줌, `⌘,`)는 한글 배열도 같은 글자를 내므로 그대로입니다.

### 프로젝트별 CLI 자격증명 (LIGH-588)

프로젝트마다 gcloud·wrangler 같은 CLI를 그 프로젝트 계정으로 쓰게 합니다. 비밀 값은 **assentd 금고**에만 둡니다. 이 기능이 없으면 Mac Studio에서는 누가 쓰든 Mac 계정(zimin)의 로그인이 쓰입니다.

- **켜기**: 프로젝트에 폴더 `~/.multica/project-credentials/<프로젝트 ID>/`를 만들면 켜집니다. 폴더가 없는 프로젝트는 지금처럼 Mac 계정의 로그인을 씁니다.
- **적용 대상**: 그 프로젝트에서 연 **프로젝트 터미널**과, 그 프로젝트 이슈를 처리하는 **에이전트 태스크**입니다. 에이전트 쪽은 폴더가 있는 맥의 데몬에서만 적용되고, 이 브랜치로 빌드한 Lightica 데몬이 필요합니다.
- **폴더 내용**
  - `gcloud/`: `CLOUDSDK_CONFIG`가 이 폴더를 가리킵니다. gcloud 설정과 짧게 쓰는 토큰 캐시가 여기 쌓입니다. Mac 계정의 gcloud 로그인으로는 넘어가지 않습니다.
  - `assentd`: `변수=금고 이름` 또는 `변수=금고 이름.필드` 줄입니다(예: `CLOUDFLARE_API_TOKEN=ACME_CF_TOKEN`, `GOOGLE_APPLICATION_CREDENTIALS=ACME_GCP_SA.FILE`). **값이 아니라 이름만** 적습니다.
  - `env`: 비밀이 아닌 설정입니다(`CLOUDFLARE_ACCOUNT_ID`, `CLOUDSDK_CORE_PROJECT` 등). 값이 셸 env에 그대로 들어갑니다.
  - 두 파일 모두 `#` 주석, `export `, 따옴표를 쓸 수 있고 `$VAR`는 풀지 않습니다. `HOME`·`PATH`·`MULTICA_*` 같은 변수는 넣을 수 없고, 한 변수를 두 파일에 같이 둘 수도 없습니다.
- **쓰기**: `lightsoft-cred run -- <명령>`으로 실행합니다(예: `lightsoft-cred run -- wrangler deploy`).
  - `assentd run`이 금고 주인의 휴대폰으로 승인을 요청합니다. 승인하면 값이 **그 명령의 env에만** 들어가고, 출력에서는 가려집니다.
  - 휴대폰에 보이는 사유는 `[프로젝트] 사람 또는 에이전트: 명령`입니다. `--reason "..."`으로 바꿀 수 있습니다.
  - `lightsoft-cred status`는 연결된 이름과 금고에 있는지를 보여 줍니다. 값은 보여 주지 않습니다.
- **헬퍼 없이 실행하면 실패합니다.** 터미널과 에이전트 env에는 연결된 변수마다 자리표시자(`lightsoft-cred-run-required`, 파일이면 없는 경로)가 들어 있습니다. 그래서 `wrangler deploy`를 그냥 실행하면 Mac 계정의 OAuth 로그인으로 넘어가지 않고 인증 오류가 납니다. 연결하지 않은 CLI는 Mac 계정 로그인을 그대로 씁니다.
- **승인하는 사람**: assentd 승인은 **금고 주인(zimin)의 휴대폰**으로만 갑니다. 팀원이 터미널에서 쓸 때도, 에이전트가 쓸 때도 마찬가지입니다. 승인한 뒤 grant 시간 동안은 다시 묻지 않을 수 있고, 한동안 묻지 않게 하려면 휴대폰에서 스위치를 켭니다.
- **gcloud는 서비스 계정 키 파일**을 금고에 `file`로 넣고, `CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE`와 `GOOGLE_APPLICATION_CREDENTIALS`에 `NAME.FILE`로 연결합니다.
  - gcloud는 명령마다 키를 읽고 사본을 남기지 않습니다. 키 파일은 `--temp-files`로 0600 임시 파일이 되고, 명령이 끝나면 지워집니다.
  - `gcloud auth activate-service-account`는 쓰지 않습니다. 키를 `gcloud/`에 복사해서 승인 없이 쓸 수 있게 됩니다.
  - 프로젝트는 `env`의 `CLOUDSDK_CORE_PROJECT`로 정합니다.
- **wrangler는 API 토큰**을 씁니다. Mac Studio에는 `~/.wrangler`가 있어서 wrangler의 OAuth 로그인 위치를 프로젝트별로 옮길 수 없습니다. `wrangler login` 콜백도 `localhost:8976`이라 원격 브라우저에서는 끝나지 않습니다.
- **에이전트에게 알리기**: 프로젝트 설명에 "CLI 자격증명이 필요한 명령은 `lightsoft-cred run -- <명령>`으로 실행한다(승인을 최대 5분 기다린다)" 같은 줄을 넣습니다. 프로젝트 설명은 에이전트 브리프에 들어갑니다.
- **잘못된 파일**: 터미널은 열리지만 `env`·`assentd`는 적용하지 않고(gcloud 폴더만 적용) 화면 위에 오류 줄을 보여 줍니다. 에이전트 태스크는 `파일:줄` 오류로 실패합니다. 다른 계정으로 배포되는 일을 막으려는 것입니다.

설정 순서 (그 프로젝트의 터미널에서):

```bash
D=~/.multica/project-credentials/$LIGHTSOFT_PROJECT_ID
mkdir -p "$D" && chmod 700 "$D"

# 1) 금고에 넣기: 토큰 값은 휴대폰(또는 휴대폰이 알려 주는 drop 페이지)에서 입력
assentd ask ACME_CF_TOKEN --description "Acme Cloudflare API 토큰" --modes command --reason "Acme 배포용 토큰 등록"
assentd deposit ACME_GCP_SA --type file --filename sa.json --description "Acme GCP 서비스 계정" \
  --reason "Acme 배포용 키 등록" < sa.json && rm sa.json

# 2) 연결: 이름만 적습니다
cat > "$D/assentd" <<'EOF'
CLOUDFLARE_API_TOKEN=ACME_CF_TOKEN
CLOUDSDK_AUTH_CREDENTIAL_FILE_OVERRIDE=ACME_GCP_SA.FILE
GOOGLE_APPLICATION_CREDENTIALS=ACME_GCP_SA.FILE
EOF
cat > "$D/env" <<'EOF'
CLOUDFLARE_ACCOUNT_ID=<계정 ID>
CLOUDSDK_CORE_PROJECT=acme-prod
EOF

# 3) 터미널을 다시 열고 확인
lightsoft-cred status
lightsoft-cred run -- wrangler deploy
lightsoft-cred run -- gcloud run deploy api --source .
```

- 여러 프로젝트가 같은 계정을 쓰면 한 폴더를 만들고 나머지는 심볼릭 링크로 연결합니다.
- 켠 것을 끄려면 폴더를 지우거나 이름을 바꿉니다. 다음 터미널과 다음 태스크부터 적용됩니다.
- **한계**
  - 터미널과 에이전트는 모두 같은 Mac 계정(zimin)으로 돕니다. 그래서 `unset`으로 자리표시자를 지우고 Mac 계정 로그인을 쓰는 것은 막지 못합니다.
  - 금고 값은 다른 OS 계정(`_assentd`)이 지키므로, 승인 없이는 읽을 수 없습니다.
  - `gcloud auth login`도 동작하지만, 이렇게 받은 refresh token은 `gcloud/`에 평문으로 남습니다. 금고의 서비스 계정 키를 쓰는 쪽을 권장합니다.
- **코드**
  - 같은 형식을 세 곳이 읽으므로 함께 고칩니다: 터미널 `lightsoft/terminal/credentials.go`, 데몬 `server/internal/daemon/lightsoft_project_credentials.go`, 헬퍼 `lightsoft/credentials/lightsoft-cred`.
  - upstream 파일은 `server/internal/daemon/daemon.go`의 `runTask` 두 곳만 고쳤습니다(`applyLightsoftProjectCredentials` 호출, Codex 셸 허용 목록에 이름 추가). 릴리스 merge에서 충돌이 나면 여기부터 확인하세요.
  - 테스트: `cd lightsoft/terminal && go test ./...`, `bash lightsoft/credentials/lightsoft-cred.test.sh`(가짜 assentd 사용), `cd server && go test ./internal/daemon/ -run LightsoftProjectCredentials`.
- **배포**
  - 터미널과 헬퍼: `bash lightsoft/terminal/install.sh`로 적용합니다. 헬퍼는 `~/.local/bin/lightsoft-cred`에 설치되고, 실행하면 열린 터미널이 닫힙니다.
  - 에이전트: Lightica를 릴리스(`lightsoft/desktop/release.sh`)하고, Mac Studio 앱을 업데이트해 데몬을 재시작해야 적용됩니다.

## 포크 backend (운영)

운영 backend 컨테이너(`multica-backend-1`)는 이 브랜치로 빌드한 이미지 `localhost/lightsoft/multica-backend`를 씁니다(LIGH-190). 운영 웹(:3443), DB, Tailscale 설정은 upstream 그대로입니다. 포크 backend는 upstream API에 팀 기능만 더한 것이라, 운영 웹과 모바일도 지금처럼 동작합니다.

- `~/.multica/server/.env`의 `MULTICA_BACKEND_IMAGE=localhost/lightsoft/multica-backend`가 스위치입니다. 일일 자동 작업도 이 값을 보고 포크 backend를 빌드할지 정합니다.
- 이미지에는 태그가 두 개 붙습니다.
  - `v0.11.0`: 운영 compose가 실제로 쓰는 이름입니다. compose는 backend와 web에 같은 `MULTICA_IMAGE_TAG`를 쓰므로, 포크 이미지도 upstream 릴리스 태그를 달아야 합니다. 다시 빌드하면 이 태그가 새 이미지로 옮겨 갑니다.
  - `0.11.0-YYYYMMDD[.N]`: 빌드마다 하나씩 붙고 옮겨지지 않습니다. 형식은 Lightica와 같고 `lightsoft/version.sh`가 계산합니다. 도움말 메뉴의 "서버 버전"과 `/api/config`의 `server_version`에 이 값이 보입니다. `/health`의 `commit`은 빌드한 이 브랜치 커밋입니다.
- 이름이 `localhost/`로 시작하는 것은 레지스트리에 올리지 않는 로컬 이미지라서입니다. `compose pull`로 받을 수 없으므로 실패하고, 남의 이미지를 받아 올 일도 없습니다. backend는 pull하지 말고 빌드합니다.
- 빌드 목록: `docker images localhost/lightsoft/multica-backend`. 일일 작업이 최근 5개 빌드와 현재·직전 릴리스 태그만 남깁니다.

```bash
bash lightsoft/backend/build.sh       # HEAD로 빌드 (server/ 변경이 커밋돼 있어야 함). 팀 버전을 출력
bash lightsoft/backend/verify.sh      # 격리 Postgres(127.0.0.1:5434) + backend(18080)에 띄워 API 스모크 후 정리
```

**배포.** `lightsoft/dev`의 `server/`·`Dockerfile`·`docker/`가 바뀌면 다음 05:00 작업이 다시 빌드해 올립니다. 프런트만 바뀌었으면 backend는 재시작하지 않습니다. 바로 올리려면 일일 작업을 한 번 실행합니다. 빌드, DB 백업, 전환, 헬스 확인, 실패 시 롤백까지 같은 절차로 진행됩니다.

```bash
launchctl kickstart gui/$(id -u)/dev.lightsoft.multica-daily-update
tail -f ~/.multica/ops/logs/daily-update-$(date +%Y%m%d).log
```

**롤백.**

```bash
cd ~/.multica/server
# 직전 포크 빌드로: 그 빌드의 팀 버전 태그를 운영 태그로 다시 붙인다
docker tag localhost/lightsoft/multica-backend:<이전 팀 버전> localhost/lightsoft/multica-backend:$(grep '^MULTICA_IMAGE_TAG=' .env | cut -d= -f2)
docker compose -f docker-compose.selfhost.yml up -d --no-deps backend
# upstream 이미지로: 스위치를 되돌린다 (스키마가 같아 DB 복원은 필요 없음)
sed -i '' 's|^MULTICA_BACKEND_IMAGE=.*|MULTICA_BACKEND_IMAGE=ghcr.io/multica-ai/multica-backend|' .env
docker compose -f docker-compose.selfhost.yml up -d --no-deps backend
curl -s http://127.0.0.1:8080/health   # commit 확인
```

upstream으로 되돌리면 팀 기능(모델·effort 선택기 등)이 숨겨지고, 일일 작업도 upstream 이미지를 받는 예전 방식으로 돌아갑니다. 다시 포크로 가려면 스위치를 `localhost/lightsoft/multica-backend`로 바꾸고 위 배포 명령을 실행합니다. 처음 전환할 때처럼 `build.sh`로 먼저 빌드해 두면 `up -d --no-deps backend`만으로도 됩니다.

**주의.**

- 서버 코드를 바꾸는 PR은 merge하면 다음 날 05:00에 운영 backend로 나갑니다. 운영 웹(:3443)과 모든 데몬이 이 backend를 씁니다.
- 포크에 DB 마이그레이션을 추가하지 않습니다. upstream 번호와 겹치고, upstream 이미지로 되돌리기 어려워집니다. 팀 기능은 LIGH-104처럼 스키마를 바꾸지 않고 만듭니다. 꼭 필요하면 구현 전에 설계를 올려 확인받습니다.
- 헬스 확인에 실패해 롤백된 트리는 다음 날 다시 배포하지 않습니다. 새 커밋을 올리거나 `~/.multica/ops/state/fork-backend.failed`를 지우면 다시 시도합니다.

## ⚠️ 주의

- **버전 맞춤**: 운영 backend와 이 브랜치는 같은 릴리스(현재 v0.11.0)를 기준으로 합니다. 운영 버전은 `~/.multica/server/.env`의 `MULTICA_IMAGE_TAG`에 고정돼 있고, 자동 작업이 함께 올립니다.
- **운영 DB에는 운영 backend 컨테이너만 붙입니다.** 그 이미지는 위 절차로만 만들고 바꿉니다. 개발용 backend(`go run ./cmd/server`, `cmd/migrate`)는 운영 DB에 붙이지 않습니다. 마이그레이션과 백그라운드 작업이 겹칩니다.
- 레포의 `docker-compose.yml`도 이름이 `multica`라서 운영 stack과 겹칩니다. `make dev`, `make setup*`, `make db-*`를 기본값으로 실행하지 마세요. 로컬 `.env`와 `docker-compose.override.yml`이 격리된 `multica-custom` 프로젝트(Postgres 5434)로 우회시키는 안전장치입니다.
- `localhost:8080`은 IPv6로 다른 프로세스가 잡고 있습니다. 운영 API는 항상 `127.0.0.1:8080`으로 지정하세요.
