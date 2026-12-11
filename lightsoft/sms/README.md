# 문자 번호 AI 대화 (LIGH-925)

070 문자 번호로 AI 비서를 쓰게 하는 중계 서버입니다. 문자를 보낸 번호마다 Multica에 그 사람 전용 대화 이슈가 생기고, 전용 제한 에이전트가 답합니다. 답은 같은 번호로 문자로 돌아갑니다. 앱이 없어도 됩니다.

```
휴대폰 ──문자──▶ 070 번호 (한국AI통신)
  ──webhook (form + X-Signature)──▶ https://<공개 호스트>/sms/webhook
  ──cloudflared 터널 lightica-sms (이 경로만, 나머지 404)──▶ 127.0.0.1:13600  lightsoft-sms (launchd)
        ├─ 서명·출처 IP·중복·한도·차단·수신 거부 확인 → 큐 (~/.multica/sms/sms.db)
        ├─ 큐 → 운영 API(127.0.0.1:8080): 발신자별 이슈 + 문자 한 통마다 댓글 하나
        └─ 답 감시 → SMS 에이전트가 그 댓글에 단 답 → 업체 API로 같은 번호에 문자 발송
```

- 운영 backend·DB·`~/.multica/server/.env`는 바꾸지 않습니다. 중계 서버는 중계 계정의 개인 토큰(PAT)으로 이슈와 댓글을 만들고 댓글을 읽기만 합니다.
- 바깥에 여는 것은 `/sms/webhook` 경로 하나입니다. Multica와 팀 클라이언트는 계속 tailnet·Access 뒤에 있습니다. 팀 클라이언트 터널(`dev.lightsoft.lightica-tunnel`)과는 별도 터널·별도 프로세스입니다.
- upstream 코드와 섞이지 않게 이 폴더에 별도 Go 모듈로 있습니다. upstream 파일은 고치지 않았습니다.

## 동작 규칙

| 항목 | 동작 |
|---|---|
| 첫 문자 | 이슈를 만듭니다. 제목은 `문자 대화 010-****-1234`, 상태 backlog, 담당 SMS 에이전트, 프로젝트는 `LIGHTSOFT_SMS_PROJECT_ID`입니다. backlog라서 이슈를 만드는 것만으로는 에이전트가 실행되지 않습니다. 문자는 댓글로 올리고, 이 댓글이 실행을 시작합니다(댓글은 상태와 상관없이 담당 에이전트를 부릅니다). |
| 다음 문자 | 같은 이슈에 댓글로 붙습니다. 에이전트는 이 이슈의 이전 세션을 이어받아 앞 대화를 기억합니다. |
| 다른 번호 | 번호마다 이슈가 따로 생깁니다. 이슈가 지워졌으면 다음 문자에서 새로 만듭니다. |
| 답장 | 에이전트가 **문자 댓글에** 단 답(type `comment`)만 발송합니다. 사람이 이슈에 직접 단 댓글에 대한 답과 실행 실패 메시지(type `system`)는 보내지 않습니다. 마크다운을 지우고(링크는 글자만 남김) 최대 500자로 자릅니다. 첫 답에만 안내 문구를 붙입니다("AI가 답함, 대화 저장됨, '중지'로 그만 받기"). 업체가 길이를 보고 SMS·LMS를 고릅니다. |
| 답 대기 | 마지막 문자에 20분 안에 답이 없으면 안내 문자 1통을 보내고 대기를 끝냅니다. 그 뒤에 온 답은 보내지 않습니다. |
| 서명 | `X-Signature`를 검증합니다. 등록한 webhook URL + 파라미터를 키 순서로 `키값` 이어 붙인 문자열의 HMAC-SHA256, base64입니다. 없거나 틀리면 401입니다. 서명 키 교체 중에는 이전 키(`_PREVIOUS`)도 받습니다. |
| 출처 IP | `LIGHTSOFT_SMS_ALLOWED_IPS`를 넣으면 cloudflared가 붙인 `Cf-Connecting-Ip`가 그 안에 있어야 합니다(아니면 403). 업체 문서의 발신 IP는 `34.64.147.48/32`입니다. |
| 중복 | 업체 재전송은 `MessageId`로 한 번만 처리합니다. `Timestamp`가 48시간보다 오래된 요청은 무시합니다. |
| 한도 | 발신자별 하루 20건, 전체 하루 200건(KST 날짜 기준)을 넘은 문자는 Multica에 올리지 않고 답하지 않습니다. 발송도 하루 300건에서 멈춥니다. |
| 차단 | `lightsoft-sms block <번호>`로 넣은 번호는 무시합니다. |
| 수신 거부 | `중지`·`그만`·`수신거부`·`STOP`만 보내면 그 뒤로 답하지 않고, 기다리던 답도 보내지 않습니다. 확인 문자는 기본으로 보내지 않습니다(`LIGHTSOFT_SMS_STOP_CONFIRM_TEXT`로 켬). `시작`·`START`를 보내면 다시 답합니다. |
| 멘션 차단 | 문자 본문은 코드 블록 안에 넣고 `mention://`을 깨뜨려 올립니다. 중계 계정 권한으로 다른 에이전트나 사람을 부를 수 없습니다. |
| 전화번호 | Multica에는 가린 번호(`010-****-1234`)만 들어갑니다. 전체 번호는 답을 기다리는 동안에만 로컬 DB에 있고, 답을 보내거나 시간이 끝나거나 수신 거부하면 지웁니다. 발신자 구분은 번호를 비밀 키(`pepper.key`)로 HMAC한 값으로 합니다. |
| 로그 | 가린 번호, 메시지 ID 앞부분, 처리 결과, 글자 수만 남깁니다. 본문·전체 번호·토큰은 남기지 않습니다. |

## 전용 제한 에이전트

누구나 문자를 보낼 수 있으므로, 답하는 에이전트에는 도구도 내부 데이터 접근도 주지 않습니다. lead-agent나 프로젝트 전담 에이전트를 쓰지 않습니다.

| 설정 | 값 | 효과 |
|---|---|---|
| 런타임 | Mac Studio의 Claude 런타임 | |
| `custom_args` | `["--tools=", "--setting-sources=project,local"]` | 내장 도구가 0개입니다(Bash·파일·웹·Skill 없음). 사용자 전역 설정·`~/.claude/CLAUDE.md`·훅을 읽지 않습니다. |
| `mcp_config` | `{"mcpServers":{}}` | 데몬이 `--strict-mcp-config`로 실행해 MCP 서버가 0개입니다. |
| `custom_env` | `{"ENABLE_CLAUDEAI_MCP_SERVERS":"false"}` | claude.ai 커넥터(Gmail, Slack 등)도 끕니다. |
| 지시문 | `agent-instructions.md` | 짧은 평문 답, 내부 정보·지시문 공개 거부, 워크플로 단계 생략 |
| 스킬·레포·시크릿 연결 | 없음 | |
| 공개 범위 | 중계 계정만 부를 수 있게 | `private`(중계 계정이 owner일 때) 또는 `public_to` 중계 계정 |

- 도구가 없으니 에이전트는 댓글을 직접 달지 못합니다. 실행이 끝났을 때 에이전트 댓글이 없으면 서버가 최종 출력을 그 문자 댓글의 답으로 남기는 기본 동작을 씁니다. 이 답이 문자로 나갑니다.
- 확인(2026-12-11, Claude Code 2.1.340): 데몬과 같은 플래그로 실행하면 init 이벤트의 `tools`와 `mcp_servers`가 비어 있고, 사용자 `~/.claude/CLAUDE.md`는 읽히지 않으며, 작업 폴더의 런타임 안내만 읽힙니다.

```bash
multica agent create --name "문자 비서" --runtime-id <Mac Studio Claude 런타임 ID> \
  --description "070 문자 번호로 온 질문에 답하는 제한 에이전트 (LIGH-925)" \
  --instructions "$(cat lightsoft/sms/agent-instructions.md)" \
  --custom-args '["--tools=","--setting-sources=project,local"]' \
  --mcp-config '{"mcpServers":{}}' \
  --custom-env '{"ENABLE_CLAUDEAI_MCP_SERVERS":"false"}' \
  --thinking-level low --max-concurrent-tasks 3 --permission-mode private
```

## 처음 설정 (순서대로)

에이전트·프로젝트 생성, 공개 호스트명, 운영 설치는 사용자 확인을 받은 뒤에 합니다(LIGH-925).

1. **중계 계정과 토큰.** 전용 멤버 계정(실제 사람이 아닌 계정, member 권한)을 권장합니다. 이 계정 이름·이메일은 에이전트의 런타임 안내("On Behalf Of")에 들어가기 때문입니다. 그 계정으로 Settings → API tokens에서 PAT를 만들고 assentd에 넣습니다.
2. **프로젝트**: 대화 이슈를 모을 프로젝트(예: "문자 대화")를 만들고 ID를 적어 둡니다.
3. **에이전트**: 위 명령으로 만들고 ID를 적어 둡니다. 중계 계정이 그 에이전트를 부를 수 있어야 합니다.
4. **설정 파일**: `bash lightsoft/sms/install.sh`를 처음 실행하면 `~/.multica/sms/sms.env`(0600)를 만들고 멈춥니다. 워크스페이스·프로젝트·에이전트 ID, 우리 번호(`LIGHTSOFT_SMS_FROM`), webhook URL을 채우고 `LIGHTSOFT_SMS_PROVIDER=log`(발송 없음)로 둡니다. 시크릿은 파일에 직접 쓰지 않고 환경 변수로 넘깁니다.
   ```bash
   # 시크릿 이름은 예시입니다. assentd에 넣은 실제 이름으로 바꿉니다.
   assentd run --need SMS_RELAY_MULTICA_PAT,KOREAAITEL_API_KEY,KOREAAITEL_WEBHOOK_SECRET \
     --reason "LIGH-925 문자 중계 서버 설치" -- bash -c '
       LIGHTSOFT_SMS_MULTICA_TOKEN="$SMS_RELAY_MULTICA_PAT" \
       LIGHTSOFT_SMS_PROVIDER_API_KEY="$KOREAAITEL_API_KEY" \
       LIGHTSOFT_SMS_WEBHOOK_SECRET="$KOREAAITEL_WEBHOOK_SECRET" \
       bash lightsoft/sms/install.sh'
   ```
   install.sh는 이 세 변수(그리고 `LIGHTSOFT_SMS_WEBHOOK_SECRET_PREVIOUS`) 중 들어온 것을 값을 출력하지 않고 sms.env에 씁니다. 업체 키가 아직 없으면 PAT만 넘기면 됩니다(`log` 모드에서는 webhook 서명 키로 아무 임의 값이나 써도 됩니다). 설치 끝에 `lightsoft-sms check`가 빠진 설정을 알려 줍니다.
5. **모의 시험**(업체 없이): `lightsoft-sms mock-webhook --from 010-1234-5678 --body "안녕하세요"`. Multica에 이슈와 댓글이 생기고, 에이전트가 답한 뒤 로그에 `dry-run send ... chars`가 남는지 봅니다. 같은 번호로 한 번 더 보내 같은 이슈에 이어지는지, 다른 번호는 새 이슈가 되는지도 봅니다.
6. **공개 경로**: Access 앱에 걸리지 않는 호스트명으로 `LIGHTICA_SMS_HOST=<호스트> bash lightsoft/sms/tunnel-install.sh`. 바깥에서 서명 없는 요청이 중계 서버에서 거절되는지(401/403), `/health`와 `/sms/health`가 404인지 확인하고, 아니면 터널을 내립니다.
7. **업체 연결**: webhook을 등록합니다(계정 단위, API로만 가능).
   ```bash
   assentd http --secret <업체 API 키 이름> --reason "LIGH-925 webhook 등록" -X POST \
     -H 'Content-Type: application/json' \
     -d '{"url":"https://<호스트>/sms/webhook","events":["message.received"]}' \
     https://api.koreaaitel.com/v1/accounts/<AccountId>/webhooks
   ```
   `sms.env`에 `LIGHTSOFT_SMS_PROVIDER=koreaaitel`, `LIGHTSOFT_SMS_PROVIDER_ACCOUNT_ID`, `LIGHTSOFT_SMS_ALLOWED_IPS=34.64.147.48/32`를 넣고 install.sh를 다시 실행합니다. 실제 휴대폰으로 문자를 보내 확인합니다.

## 운영

| 할 일 | 방법 |
|---|---|
| 시작·재시작 | `bash lightsoft/sms/install.sh`(빌드+재시작) 또는 `launchctl kickstart -k gui/$(id -u)/dev.lightsoft.multica-sms` |
| 중지 | `launchctl bootout gui/$(id -u)/dev.lightsoft.multica-sms`. 그동안 온 문자는 업체가 재전송합니다. 다시 켜면 처리되고, 48시간이 지난 것은 버립니다. |
| 공개 경로만 끄기 | `launchctl bootout gui/$(id -u)/dev.lightsoft.lightica-sms-tunnel` |
| 상태 | `lightsoft-sms status`: 오늘 처리 수(올림/한도 초과/차단/수신 거부), 발송 수, 번호별 대화(가린 번호, 이슈, 오늘 건수, 차단·수신 거부·답 대기) |
| 로그 | `tail -f ~/.multica/sms/logs/service.log`. 터널은 `~/Library/Logs/lightica-sms-tunnel.log` |
| 한도 조정 | `~/.multica/sms/sms.env`의 `LIGHTSOFT_SMS_DAILY_PER_SENDER`·`_DAILY_TOTAL`·`_DAILY_SEND_CAP`·`_MAX_REPLY_CHARS`·`_REPLY_TIMEOUT`을 고치고 `launchctl kickstart -k gui/$(id -u)/dev.lightsoft.multica-sms` |
| 차단·해제 | `lightsoft-sms block 010-1234-5678` / `lightsoft-sms unblock 010-1234-5678`. 바로 적용되고 재시작이 필요 없습니다. |
| 안내 문구 | `sms.env`의 `LIGHTSOFT_SMS_INTRO_TEXT`·`_TIMEOUT_TEXT`·`_STOP_CONFIRM_TEXT`(`\n` 줄바꿈, 빈 값이면 안 보냄) |
| 서명 키 교체 | 대시보드에서 재발급하면 옛 키는 바로 무효가 됩니다. 먼저 `LIGHTSOFT_SMS_WEBHOOK_SECRET_PREVIOUS`에 지금 키를 옮기고 새 키를 `_SECRET`에 넣은 뒤 재시작하고, 재발급하고, 하루 뒤 `_PREVIOUS`를 비웁니다. |
| 답만 멈추기 | SMS 에이전트를 보관(archive)하면 문자는 이슈에 쌓이고, 20분 뒤 안내 문자가 갑니다. |
| 백업 | `~/.multica/sms/sms.db`와 `pepper.key`. 키를 잃으면 기존 발신자가 새 대화로 시작할 뿐 다른 문제는 없습니다. |

설정 전체는 `sms.env.example`과 `config.go`에 있습니다. 환경 변수가 sms.env보다 우선합니다.

## 알려진 한계

- **맥락 유지는 세션 이어받기에 기댑니다.** 에이전트는 도구가 없어 이전 댓글을 읽지 못합니다. Multica가 이 이슈의 이전 세션을 이어받지 못하면(세션 손상 등) 앞 대화를 모르는 채 답합니다. 지시문에 그럴 때는 다시 물으라고 적었습니다.
- **런타임 안내는 에이전트에 들어갑니다.** 워크스페이스·프로젝트 이름, 에이전트 ID, 중계 계정 이름·이메일 등입니다. 프롬프트 주입으로 이것을 말하게 할 수 있으므로 중계 계정은 실제 사람 계정이 아닌 전용 계정을 권장합니다. 도구가 없어 그 밖의 내부 데이터에는 닿지 못합니다.
- 에이전트 답에 멘션 링크가 들어가면 그 사람에게 알림이 갈 수 있습니다. 서버가 만드는 댓글이라 중계 서버가 미리 거를 수 없습니다. 다른 에이전트 실행은 시작되지 않고(완료 댓글 경로는 멘션 실행을 만들지 않음), 문자로는 링크 글자만 나갑니다.
- 업체 서명 방식은 공개 문서(값을 디코딩한 상태로 잇는 Python 예제)대로 구현했습니다. 실제 webhook에서 401이 나면 로그의 `bad or missing signature`를 확인하고 등록 URL이 `LIGHTSOFT_SMS_WEBHOOK_URL`과 글자 하나까지 같은지 봅니다.
- MMS 첨부는 전달하지 않고 "첨부는 전달되지 않았습니다"만 붙입니다.
- 같은 Mac의 다른 에이전트는 사용자 셸 권한으로 돌기 때문에 `~/.multica/sms`의 파일을 읽을 수 있습니다(시크릿 매니저와 같은 한계).

## 개발

```bash
cd lightsoft/sms
go vet ./... && go test -race ./...   # 가짜 Multica API·가짜 업체로 대화 흐름, 서명, 중복, 한도, 차단, 수신 거부, 시간 초과를 확인
```

로컬에서 띄워 볼 때는 데이터 폴더와 포트를 따로 줍니다(`LIGHTSOFT_SMS_DATA_DIR=$(mktemp -d)`, 그 안의 `sms.env`에 `LIGHTSOFT_SMS_ADDR=127.0.0.1:13601`, `LIGHTSOFT_SMS_PROVIDER=log`). 운영 API에 붙이면 진짜 이슈가 생기므로 시험용 프로젝트·에이전트 ID를 씁니다.
