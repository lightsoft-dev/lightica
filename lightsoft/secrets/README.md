# 시크릿 매니저 (LIGH-112)

구성원이 쓰는 시크릿(API 키, 토큰, 비밀번호)을 저장해 두고, 권한을 받은 사람과 에이전트만 꺼내 쓰게 하는 서비스입니다. 팀 클라이언트(:3444)와 Lightica(팀 데스크톱 앱)의 **팀 → 시크릿** 메뉴에서 관리합니다.

```
브라우저 (:3444/{워크스페이스}/secrets)  Lightica (팀 → 시크릿)  에이전트 (lightsoft-secrets CLI)
  └─ tailscale serve :3444 /lightsoft-secrets → 127.0.0.1:13300  lightsoft-secrets-server (launchd)
                                                  ├─ 사람: 웹은 multica_auth 쿠키, Lightica는 Bearer 세션 토큰 → 운영 API(127.0.0.1:8080)로 확인
                                                  ├─ 에이전트: 연결 토큰(lss_) + 태스크 토큰(MULTICA_TOKEN)
                                                  └─ ~/.multica/secrets/secrets.db  (값은 AES-256-GCM 암호문)
```

- 운영 backend·DB·`~/.multica/server/.env`는 바꾸지 않습니다. 서비스는 호출한 사람이나 에이전트의 자격증명으로 운영 API를 읽고, 에이전트를 연결할 때만 upstream `PUT /api/agents/{id}/env`로 그 에이전트의 custom_env에 토큰을 씁니다.
- upstream 코드와 섞이지 않게 이 폴더에 별도 Go 모듈로 있습니다.
- 화면과 클라이언트는 웹과 Lightica가 같이 씁니다.
  - 클라이언트(스키마, 요청, mutation): `packages/core/lightsoft/secrets/`
  - 화면: `packages/views/lightsoft/secrets/`
  - 경로: 웹은 `apps/web/app/[workspaceSlug]/(dashboard)/secrets/`, Lightica는 `apps/desktop/src/renderer/src/routes.tsx`의 `secrets`
- 서비스 주소는 플랫폼마다 다르게 정합니다.
  - 웹: 같은 origin의 `/lightsoft-secrets`(`configureSecretsService`)
  - Lightica: API 주소(`~/.lightica/desktop.json`의 `apiUrl`, 기본 :3444) + `/lightsoft-secrets`
- 일일 merge 충돌을 줄이려고 upstream 파일은 몇 줄만 고쳤습니다.
  - `packages/core/paths/spaces.ts`: 한 줄
  - `packages/views/layout/panels/team-panel.tsx`: 메뉴 링크
  - `packages/core/package.json`, `packages/views/package.json`: exports 한 줄씩
  - `apps/desktop/src/renderer/src/routes.tsx`: 경로 하나

## 규칙

| 항목 | 동작 |
|---|---|
| 이름 | 워크스페이스 안에서 유일합니다. 영문 대문자로 시작하고 대문자·숫자·`_`만 씁니다(예: `ZIMIN_GITHUB_TOKEN`). |
| 관리 | 값·설명 수정, 권한 변경, 삭제는 만든 사람과 워크스페이스 owner/admin이 할 수 있습니다. 시크릿은 워크스페이스 구성원 누구나 만들 수 있습니다. |
| 읽기 | 만든 사람, 그리고 권한을 받은 구성원·에이전트·스쿼드(스쿼드에 속한 사람·에이전트)만 읽을 수 있습니다. owner/admin도 권한이 없으면 값을 볼 수 없습니다. 자기 자신에게 권한을 줄 수는 있고, 이 변경은 기록에 남습니다. |
| 에이전트 연결 | 에이전트 owner나 owner/admin이 **에이전트 연결** 탭에서 연결합니다. 서비스가 에이전트 전용 토큰을 만들어 custom_env에 `LIGHTSOFT_SECRETS_TOKEN`·`LIGHTSOFT_SECRETS_URL`로 넣습니다(다른 키는 그대로 둡니다). 다음 실행부터 적용됩니다. 재발급하면 이전 토큰은 바로 막히고, 연결을 해제하면 토큰을 폐기하고 두 키를 지웁니다. |
| 사람 인증 | 웹은 로그인 쿠키(`multica_auth`)를, Lightica는 앱이 가진 세션 토큰을 `Authorization: Bearer`로 보냅니다. 둘 다 세션 JWT만 받고 `mat_`·`mul_` 같은 기계용 토큰은 거부합니다. 쿠키로 보낸 쓰기 요청은 브라우저가 자동으로 붙이는 자격증명이라 CSRF 헤더와 Origin(:3444)을 검사합니다. Bearer 요청은 호출자가 직접 붙여야 하므로 이 검사를 하지 않습니다. |
| 에이전트 인증 | 연결 토큰과 함께 그 태스크의 `MULTICA_TOKEN`이 있어야 합니다. 서비스는 이 토큰으로 운영 API를 읽어, 살아 있는 태스크이고 같은 워크스페이스인지 확인합니다. |
| 암호화 | 값마다 nonce를 새로 만들어 AES-256-GCM으로 암호화합니다. 추가 데이터(AAD)에 워크스페이스·시크릿 ID·버전을 넣어서, 행을 바꿔치기하면 복호화가 실패합니다. 목록 응답·로그에는 값이 나오지 않습니다. |
| 기록 | 생성·수정·삭제·권한 변경·값 보기(사람)·에이전트 조회·거부·연결·해제를 `audit` 테이블에 남깁니다. 값은 기록하지 않습니다. 값을 내주기 전에 기록부터 쓰고, 기록에 실패하면 값을 내주지 않습니다. |
| 기록 보기 | **에이전트 접근 기록** 탭에서 봅니다. owner/admin은 워크스페이스 전체를 볼 수 있습니다. 다른 구성원은 자기가 만든 시크릿에 대한 기록, 자기 행동, 자기 에이전트의 행동만 볼 수 있습니다. |

## 에이전트에서 쓰기

```bash
lightsoft-secrets list                                   # 이 에이전트가 읽을 수 있는 이름
lightsoft-secrets exec GITHUB_TOKEN -- gh repo list      # 값을 출력하지 않고 env로만 넣어 실행 (권장)
lightsoft-secrets exec --env GITHUB_TOKEN=ZIMIN_GITHUB_TOKEN -- gh pr list   # env 이름 바꿔 넣기
lightsoft-secrets get OPENAI_API_KEY                     # 값을 stdout으로 (로그에 남지 않게 주의)
```

- Mac Studio에서는 `install.sh`가 CLI를 `~/.local/bin/lightsoft-secrets`에 설치합니다.
- 다른 맥의 데몬에서 도는 에이전트는 CLI 없이 HTTP로 부릅니다.
  ```bash
  curl -fsS -H "Authorization: Bearer $LIGHTSOFT_SECRETS_TOKEN" -H "X-Multica-Token: $MULTICA_TOKEN" \
    -H "X-Task-ID: $MULTICA_TASK_ID" "$LIGHTSOFT_SECRETS_URL/v1/secrets/NAME"   # → {"name","value"}
  ```
- 권한이 없는 이름과 없는 이름은 똑같이 404로 답합니다. 에이전트가 이름을 하나씩 대 보며 확인할 수 없게 하려는 것입니다. 거부된 조회도 기록에 남습니다.

## GitHub 연결 (LIGH-576)

에이전트 작업이 **시킨 사람의 GitHub 계정**으로 나가게 합니다. 각자 **설정 → 계정 → GitHub 연결**에 fine-grained PAT를 등록하면, 그 사람이 시킨 실행의 git commit·push와 gh가 그 계정으로 나갑니다. 연결이 없으면 지금처럼 runtime 머신의 계정으로 돕니다.

```
설정 → 계정 → GitHub 연결 ──PUT /lightsoft-secrets/api/w/{ws}/github-identity──▶ github_identities (토큰은 AES-256-GCM 암호문)
데몬 claim ─▶ 포크 backend buildClaimedTaskResponse ─▶ applyGitHubIdentity (server/internal/handler/lightsoft_github_identity.go)
               └─ POST http://host.docker.internal:13300/internal/github-identity/resolve  (내부 토큰, 2초 제한)
             ─▶ claim 응답의 agent.custom_env에 합침 ─▶ 데몬이 실행 env로 넣음 (DB에는 쓰지 않음)
```

| 항목 | 동작 |
|---|---|
| 토큰 | fine-grained PAT(`github_pat_`)만 받습니다. 저장할 때 GitHub `GET /user`로 계정을 확인하고 만료일을 적어 둡니다. 저장한 토큰은 본인도 다시 볼 수 없습니다. 등록·교체·해제는 본인만 합니다(owner/admin도 남의 연결은 못 바꿉니다). 연결은 워크스페이스·사람마다 하나입니다. |
| 커밋 작성자 | 기본값은 GitHub 이름(없으면 login)과 `<id>+<login>@users.noreply.github.com`입니다. 바꿀 수 있고, 다른 계정의 토큰으로 바꾸면 그 계정의 기본값으로 돌아갑니다. |
| 누구 계정인가 | 태스크의 `originator_user_id`(권한용 값)입니다. 사람이 직접 시킨 실행과, 에이전트가 이어받은 실행은 원래 시킨 사람을 따릅니다. 오토파일럿·시스템 실행은 originator가 없어 머신 계정으로 돕니다. |
| 우선순위 | 에이전트 `custom_env`에 `GH_TOKEN`·`GITHUB_TOKEN`·`GIT_AUTHOR_*`·`GIT_COMMITTER_*`·`GIT_CONFIG_*` 중 하나라도 있으면 에이전트 설정을 따르고, 사람 연결은 하나도 넣지 않습니다. 기록에는 「건너뜀(에이전트 env에 git 설정 있음)」으로 남습니다. |
| 허용 runtime | **본인 소유 runtime은 항상 받습니다.** 다른 사람 소유 runtime(예: mac-studio)은 본인이 체크해야 받습니다. 그 runtime 머신의 사용자는 실행 env의 토큰을 볼 수 있기 때문입니다. 허용하지 않은 runtime에서는 「건너뜀(허용하지 않은 runtime)」으로 남고 머신 계정으로 돕니다. |
| 넣는 env | `GH_TOKEN`, `GITHUB_TOKEN`, `GIT_AUTHOR_NAME`·`_EMAIL`, `GIT_COMMITTER_NAME`·`_EMAIL`, `LIGHTSOFT_GITHUB_LOGIN`(비밀 아님), `GIT_CONFIG_COUNT`·`GIT_CONFIG_KEY_n`·`GIT_CONFIG_VALUE_n`. 마지막 묶음은 이 실행에서만 github.com credential helper를 비우고(osxkeychain, `gh auth setup-git` 무시) `GH_TOKEN`을 쓰는 helper로 바꾸며, `git@github.com:`·`ssh://git@github.com/` remote를 HTTPS로 돌립니다. 그래서 fetch·push도 시킨 사람 자격으로 나갑니다. backend는 이 키 말고는 받지 않습니다. |
| 실패할 때 | 서비스가 2초 안에 답하지 않거나 오류면 실행은 그대로 진행하고 머신 계정으로 돕니다. 그 뒤 30초 동안은 묻지 않습니다(backend 경고 로그). |
| 기록 | `github.connect`·`github.update`·`github.disconnect`·`github.inject`(성공/건너뜀, 태스크·runtime·에이전트)를 `audit`에 남깁니다. 토큰은 기록·로그·목록에 나오지 않습니다. 토큰을 내주기 전에 기록부터 쓰고, 기록에 실패하면 내주지 않습니다. 본인은 설정 화면의 「최근 기록」에서, owner/admin은 **에이전트 접근 기록** 탭에서 봅니다. |
| 내부 경로 | `/internal/github-identity/resolve`는 `PathPrefix` 밖이라 Tailscale serve와 Cloudflare 터널(둘 다 `/lightsoft-secrets`만 13300으로 보냄)로는 닿지 않습니다. `~/.multica/secrets/internal.token`(0600)이 없으면 꺼져 404를 답합니다. |

**한계**

- `multica repo checkout`은 데몬이 자기 자격으로 공유 캐시에서 받습니다. 그래서 회사 저장소는 checkout만 머신 계정으로 받고 commit·push·PR은 시킨 사람 계정으로 나갑니다. 시킨 사람만 읽을 수 있는 개인 저장소는 `repo checkout`이 실패하므로, 작업 폴더에서 `gh repo clone`·`git clone`으로 받으면 됩니다. checkout까지 바꾸려면 데몬 교체가 필요합니다(2단계 별도 이슈).
- 토큰을 바꾸거나 해제하면 다음 실행부터 적용됩니다. 이미 시작한 실행은 받은 env를 그대로 씁니다.

**운영 반영 (사람이 직접, 또는 승인 후)**

1. `bash lightsoft/secrets/install.sh` — 서비스를 새 코드로 다시 띄우고, 처음이면 `~/.multica/secrets/internal.token`을 만듭니다(값은 출력하지 않음).
2. `~/.multica/server/docker-compose.selfhost.yml`의 backend `environment:`에 두 줄을 추가합니다(목록에 있는 변수만 넘깁니다).
   ```yaml
         LIGHTSOFT_SECRETS_INTERNAL_URL: ${LIGHTSOFT_SECRETS_INTERNAL_URL:-}
         LIGHTSOFT_SECRETS_INTERNAL_TOKEN: ${LIGHTSOFT_SECRETS_INTERNAL_TOKEN:-}
   ```
3. `~/.multica/server/.env`에 `LIGHTSOFT_SECRETS_INTERNAL_URL=http://host.docker.internal:13300`과 `LIGHTSOFT_SECRETS_INTERNAL_TOKEN=<internal.token 값>`을 넣습니다. 값은 화면에 띄우지 말고 파일에서 옮깁니다.
4. backend를 다시 만들거나(`docker compose -f docker-compose.selfhost.yml up -d --no-deps backend`) 다음 05:00 배포를 기다립니다.

두 값이 없으면 기능이 꺼진 상태라, PR을 merge하는 것만으로는 운영 동작이 바뀌지 않습니다. 끄려면 `.env`의 두 값을 비우고 backend를 다시 만듭니다.

## 설치 / 갱신 (Mac Studio)

```bash
bash lightsoft/secrets/install.sh     # 처음이면 마스터 키 생성 → 빌드 → launchd 등록 → CLI 설치 → health 확인
# 처음 한 번: :3444에 경로 추가 (기존 /, /api, /lightsoft-term 등은 그대로)
tailscale serve --bg --https=3444 --set-path=/lightsoft-secrets http://127.0.0.1:13300/lightsoft-secrets
```

- **마스터 키**: `~/.multica/secrets/master.key`(0600, base64 32바이트)입니다. 처음 설치한 뒤 **사람이 직접** `cat ~/.multica/secrets/master.key`로 열어 인쇄하거나 오프라인에 보관하세요. 키를 잃으면 저장된 값을 복구할 수 없습니다. 키 파일 권한이 0600보다 넓으면 서비스가 시작하지 않습니다.
- **백업**: `~/.multica/secrets/secrets.db`(암호문)를 복사해 두면 됩니다. 키는 DB 백업과 따로 보관합니다. 복원할 때는 DB와 키를 같은 자리에 두고 `install.sh`를 다시 실행합니다.
- 다시 설치해도 저장된 값과 기록은 그대로입니다. 키 파일이 이미 있으면 새로 만들지 않습니다.
- 로그: `~/.multica/secrets/logs/service.log`(메서드·경로·상태만 남고 값·토큰은 남지 않음)
- 중지: `launchctl bootout gui/$(id -u)/dev.lightsoft.multica-secrets`
- 노출만 끄기: `tailscale serve --https=3444 --set-path=/lightsoft-secrets off`

설정은 `LIGHTSOFT_SECRETS_*` 환경 변수로 바꿉니다(`config.go`): `_ADDR`, `_API_URL`, `_ALLOWED_ORIGINS`, `_DATA_DIR`, `_DB`, `_KEY_FILE`, `_PUBLIC_URL`, `_INTERNAL_TOKEN_FILE`(기본 `<data dir>/internal.token`), `_GITHUB_API_URL`(기본 `https://api.github.com`).

## 알려진 한계

- Mac Studio의 에이전트는 모두 사용자 zimin의 셸 권한으로 돕니다. 그래서 `docker exec`로 운영 DB(에이전트 custom_env 포함)를 읽거나 `~/.multica/secrets`의 파일을 직접 읽을 수 있습니다. 이 서비스가 막는 것은 정상 경로(화면, API, CLI)로 권한 없는 사람이나 에이전트가 값을 얻는 경우까지입니다. 같은 맥에서 악의적으로 동작하는 프로세스는 막지 못합니다. (LIGH-112에서 합의한 범위)
- 연결 토큰은 운영 DB의 custom_env에 평문으로 저장됩니다. 그래서 그 에이전트의 owner와 워크스페이스 owner/admin은 upstream `agent env`로 토큰을 꺼내 볼 수 있습니다. 이때 upstream 감사 기록이 남습니다.

## 개발

```bash
cd lightsoft/secrets
go vet ./... && go test ./...    # 가짜 Multica API로 권한·암호화·기록·연결·실패 시 차단을 확인
```

GitHub 연결을 끝까지 시험하려면 격리 Postgres에 포크 backend와 이 서비스를 띄우고 `lightsoft/backend/smoke_github_identity.py`를 실행합니다. backend에는 `LIGHTSOFT_SECRETS_INTERNAL_URL`·`_TOKEN`을, 서비스에는 그 backend를 `LIGHTSOFT_SECRETS_API_URL`로 줍니다. 진짜 토큰이 없으면 `LIGHTSOFT_SECRETS_GITHUB_API_URL`을 `GET /user`만 답하는 가짜 서버로 둡니다. 운영 DB·운영 8080에는 붙이지 않습니다.

로컬 웹(`make web-dev`, :13100)에서 시험할 때는 서비스를 임시 폴더와 다른 포트로 띄우고(`LIGHTSOFT_SECRETS_DATA_DIR=$(mktemp -d)`, `LIGHTSOFT_SECRETS_ADDR=127.0.0.1:13301`, 키 파일은 `openssl rand -base64 32`로 만들고 0600), 웹은 `NEXT_PUBLIC_LIGHTSOFT_SECRETS_URL=http://localhost:13301/lightsoft-secrets`로 실행합니다. 기본 허용 Origin에 `http://localhost:13100`이 들어 있습니다.
