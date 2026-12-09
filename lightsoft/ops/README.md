# 운영 Multica 일일 자동 업데이트

`daily-update.sh`는 Mac Studio에서 launchd로 매일 05:00에 실행됩니다. Mac이 잠들어 있었다면 깨어날 때 실행됩니다.

| 순서 | 대상 | 동작 |
|---|---|---|
| 1 | 포크 `main`·릴리스 태그 | upstream `main`으로 fast-forward합니다. 갈라졌으면 실패로 보고합니다. 이어서 포크에 없는 upstream 릴리스 태그(`v*`)를 push합니다. 포크에 이미 있는 태그는 옮기지 않습니다. |
| 2 | 운영 Multica (`~/.multica/server`) + `lightsoft/dev` | upstream 최신 **릴리스**가 현재 `MULTICA_IMAGE_TAG`보다 새것이고 ghcr 이미지(포크 backend면 web만)가 올라와 있으면 그 릴리스로 올립니다. 순서는 아래와 같습니다. |
| 3 | 팀 클라이언트 | `lightsoft/dev` HEAD가 마지막 빌드와 다르거나 컨테이너가 멈춰 있으면 `docker compose -f lightsoft/docker-compose.team-web.yml up -d --build`를 실행합니다. |
| 4 | Lightica (데스크톱) | 피드에 게시된 빌드 이후 `lightsoft/dev`(push된 커밋)에서 앱에 들어가는 경로(`apps/desktop`, `packages`, `server`, 의존성 파일)가 바뀌었으면 `lightsoft/desktop/release.sh`로 빌드·공증·게시합니다. 15~30분 걸립니다. 설치된 앱은 1시간 안에 업데이트 알림을 띄웁니다. 실패하면 피드는 그대로입니다. 끄기: `config.env`에 `DESKTOP_RELEASE=0`. 자세한 내용은 `lightsoft/desktop/README.md` "자동 게시"에 있습니다. |
| 5 | CLI | CLI는 Lightica에 번들돼 배포되므로, 4단계 게시가 곧 CLI 배포입니다. 이 단계는 게시된 Lightica를 Mac Studio에 설치하고 `/usr/local/bin/multica`를 바꾼 뒤, 새 CLI가 실제 데몬까지 갔는지 확인합니다. 아래 [CLI](#cli)에 기준이 있습니다. |
| 6 | 리포트 | 변경이 있으면 리포트 이슈(LIGH-101)에 코멘트를 남깁니다. 실패하면 전담 에이전트에게 새 이슈를 할당합니다. 서버가 죽어 있으면 macOS 알림을 띄웁니다. 5단계의 안내(ℹ️)는 리포트를 남길 때 함께 적습니다. |

2단계는 운영 backend가 무엇이냐에 따라 다릅니다. `~/.multica/server/.env`의 `MULTICA_BACKEND_IMAGE`가 `localhost/lightsoft/multica-backend`면 포크 backend, 아니면 upstream backend입니다(`lightsoft/README.md` "포크 backend"). 운영 웹(:3443)은 어느 쪽이든 upstream 이미지입니다.

| 단계 | 포크 backend | upstream backend |
|---|---|---|
| a. merge | 릴리스를 `lightsoft/dev`에 `--no-ff` merge합니다. 아직 push하지 않습니다. **충돌하면 abort하고, 운영은 그대로 둔 채 실패로 보고합니다.** | 같습니다. 충돌하면 실패로 보고하지만 업그레이드는 계속합니다. |
| b. 빌드 | merge한 HEAD로 `lightsoft/backend/build.sh`를 실행합니다. 새 릴리스가 없어도 `server/`·`Dockerfile`·`docker/`가 실행 중인 커밋과 다르면 다시 빌드합니다. **빌드가 실패하면 운영은 그대로 둡니다.** | 없음 |
| c. 백업 | `pg_dump` 백업과 검증, `.env` 백업 | 같음 |
| d. 전환 | 태그를 고정하고 web만 pull한 뒤 backend·web을 다시 만듭니다. `/health`의 commit이 빌드한 HEAD인지 확인합니다. | backend·web을 pull한 뒤 다시 만들고, `/health` commit이 릴리스 커밋인지 확인합니다. |
| e. push | 운영이 healthy해지면 merge를 push합니다. | 같음 |
| 실패 시 | 이미지를 이전 태그로 되돌립니다(같은 릴리스 재빌드면 운영 태그를 이전 이미지로 다시 붙임). DB는 자동 복구하지 않습니다. merge는 push하지 않습니다. 그 트리는 다음 날 다시 배포하지 않습니다. | 이미지를 이전 태그로 되돌립니다. DB는 자동 복구하지 않습니다. |

성공하면 현재·직전 버전 이미지(포크는 최근 빌드 5개 포함)만 남깁니다.

운영과 팀 클라이언트는 같은 릴리스를 기준으로 합니다. merge는 운영이 그 릴리스로 올라간 뒤에 push하므로, 팀 클라이언트가 운영 API보다 앞서 404가 나는 일이 없습니다. upstream `main`의 미출시 기능은 다음 릴리스와 함께 들어옵니다.

`lightsoft/dev`가 merge하는 대상은 포크 `main`이 아니라 릴리스 태그입니다. 포크 `main`은 upstream에 무엇이 들어오는지 보는 참고용 미러입니다. 릴리스 태그를 포크에도 올려 두므로, 포크만 clone한 체크아웃에서도 upstream remote 없이 `git merge vX.Y.Z`로 수동 merge할 수 있습니다.

주의: upstream의 `.github/workflows/release.yml`은 `v*.*.*` 태그 push로 실행되고, 일부 job(Docker 이미지 빌드·ghcr push)은 저장소 소유자를 가리지 않습니다. 지금 포크는 GitHub Actions가 한 번도 실행되지 않은 상태(포크 워크플로 미활성)라 태그를 push해도 아무것도 돌지 않습니다. 포크에서 Actions를 켜게 되면 먼저 `gh workflow disable release.yml --repo lightsoft-dev/multica`로 Release 워크플로를 꺼 두세요.

## 릴리스 merge 충돌

05:00 작업이 "`lightsoft/dev` 에 vX.Y.Z merge 중 충돌"로 실패하면, 전담 에이전트는 사용자 확인을 기다리지 않고 아래 순서로 진행합니다(LIGH-624에서 정함).

1. 레포 체크아웃에서 `git merge --no-ff vX.Y.Z`로 충돌을 해결하고 PR을 엽니다(base `lightsoft/dev`, 제목 `chore(lightsoft): sync with upstream vX.Y.Z (LIGH-…)`). 포크 동작(Lightica 이름, `lightica://` 스킴, 포크 전용 화면)은 지키고 나머지는 upstream 변경을 받습니다.
2. 검증합니다. `pnpm typecheck`·`pnpm lint`·`pnpm test`, `go build ./...`·`go vet ./...`, 격리 Postgres(127.0.0.1:5434, 일회용 컨테이너)에 마이그레이션을 올린 뒤 handler·service Go 테스트. 새 릴리스의 `Dockerfile`·`docker-compose.selfhost.yml`·`.env.example`·마이그레이션이 운영 `.env`와 맞는지도 봅니다.
3. 심각한 문제가 없으면 바로 **"Create a merge commit"**으로 머지합니다. squash·rebase로 머지하면 릴리스 태그가 조상으로 남지 않아 다음 날 같은 충돌이 납니다.
4. 다음 05:00을 기다리지 않고 `bash ~/.multica/ops/daily-update.sh`를 직접 실행합니다. merge를 건너뛰고 포크 backend 빌드 → DB 백업 → 운영 전환 → 팀 클라이언트·Lightica 재빌드까지 진행합니다(30분 안팎). 결과는 그날 로그와 LIGH-101 코멘트에 남습니다.
5. **CLI 업데이트·배포까지 확인합니다.** 운영만 올라가고 데몬이 옛 CLI로 남으면 업데이트가 끝난 것이 아닙니다. 로그의 `CLI:`·`NOTICE:` 줄을 보고 아래를 확인한 뒤 이슈에 보고합니다.
   - Lightica 게시: 피드 최신 버전(`releases.json`)이 이번 빌드이고, 번들 CLI `multica --version`이 같은 버전입니다(`release.sh`의 verify 단계).
   - Mac Studio Lightica와 그 데몬: 스크립트가 앱을 게시 버전으로 설치합니다. 에이전트 태스크 안에서 실행하면 그 태스크가 진행 중이라 데몬은 옛 CLI로 남고, 태스크가 모두 끝난 뒤 앱이 새 CLI로 다시 띄웁니다. 설치가 실패했거나 미뤄졌으면 로그의 이유를 보고합니다.
   - `/usr/local/bin/multica`: 게시 버전입니다. [CLI](#cli)의 링크가 돼 있으면 스크립트가 바꿉니다. 아니면 그 절의 명령을 사용자에게 안내합니다.
   - 팀 데몬: `운영 vX.Y.Z보다 낮은 CLI로 도는 데몬` 안내가 있으면 보고에 기기 목록을 적습니다.

심각한 문제는 다음과 같습니다. 이때는 PR만 열고 이슈에 보고한 뒤 사용자 확인을 기다립니다.

- 운영에 새로 필요한 설정이 있음: 필수 env 추가, 운영 compose 파일(`~/.multica/server/docker-compose.selfhost.yml`) 수정 필요
- 데이터를 지우거나 되돌리기 어려운 마이그레이션
- 포크 기능을 upstream 방식으로 바꿔야 해결되는 충돌
- 검증 실패

## CLI

팀이 쓰는 `multica` CLI는 Lightica 앱에 번들돼 있습니다. 4단계에서 Lightica를 게시하면 CLI도 같은 버전(`X.Y.Z-YYYYMMDD`, 운영 backend와 같은 커밋)으로 배포됩니다. 데몬은 자기가 실행된 바이너리가 바뀌어야 새 CLI로 돕니다. 그래서 5단계는 게시된 CLI가 실제로 어디까지 갔는지 봅니다.

| 대상 | 확인 | 뒤처졌을 때 |
|---|---|---|
| Mac Studio Lightica(`LIGHTICA_APP`)와 그 데몬(`lightica-*` 프로필) | 앱 버전, `daemon status`의 `cli_version`이 피드 최신 버전과 같은지 | 스크립트가 게시된 빌드를 설치합니다([Mac Studio Lightica 자동 설치](#mac-studio-lightica-자동-설치)). 앱만 새 버전이고 데몬이 옛 버전이면, 앱이 진행 중 태스크가 모두 끝난 뒤 데몬을 새 CLI로 다시 띄웁니다. 계속 그대로면 설정 → 데몬에서 다시 시작합니다. |
| `/usr/local/bin/multica`(`STANDALONE_CLI`) | `--version`이 피드 최신 버전과 같은지 | `~/.multica/bin/multica`(`CLI_HOME`)로 가는 링크면 스크립트가 게시된 빌드의 번들 CLI로 바꿉니다. 이 CLI로 뜬 데몬은 쉬는 동안 10분 안에 새 바이너리로 다시 뜹니다(auto-reload). 링크가 아니면 운영 릴리스보다 낮을 때만 보고합니다. |
| 워크스페이스의 온라인 데몬 전체 | `multica runtime list`의 `cli_version` | 운영 릴리스(`X.Y.Z`)보다 낮은 기기를 리포트에 안내(ℹ️)로 적습니다. 실패로 보지는 않습니다. |

### Mac Studio Lightica 자동 설치

Mac Studio의 Lightica가 피드 최신 버전이 아니면 스크립트가 **지금 업데이트**를 누른 것처럼 설치합니다.

1. 피드의 zip을 `/Applications` 안 임시 폴더에 풀고 검증합니다. `releases.json`의 sha256, 앱·번들 CLI 버전, `codesign --verify`, 그리고 설치된 앱과 같은 Developer ID 팀 서명인지 봅니다. 하나라도 어긋나면 설치하지 않고 실패로 보고합니다.
2. 실행 중인 Lightica를 종료합니다(SIGTERM, 60초 대기). 앱이 이미 받아 둔 업데이트가 있으면 앱이 종료하면서 스스로 설치하므로, 그 설치가 끝나기를 기다립니다.
3. 아직 옛 버전이면 앱을 바꿉니다. 직전 앱은 `~/.multica/ops/state/lightica-previous/`에 하나만 남깁니다.
4. Lightica를 다시 엽니다. 앱이 꺼져 있었어도 엽니다.

데몬은 스크립트가 멈추지 않습니다. 데몬은 실행 중이던 CLI로 계속 돌고, 새 앱이 진행 중 태스크가 모두 끝난 뒤 번들 CLI로 다시 띄웁니다. 쉬고 있던 데몬은 2분 안에 새 CLI로 올라온 것까지 확인합니다.

- 설정 → 데몬의 "앱 종료 시 자동 중지"가 켜져 있고 진행 중 태스크가 있으면 설치를 미룹니다. 이 설정에서는 앱 종료가 데몬을 멈추기 때문입니다.
- 앱이 60초 안에 종료되지 않으면(확인 창이 떠 있는 경우 등) 앱을 바꾸지 않고 실패로 보고합니다.
- 직전 버전으로 되돌리기: Lightica를 종료하고 `~/.multica/ops/state/lightica-previous/Lightica.app`을 `/Applications`로 옮깁니다. 다음 실행이 다시 올리지 않게 하려면 아래 설정으로 끕니다.
- 끄기: `config.env`에 `LIGHTICA_SELF_UPDATE=0`. 그러면 예전처럼 사람이 **지금 업데이트**를 누릅니다.
- 팀원 기기의 Lightica는 이 스크립트가 바꾸지 못합니다. 각자 앱의 **지금 업데이트**로 설치합니다.

Mac Studio 항목이 게시 뒤 `CLI_GRACE_HOURS`(기본 12시간)가 지나도 그대로면 실패로 보고합니다. 그 전에는 안내만 합니다. 다음 날 05:00 실행이 이 기준으로 다시 확인합니다. Mac Studio Lightica 데몬이 멈춰 있으면 바로 실패입니다.

번들 CLI는 upstream 같은 릴리스와 코드가 같고 버전 문자열만 다릅니다(`lightsoft/desktop/README.md`). `/usr/local/bin/multica`는 root 소유라 스크립트가 직접 바꾸지 못합니다. 한 번만 아래처럼 링크로 바꿔 두면 이후 매일 갱신됩니다.

```bash
mkdir -p ~/.multica/bin
cp /Applications/Lightica.app/Contents/Resources/app.asar.unpacked/resources/bin/multica ~/.multica/bin/multica
sudo ln -sf ~/.multica/bin/multica /usr/local/bin/multica
multica --version   # Lightica 번들 CLI와 같은 버전
```

`ln -sf`는 파일을 새로 만드므로 그 CLI로 돌던 데몬은 끊기지 않고, 쉬는 때 새 CLI로 다시 뜹니다. 되돌리려면 upstream 설치 스크립트로 다시 설치합니다.

## 파일 위치 (Mac Studio)

| 경로 | 내용 |
|---|---|
| `~/.multica/ops/daily-update.sh` | 실행본 (이 파일의 사본) |
| `~/.multica/ops/config.env` | `REPORT_ISSUE`, `FAILURE_PROJECT`, `FAILURE_ASSIGNEE_ID`, CLI 단계의 `LIGHTICA_APP`·`LIGHTICA_PROFILE`·`LIGHTICA_SELF_UPDATE`·`STANDALONE_CLI`·`CLI_HOME`·`CLI_GRACE_HOURS` 등 |
| `~/.multica/bin/multica` | `/usr/local/bin/multica` 링크가 가리키는 CLI. 5단계가 게시 버전으로 바꿉니다. |
| `~/.multica/ops/multica-custom/` | 이 작업 전용 clone. 사람이 작업하는 폴더와 분리돼 있습니다. |
| `~/.multica/ops/logs/daily-update-YYYYMMDD.log` | 실행 로그 |
| `~/.multica/ops/state/team-web.built` | 마지막으로 빌드한 `lightsoft/dev` 커밋 |
| `~/.multica/ops/state/lightica-previous/` | 자동 설치가 바꾸기 직전의 Mac Studio Lightica (하나만 보관) |
| `~/.multica/lightica/feed/releases.json` | Lightica 게시 기록. 맨 앞 기록의 `commit`이 4단계의 기준입니다. |
| `~/.multica/ops/state/fork-backend.failed` | 헬스 확인에 실패해 롤백된 포크 backend 트리. 같은 트리는 다시 배포하지 않습니다. 지우면 다음 실행에서 다시 시도합니다. |
| `localhost/lightsoft/multica-backend:*` (docker 이미지) | 포크 backend 빌드. `vX.Y.Z` = 운영이 쓰는 태그, `X.Y.Z-YYYYMMDD[.N]` = 빌드별 |
| `~/.multica/backups/multica-<버전>-<시각>.dump` | 업그레이드 직전 DB 백업 (최근 14개 보관) |
| `~/Library/LaunchAgents/dev.lightsoft.multica-daily-update.plist` | launchd 등록 |

## 설치 / 갱신

```bash
cp lightsoft/ops/daily-update.sh ~/.multica/ops/daily-update.sh && chmod +x ~/.multica/ops/daily-update.sh
sed "s|__HOME__|$HOME|g" lightsoft/ops/dev.lightsoft.multica-daily-update.plist \
  > ~/Library/LaunchAgents/dev.lightsoft.multica-daily-update.plist
launchctl bootout gui/$(id -u)/dev.lightsoft.multica-daily-update 2>/dev/null
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/dev.lightsoft.multica-daily-update.plist
```

- 지금 바로 한 번 실행: `launchctl kickstart gui/$(id -u)/dev.lightsoft.multica-daily-update`
- 실제로 바꾸지 않고 확인만: `DRY_RUN=1 bash ~/.multica/ops/daily-update.sh; tail -30 ~/.multica/ops/logs/daily-update-$(date +%Y%m%d).log`
- 중지: `launchctl bootout gui/$(id -u)/dev.lightsoft.multica-daily-update`

스크립트가 `lightsoft/backend/build.sh`를 ops checkout에서 실행하므로, 설치본을 갱신하기 전에 그 스크립트가 들어 있는 `lightsoft/dev`가 push돼 있어야 합니다.

## 수동 롤백

릴리스 버전을 되돌릴 때입니다. 포크 backend를 직전 빌드나 upstream 이미지로 되돌리는 방법은 `lightsoft/README.md` "포크 backend"에 있습니다.

```bash
cd ~/.multica/server
sed -i '' 's|^MULTICA_IMAGE_TAG=.*|MULTICA_IMAGE_TAG=<이전 버전>|' .env
# 포크 backend면 localhost/lightsoft/multica-backend:<이전 버전> 이미지가 남아 있어야 합니다 (docker images로 확인)
docker compose -f docker-compose.selfhost.yml up -d --no-deps backend frontend
# 스키마까지 되돌려야 하면 (운영 데이터 덮어씀 — 신중히):
# docker exec -i multica-postgres-1 sh -c 'pg_restore -U "$POSTGRES_USER" -d "$POSTGRES_DB" --clean --if-exists' < ~/.multica/backups/<dump>
```
