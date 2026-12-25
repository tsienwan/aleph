# Aleph

[简体中文](README.zh-CN.md) | [繁體中文](README.zh-TW.md) | [English](README.md) | [日本語](README.ja.md) | **한국어** | [Français](README.fr.md) | [Deutsch](README.de.md)

**영상, 만화, 소설, 파일, AI 에이전트, 서버를 앱 하나로.** 직접 호스팅하는 1인용 앱이며 휴대폰을 우선으로 만들었습니다.

![홈: 이어보기, 구석에 있는 써니](docs/images/en/home.png)

Aleph는 직접 운영하는 서비스로 들어가는 입구입니다. 미디어와 파일은 [Lumibox](https://github.com/tsienwan/lumibox), 호스트 상태는 [Hostower](https://github.com/tsienwan/hostower), 채팅은 Hermes, OpenClaw, Codex 또는 Hostower를 통해 각 호스트의 에이전트에서 가져옵니다. 가지고 있는 것만 연결하면 됩니다. 작은 3D 친구 써니가 보고 읽는 동안 곁에 있어 줍니다.

이름은 히브리 문자의 첫 글자이자, 같은 이름의 단편 소설에 나오는 모든 것이 보이는 한 점에서 따왔습니다.

현재 버전: **v0.13.0** ([CHANGELOG.md](CHANGELOG.md) 참고). 외부 보안 검토는 아직 받지 않았습니다.

**개발 버전에서 업데이트하기 전에 다운로드, 라이브러리 가져오기, 이름 변경 작업을 모두 마쳐 주세요.** 이전 개발 버전에서는 작업에 사용한 Lumibox 연결 정보를 기록하지 않아 업데이트 후 Aleph가 작업을 안전하게 재개할 수 없습니다. 자동으로 파일 이름을 지정하거나 작품 폴더 안의 파일 이름을 한꺼번에 바꾸려면 먼저 Lumibox를 v0.6.0으로 업데이트하는 것이 좋습니다.

## 기능

| 분야 | 할 수 있는 일 |
| --- | --- |
| 영상 | 라이브러리의 영상을 재생합니다. 탐색, 연속 재생, 진행 상황 기록, 외부 자막과 내장 자막, 재생 속도, 화면 속 화면, 오프닝·엔딩 건너뛰기, 취침 타이머를 지원하며, 브라우저가 재생하지 못하는 형식은 ffmpeg로 변환합니다. |
| 만화, 소설, PDF | 연속 스크롤, 한 쪽, 두 쪽 보기, 왼쪽에서 오른쪽 또는 오른쪽에서 왼쪽. 소설은 txt, md, epub을 지원하고 목차, 북마크, 책 속 검색, 소리 내어 읽기, 글자 크기와 배경 설정이 있습니다. |
| 파일 | Lumibox의 파일을 둘러보고, 미리 보고, 올리고, 이름을 바꾸고, 삭제합니다. |
| 검색과 다운로드 | Ctrl+K로 작품, 대화, 호스트, 설정을 바로 엽니다. 내 파일이나 내 Prowlarr, Jackett, Torznab 인덱서를 검색하고, 다운로드는 Lumibox가 맡습니다. Hermes 같은 Agent에게 찾아 달라고 하고, 고른 것을 허용한 폴더에 저장하게 할 수도 있습니다. Android에서는 링크를 Aleph로 공유할 수 있습니다. 다운로드 사이트는 포함되어 있지 않습니다. |
| 작품 정보 | TMDB, Bangumi, Open Library에서 표지, 소개, 출연진, 평점을 찾고, 표지와 표준 정보 파일(`movie.nfo` 등)을 작품 폴더에 저장할 수 있습니다. |
| 라이브러리 정리 | 다운로드 전에 파일 이름과 저장 위치를 확인하고 중단된 전송을 다시 시도할 수 있습니다. 작품 이름을 바꿀 때 각 에피소드와 자막 파일의 이름도 함께 바꿀 수 있습니다. 출연진을 선택하면 라이브러리에 있는 다른 출연작을 볼 수 있습니다. |
| 오프라인 | 작품을 기기에 저장해 두고 연결 없이 엽니다. |
| Agent | Hermes, OpenClaw, Codex와 대화하고 이미지와 파일을 보냅니다. 사용한 도구가 보이고, Agent의 질문에 답하고, 위험한 단계는 직접 승인합니다. Hermes가 만든 이미지, PDF, 슬라이드, 문서, 스프레드시트, 웹페이지를 대화 안에서 바로 엽니다. 게시할 내용은 초안을 확인한 뒤에 보냅니다. 지난 대화를 검색하고 Markdown으로 저장할 수 있습니다. Hostower 채팅 토큰을 입력하면 Hostower에서 에이전트와 나눈 대화도 여기에 나타나고 이어서 말할 수 있습니다. 대화는 Hostower에만 저장됩니다. |
| 호스트 | 서버의 CPU, 메모리, 디스크, 트래픽. 연결이 끊기거나 거의 가득 차면 알려 줍니다. 호스트에서 할 일은 Agent에게 말하면 되고, 승인은 Hostower에서만 합니다. 처음에는 숨겨져 있으며 **설정 → 일반**에서 켭니다. |
| 써니 | 지금 보는 장면이나 쪽에 대해 이야기하고, 알려 준 것을 기억하며, 날씨도 압니다. OpenAI 호환 모델이면 무엇이든 고를 수 있고 하루 비용에 한도가 있습니다. 도구가 없어서 내 것을 건드릴 수 없습니다. |
| 발자취 | 매일 얼마나 보았는지, 무엇을 끝까지 보았는지 내 Aleph에만 남깁니다. 고르기 어려울 때는 하나를 골라 줍니다. |
| 알림 | 처리할 일, 새 회차, 완료된 다운로드, 새 기기 로그인을 종 아이콘과 푸시 알림으로 알려 줍니다. |
| 백업과 계정 | 암호화된 백업을 내보내거나 매일 Lumibox로 보냅니다. 인증 앱을 잃어버리면 복구 코드로 로그인합니다. |
| 화면 | 7개 언어, 밝은 테마와 어두운 테마, 강조 색상 5가지, 휴대폰과 컴퓨터에 설치 가능. |

## 스크린샷

스크린샷의 작품, 호스트, 대화는 모두 가상입니다.

**휴대폰에서**

![휴대폰에서](docs/images/en/phone.png)

| **Agent와 대화하고 한 일을 확인** | **호스트 상태를 한눈에** |
| --- | --- |
| ![Agent와 대화하고 한 일을 확인](docs/images/en/agent.png) | ![호스트 상태를 한눈에](docs/images/en/hosts.png) |

**영상 라이브러리**

![영상 라이브러리](docs/images/en/media.png)

## 빠른 시작

Docker와 Compose v2가 필요합니다.

```sh
git clone https://github.com/tsienwan/aleph.git
cd aleph
docker compose up -d
docker compose logs aleph
```

<http://127.0.0.1:8660>을 열고 로그에 있는 설정 코드를 입력한 뒤, 비밀번호를 정하고 키를 인증 앱에 추가하세요. 그다음 **설정**에서 서비스를 연결합니다.

아무것도 연결하지 않고 둘러보려면 데모 데이터로 실행하세요 (Go 1.26+, Node 24+ 필요):

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph -demo
```

## 다른 기기에서 사용하기

공개 주소를 지정하기 전까지 Aleph는 `127.0.0.1`에서만 열립니다. HTTPS 리버스 프록시 뒤에 두고 `docker-compose.yml`에 주소를 적으세요:

```yaml
    command: ["-public-url", "https://aleph.example.com"]
```

Caddy라면 사이트 설정은 이것이 전부입니다:

```
aleph.example.com {
    reverse_proxy 127.0.0.1:8660
}
```

패스키, 홈 화면 설치, 오프라인 저장, 푸시 알림에는 HTTPS가 필요합니다.

## 시작 옵션

| 옵션 | 의미 |
| --- | --- |
| `-public-url` | 공개 주소. 예: `https://aleph.example.com` |
| `-alt-urls` | Aleph를 열 수 있는 다른 주소. 공백이나 쉼표로 구분하며 최대 10개입니다. 예: 더 빠른 컴퓨터를 거치는 `https://cn.aleph.example.com`. https여야 하고 공개 주소의 하위 도메인이어야 합니다. 패스키는 모든 주소에서 쓸 수 있고, 로그인은 주소마다 따로 합니다. |
| `-remux-cache-gb` | 변환한 영상이 쓸 공간 (기본 20GB, 0이면 변환하지 않음) |
| `-no-hosts` | 호스트 기능을 완전히 끕니다. 스위치, 탭, 설정이 모두 사라지고 Hostower에도 연결할 수 없습니다. 서버를 관리하지 않는 사람에게 Aleph를 따로 설치해 줄 때 씁니다. |
| `-reset-login` | 비밀번호, 인증 앱, 패스키, 알림을 받는 기기를 지우고 처음 설정부터 다시 시작 |
| `ALEPH_KEY` | 환경 변수: 토큰을 암호화하는 암호문. 실제로 사용할 때는 꼭 설정하세요. 그러지 않으면 키가 데이터 디렉터리에 놓입니다. |
| `ALEPH_MANAGED_BY` | 환경 변수: Aleph를 설치하고 업데이트를 맡는 도구(예: `hostower`). 설정하면 Aleph는 새 버전이 있는지만 확인합니다. |

데이터 볼륨 전체를 백업하세요. 설정, 진행 상황, 대화, 써니의 기억이 모두 들어 있습니다.

## 업데이트

Aleph는 6시간마다 GitHub에서 새 버전을 확인합니다. **설정 → 업데이트**에서 설치하거나 자동 업데이트를 켜세요. 모든 버전은 서명을 검증하며, 새 버전이 시작되지 않으면 이전 버전으로 돌아갑니다. Hostower로 설치했다면 Hostower에서 업데이트합니다.

## 보안

- 비밀번호와 인증 코드, 또는 패스키로 로그인합니다. 민감한 설정을 바꿀 때는 그 자리에서 인증 코드를 다시 묻습니다.
- 토큰은 서버에만 AES-256-GCM으로 암호화해 두고 브라우저로 보내지 않습니다. 서비스 주소를 바꾸면 토큰도 다시 입력해야 합니다.
- 파일, 에이전트, 다른 서비스에서 온 내용은 일반 텍스트로 또는 샌드박스 안에서 표시합니다. 제3자 CDN은 쓰지 않습니다.
- 써니는 동의한 뒤에만 보고 있는 내용을 알 수 있고, 뒤에 나올 이야기는 받지 않습니다.

취약점은 비공개로 알려 주세요: [SECURITY.md](SECURITY.md).

## 문서

| 문서 | 내용 |
| --- | --- |
| [docs/guide.md](docs/guide.md) | 기능별 자세한 설명 (중국어) |
| [AGENTS.md](AGENTS.md) | 코드를 고치는 사람과 AI 도우미를 위한 규칙 (중국어) |
| [CHANGELOG.md](CHANGELOG.md) | 릴리스 노트 |

## 개발

백엔드는 표준 라이브러리만 쓰는 Go, 프런트엔드는 React와 TypeScript이며 바이너리에 포함됩니다.

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aleph
go run ./tools/check
```

`cmd/aleph-node`는 다른 컴퓨터의 Codex CLI를 연결하는 작은 노드입니다.

## 크레딧

- 작품 정보와 이미지는 [TMDB](https://www.themoviedb.org/), [Bangumi](https://bgm.tv/), [Open Library](https://openlibrary.org/)에서 가져올 수 있습니다. 이 제품은 TMDB와 TMDB API를 사용하지만 TMDB의 보증, 인증 또는 그 밖의 승인을 받지 않았습니다.
- 날씨 데이터: [Open-Meteo](https://open-meteo.com/) (CC BY 4.0).
- 글꼴: Inter, Noto Sans SC, Geist Mono (SIL Open Font License).
- React, three.js, pdf.js, Lucide, Vite로 만들었습니다.

## 라이선스

[AGPL-3.0](LICENSE)
