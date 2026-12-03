# 에이전트 PR을 GitHub App으로 (LIGH-576)

Mac Studio에서 도는 Multica 에이전트는 git push와 `gh pr create`를 할 때 머신 소유자의 GitHub 계정 대신 팀 GitHub App 계정을 씁니다. 그래서 PR과 커밋 작성자가 `<앱>[bot]`으로 나오고, 사람은 에이전트 PR을 직접 승인할 수 있습니다.

```
에이전트 실행 (MULTICA_AGENT_ID 있음, 작업 폴더 ~/multica_workspaces_*/)
  ├─ git fetch/push ─▶ credential helper: lightsoft-gh-app git-credential
  │                     └─ 허용 owner(lightsoft-dev) 저장소면 App installation 토큰, 아니면 다음 helper(gh 로그인)
  ├─ git commit      ─▶ user.name/email = <앱>[bot] (같은 범위에서만)
  └─ gh ...          ─▶ ~/.local/bin/gh 래퍼 → 허용 owner 대상이면 GH_TOKEN=<App 토큰>으로 진짜 gh 실행
```

## 적용 범위

| 상황 | 쓰는 계정 |
|---|---|
| 에이전트 작업 폴더(`~/multica_workspaces_*/`, 데몬 repo 캐시 포함) 안이고, remote가 허용 owner의 저장소 | **App** (커밋 작성자도 bot) |
| 같은 작업 폴더라도 다른 owner의 저장소 | 머신 계정 그대로 |
| 사람이 직접 쓰는 clone(작업 폴더 밖) | 머신 계정 그대로 |
| gh: `MULTICA_AGENT_ID`가 없는 셸(사람) | 머신 계정 그대로 |
| gh: 실행 env에 `GH_TOKEN`·`GITHUB_TOKEN`이 이미 있음(에이전트 custom_env) | 그 토큰(에이전트 설정 우선) |
| gh: `auth`·`config`·`extension`·`alias` 같은 로컬 관리 명령 | 머신 계정 그대로 |
| App 토큰 발급 실패(네트워크, 키 오류) | 머신 계정으로 진행하고 stderr에 `lightsoft-gh-app:` 경고 |

- installation 토큰은 1시간짜리입니다. 만료 10분 전까지 `~/.multica/gh-app/cache/`(0700)에 캐시해 여러 git·gh 호출이 같이 쓰고, 그 뒤에는 새로 받습니다. git이 토큰을 거부하면(`erase`) 캐시를 지우고 다음 요청에서 새로 받습니다.
- SSH remote(`git@github.com:<owner>/...`)는 credential helper를 거치지 않으므로, 같은 범위에서 HTTPS로 바꿔 씁니다(`url.insteadOf`).
- 토큰은 git에 credential 프로토콜로만 넘기고 출력·기록하지 않습니다. `~/.multica/gh-app/logs/use.log`에는 시각, `git` 또는 gh 하위 명령, owner, 에이전트 이름만 남습니다.
- 개인 키는 `~/.multica/gh-app/private-key.pem`(0600)입니다. 그룹·다른 사용자가 읽을 수 있으면 동작하지 않습니다. 이 맥의 같은 OS 사용자(에이전트 포함)는 읽을 수 있다는 점은 지금의 gh 로그인 토큰과 같습니다. 대신 권한은 App에 준 범위로 줄어듭니다.

## 설치

App 준비(조직 admin):
1. 조직 설정 → Developer settings → GitHub Apps에서 앱을 만듭니다. Webhook은 끕니다.
2. 권한: Contents·Pull requests·Issues·Workflows **Read and write**, Checks·Actions·Metadata **Read**.
3. 앱을 조직에 설치합니다(**All repositories** 또는 필요한 저장소).
4. **Generate a private key**로 `.pem`을 받습니다.

Mac Studio에서 레포 루트로:

```bash
GH_APP_ID=<App ID> GH_APP_KEY=~/Downloads/<앱>.<날짜>.private-key.pem bash lightsoft/ghapp/install.sh
```

- 받은 `.pem`은 `~/.multica/gh-app/private-key.pem`으로 **옮깁니다**(원본 삭제).
- 먼저 `lightsoft-gh-app check`로 키·설치·토큰 발급을 확인하고, 통과해야 git·gh 설정을 바꿉니다.
- 바꾸는 것: `~/.gitconfig`에 `includeIf "gitdir:~/multica_workspaces_*/"` 한 줄, `~/.local/bin/gh` 래퍼. 데몬이나 운영 stack은 건드리지 않고 재시작도 필요 없습니다. push·fetch·gh는 다음 호출부터 앱 계정입니다.
- 커밋 작성자는 데몬이 `repo checkout` 때 worktree에 고정합니다(`multica-identity.config`, 전역 설정을 조건부 include까지 읽어 씀). 그래서 설치 전에 만든 작업 폴더는 다음 `repo checkout`까지 이전 작성자로 커밋합니다. 설치 뒤 새로 checkout한 폴더는 바로 bot입니다.
- 다른 owner를 추가하려면 `GH_APP_OWNERS=lightsoft-dev,<owner>`로 다시 실행합니다. 그 owner에도 앱이 설치돼 있어야 합니다. 비공개 앱은 앱을 만든 계정에만 설치됩니다.
- 상태 확인: `~/.multica/gh-app/bin/lightsoft-gh-app check`

되돌리기: `bash lightsoft/ghapp/uninstall.sh`. 키와 설정은 `~/.multica/gh-app`에 남기므로, 완전히 지우려면 그 폴더를 지웁니다.

## 한계

- 이 맥의 실행만 바뀝니다. 다른 사람 노트북의 runtime은 각자 계정을 씁니다.
- App 토큰으로는 개인 계정에 저장소를 만들거나 fork PR을 올리거나 `gh api user`를 부를 수 없습니다.
- push한 커밋에는 Verified 표시가 없습니다(서명 요구 규칙이 있는 브랜치에는 push할 수 없음).
- `~/.gitconfig`에 `[user]` 섹션이 없던 상태에서 설치 뒤에 `git config --global user.name`을 처음 실행하면, 새 섹션이 include 뒤에 생겨서 작업 폴더의 커밋 작성자가 다시 사람 이름이 됩니다. 이때는 설치를 한 번 더 실행합니다.

## 테스트

```bash
cd lightsoft/ghapp && go test ./...
```

가짜 GitHub API(JWT 서명 검증 포함)로 토큰 캐시·만료 갱신·owner 범위·credential 프로토콜을 확인하고, 임시 HOME에 실제 `install.sh`를 돌려 git(작업 폴더 안·밖, 다른 owner)과 gh 래퍼(에이전트·사람·`auth`)가 어느 계정을 쓰는지, `uninstall.sh`가 되돌리는지 확인합니다.
