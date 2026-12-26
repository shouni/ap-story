# 🎨 AP Story

[![CI](https://github.com/shouni/ap-story/actions/workflows/ci.yml/badge.svg)](https://github.com/shouni/ap-story/actions/workflows/ci.yml)
[![Status](https://img.shields.io/badge/Status-Active-brightgreen)](#)
[![Language](https://img.shields.io/badge/Language-Go-blue)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-Cloud%20Run-blue?logo=google-cloud)](https://cloud.google.com/run)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

[English](README.md) | 日本語

## 🚀 概要 (About) - 台本を確認してから、コマとページに絵を入れる

**AP Story** は、原稿から漫画を生成する Cloud Run + Cloud Tasks 上のサービスです。

原稿（URL またはテキスト）を読み込み、[go-comic-kit](https://github.com/shouni/go-comic-kit) の
操作で「章立て → ネーム（台本）→ コマ画像 → ページ画像」を非同期ジョブとして生成します。
成果物と状態ドキュメント（`comic_state.json`）は GCS に置きます。ジョブの進行状況
（`queued` / `running` / `succeeded` / `failed`）はジョブごとに 1 つの Firestore ドキュメント（コレクション `ap-story`）で、
作品一覧に出す項目も同じドキュメントに載せているので、一覧は Firestore のクエリ 1 本です。

* **台本と画像は別の工程です。** Web フォームは章立てとネームまでを作り、画像の生成は作品詳細で
  コマ数を見てから始めます。
* **途中から再開できます。** state は工程の切れ目ごとに保存され、`render_comic` は未生成の
  コマ・ページだけを埋めます。
* **コマ・ページを個別に直せます。** 描き直しと編集指示（「表情を笑顔に」）を
  ジョブとして投入します。
* **台本のセリフは画面と API から直せます。** 直したセリフは、対象ページを合成し直すと絵に載ります。
* **人と機械が同じ URL を使います。** ブラウザは Google OAuth のセッション、AI エージェントは
  サービスアカウントの OIDC（M2M）で、同じルートを `Accept` と本文の形で使い分けます。
  同じ API を MCP ゲートウェイ経由でも呼び出せます。

1つのイメージを `SERVER_ROLE` で **Web 面（公開）と Worker 面（非公開）の2サービス**として
デプロイします（`cloudbuild.yaml`）。

---

## 📦 使い方

### 1. 環境設定

`ValidateEssentialConfig` はロールごとに必要なものだけを検証します。

**どのロールでも必須**

| 変数名 | 説明 |
| --- | --- |
| `SERVER_ROLE` | `web` / `worker` / `both`（`both` はローカル開発用）。**未設定・未知の値は起動時エラー**です。担当する面だけを組み立て、ルートもその面のものだけを登録します。 |
| `GCP_PROJECT_ID` | GCP Project ID。Gemini は Vertex AI 経由で呼びます。ローカル実行では ADC が必要です。 |
| `GCP_LOCATION_ID` | Cloud Tasks キューのリージョン（例: `asia-northeast1`）。既定値は無く、未設定なら起動時にエラーになります。 |
| `STORY_BUCKET` | 成果物と state を置く GCS バケット**名**（`gs://` は付けません。付いていれば外します）。 |
| `FIRESTORE_DATABASE` | ジョブの進行状況を置く Firestore の**データベース**（既定 `job-status`。兄弟サービスと共有し、ap-story はコード上の定数であるコレクション `ap-story` を使います）。Web 面は `queued` の記録と作品一覧、Worker 面は結果の記録に使うので、両面の実行 SA に `roles/datastore.user` が要ります。空は起動エラーです。 |

**Web 面（`web` / `both`）で必須**

| 変数名 | 説明 |
| --- | --- |
| `GEMINI_MODELS` | 台本（章立て・章台本）のモデル。**カンマ区切りで先頭が既定**、一覧がフォームの選択肢と投入時の許可リストになります。既定値は持ちません。worker は読みません（ジョブが自分のモデル名を運びます）。 |
| `IMAGE_MODELS` | 画像（デザインシート・コマ・ページ）のモデル。扱いは `GEMINI_MODELS` と同じです。 |
| `CLOUD_TASKS_QUEUE_ID` | 投入先のキュー名。 |
| `WORKER_URL` | worker **サービス**の URL。パスは含めません。 |
| `TASK_CALLER_SERVICE_ACCOUNT_EMAIL` | タスクに載せる caller SA。**トークンを発行するのは Cloud Tasks** であって、このプロセスが署名するわけではありません。 |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | Google OAuth のクライアント。 |
| `SESSION_FIRESTORE_DATABASE` / `SESSION_FIRESTORE_COLLECTION` | セッションを置く Firestore（既定はどちらも `sessions`）。データベースは `FIRESTORE_DATABASE` と別でなければ起動エラーです（データベース名は後から変えられないため）。 |
| `ALLOWED_EMAILS` / `ALLOWED_DOMAINS` | ログインを許可する相手（カンマ区切り）。**どちらも空だと起動しません。** |
| `ALLOWED_M2M_SERVICE_ACCOUNTS` | 機械（MCP ゲートウェイなど）が OIDC Bearer で叩くときに許可する SA（カンマ区切り）。空だと起動しません。 |

**Worker 面（`worker` / `both`）で必須**

| 変数名 | 説明 |
| --- | --- |
| `TASK_AUDIENCE_URL` | OIDC 検証の audience。未設定なら `SERVICE_URL` を使います。web/worker を分けた場合は**呼び先である worker の URL** です。 |
| `ALLOWED_TASK_SERVICE_ACCOUNTS` | 受け付ける caller SA（カンマ区切り）。**投入側**の SA を指定します。web/worker で実行 SA を分けるため、worker には「他人の SA」が並びます。 |
| `TASK_DISPATCH_DEADLINE` | Cloud Tasks がワーカーの応答を待つ上限（例: `30m`。Cloud Tasks の上限も `30m`）。**既定値は無く、未設定だと起動時に落ちます。** |
| `PIPELINE_TIMEOUT` | ワーカータスク1件（台本→コマ→ページの工程列全体）の上限。**既定値は無く、未設定・無制限・`TASK_DISPATCH_DEADLINE` 以上のいずれも起動時に拒否されます。** |

worker の実行時間を決める値は 3 つあり、この大小関係を守ります。実効上限は**いちばん小さい値**です。

```
PIPELINE_TIMEOUT  <  TASK_DISPATCH_DEADLINE  <=  Cloud Run の timeout
    (アプリ)              (タスク)                  (サービス)
```

3 つともアプリ側に既定値は無く、値を決めるのはインフラ側の Terraform だけです。

**任意**

| 変数名 | 説明 |
| --- | --- |
| `SERVICE_URL` / `PORT` | 公開 URL と待ち受けポート (Default: `http://localhost:8080` / `8080`)。`SERVICE_URL` は OAuth のリダイレクト先・M2M 認証の audience・Slack 通知リンクの生成元を兼ねるため、**worker にも web の URL** を設定します。 |
| `CHARACTERS_JSON_PATH` | go-character-kit の `characters.json`（GCS またはローカル）。未設定なら go-character-kit 埋め込みの既定キャラクター定義を使います。起動時に読み（読めない・壊れているときは起動しません）、以降は `CHARACTERS_RELOAD_INTERVAL` ごとに読み直すので、キャラクターや補助の設定画の追加は再起動なしで反映されます。 |
| `CHARACTERS_RELOAD_INTERVAL` | `CHARACTERS_JSON_PATH` を読み直す間隔 (Default: `5m`)。`0` で読み直しません（反映は再起動から）。負数は起動時エラー。読み直しで読めない・壊れているときは、最後に読めた定義を使い続けて警告をログに出します。web と worker は別々に読み直すため、最大でこの間隔だけ食い違うことがあります。 |
| `IMAGE_ASPECT_RATIO` | コマ・ページ・デザインシート共通の比率（`1:1` / `3:4` / `9:16` / `16:9`）。未設定なら `3:4`。漫画が自分の `aspect_ratio` を指定した場合はそちらを使い、作品に記録します。 |
| `PANEL_IMAGE_SIZE` / `PAGE_IMAGE_SIZE` | 生成画像の解像度（`1K` / `2K`）。未設定ならコマ `1K`、ページ・シート・キーフレーム `2K`（キーフレームは `PAGE_IMAGE_SIZE` に従う）。 |
| `MAX_CHAPTERS` / `MAX_PANELS_PER_CHAPTER` / `MAX_PANELS_PER_PAGE` | 章数・章あたりのコマ数・ページあたりのコマ数の上限。未設定なら go-comic-kit の既定。front matter で `max_chapters` / `max_panels` / `max_panels_per_page` を宣言した台本モードは、自分の値を使います（`song_story` は 8 コマまでの 1 ページなので、後ろの 2 つに 8 を宣言しています）。 |
| `MAX_CONCURRENCY` | 一括生成の並列数（既定 `1` = 逐次）。 |
| `RATE_INTERVAL` | AI 呼び出しの発射間隔の下限 (Default: `10s`、`0` で無制限)。**スループット上限は `MAX_CONCURRENCY` ではなく 1/`RATE_INTERVAL` で決まります。** `compose_comic` は既定値で最大 84 回の AI 呼び出しになり、`10s` でも下限 14 分なので、上げるときは上の 3 段に収まるかを先に確認してください。 |
| `REQUEST_TIMEOUT` | 外部 AI 呼び出し1回あたりの上限 (Default: `5m`)。画像生成1枚に数十秒かかるため、`2m` を下回ると起動時に警告が出ます。 |
| `SLACK_WEBHOOK_URL` | 完了・失敗の通知先。未設定なら通知は無効になります。worker 面だけが使います。 |

> 環境変数が持つのは**デプロイ先が決める設定**だけです。原稿・モード・モデルといった
> 作品ごとに変わる値は、タスクのペイロード（JSON）で渡し、`comic_state.json` に記録されます。

### 2. 起動

```bash
go run .        # SERVER_ROLE が必須
```

`SERVER_ROLE` が担う面だけを組み立てます。

| ロール | 組み立てるもの | 公開されるルート |
| --- | --- | --- |
| `web` | 投入フォーム・作品とキャラクターの画面・Cloud Tasks への投入・セッション用 Firestore | `/`, `/compose/*`, `/comic-options`, `/jobs/*`, `/characters/*`, `/auth/*` |
| `worker` | パイプライン（go-comic-kit + Vertex AI + GCS + 通知） | `POST /tasks/generate` |
| `both` | 両方（ローカル開発用） | 上記すべて |

本番では 1 つのイメージを 2 つの Cloud Run サービスとしてデプロイします（`cloudbuild.yaml`）。
worker は ingress を `internal` にして到達経路を Cloud Tasks に限定し、実行 SA も web と分けます。
SA と IAM の定義はインフラ側の Terraform にあります。

`SERVER_ROLE=both` で `go run .` すると画面は確認できますが、**Cloud Tasks は localhost へ
配送できないため、投入してもワーカーは動きません。** ロジックの確認は `go test ./... -race` で行ってください。

### 3. HTTP エンドポイント

**認証は 1 つです。** `auth.Protected` が OIDC の Bearer とセッションの両方を通すため、
同じ URL を人も機械も叩けます。`GET /health` と `/static/*` だけが認証の外側で、
ロールに関係なく登録されます。

| メソッド | パス | 用途 |
| --- | --- | --- |
| `GET` | `/health` | ヘルスチェック（`/healthz` は Cloud Run の既定ドメイン側で予約パス扱いになりコンテナまで届かないため使いません）。認証不要 |
| `GET` | `/static/*` | 埋め込みの CSS / JS と `vendor/` 配下の Bootstrap / Bootstrap Icons。認証不要。`vendor/` は `public, max-age=31536000, immutable`、自前アセットは `public, max-age=300, must-revalidate` |
| `GET` | `/auth/login` `/auth/callback` `/auth/logout` | Google OAuth のログイン・コールバック・ログアウト |
| `GET` | `/` | Home 画面（直近の作品を数件表示） |
| `GET` | `/compose` | 台本生成フォーム。台本モード・画風モード・テキストモデル・セリフの言語・画像の比率・登場キャラクターを選びます。**画像モデルは作品詳細で選びます** |
| `GET` | `/compose/design-sheet` | デザインシート単体生成フォーム。`?character_id=` で事前選択できます |
| `GET` | `/comic-options` | 生成ジョブに指定できる台本モード・画風モード（用途の説明付き）とモデル一覧（先頭が既定）、`langs` と `aspect_ratios`、`compose_keyframes` 用の `keyframe_aspect_ratios` と `max_keyframe_cuts`、`compose_comic_script` と台本編集用の語彙 `shots`・`prominences`・`dialogue_kinds`・`speakerless_dialogue_kinds`・`page_compositions`・`panel_aspect_ratios` と上限 `script_limits`（`max_tiers`・`max_tier_panels`・`max_page_panels`・`min_weight`・`max_weight`・`max_weight_ratio`・`max_chapters`・`max_panels`・`max_dialogues_per_panel`・`max_dialogue_runes`）。台本モードが形式を宣言していれば、その形式（`cast`・`max_chapters`・`max_panels`・`max_panels_per_page`）も返します。投入時の許可リストそのもので、フォームの `<select>` と同じ内容 |
| `POST` | `/jobs` | ジョブを投入。本文がフォームなら画面、JSON なら機械です。`command` は `compose_comic`（省略時）か `generate_design_sheet`、または JSON のみの `compose_keyframes`（カット表）か `compose_comic_script`（台本一式。後述の「自分で書いた台本」）。ジョブ ID はサーバーが採番します。JSON 本文の上限は 512 KiB。受付は `202` と `Location: /jobs/{jobID}` |
| `GET` | `/jobs` | 作品（デザインシート単体生成を除くジョブ）を投入の新しい順に。`?page=`（1 ページ 20 件）。Firestore のクエリ 1 本と件数集計 1 本で、`comic_state.json` は読みません。`queued` / `running` / `failed` の作品も `state` 付きで並び、題名が未定のものはジョブ ID を出します。ブラウザには一覧画面、`Accept: application/json` には `items` とページ情報。`?kind=keyframes` ならキーフレーム（`compose_keyframes`）の一覧で、それ以外の `kind` は 400 |
| `GET` | `/jobs/{jobID}` | ジョブ 1 件。投入から削除まで同じ URL です。ブラウザには詳細画面（コマ・ページの生成ボタン、台本タブ、個別の再生成）。キーフレームのセットは専用の画面で、カットごとにカット ID・構図・場所と時間・`visual_anchor`・登場人物を、セットの比率に合わせた大きさで並べます。JSON には進行状況と、state が読めれば `comic` に `comic_state.json` の内容、さらに `page_composition`（`model` / `layout`）と `slot_aspect_ratios`（コマ ID → ページに段組みが記録されているために、そのコマを描く比率）。デザインシートのジョブは進行状況だけです |
| `DELETE` | `/jobs/{jobID}` | 成果物とジョブの進行状況ドキュメントをまとめて削除（`204`）。画面の削除ボタンも fetch で DELETE を送ります |
| `GET` | `/jobs/{jobID}/script` | 台本のうち編集できる部分（章の見出しと各コマのセリフ）だけを返します。生成記録やプロンプトは含みません |
| `GET` | `/jobs/{jobID}/panels` | 機械（動画パイプライン）向けの JSON 専用。全コマを台本順に返します — `panel_id`、`source_id`（キーフレームのカット ID）、`chapter_id`、`image_uri`（`gs://`）と `image_url`（`/jobs/{jobID}/images/...`、署名付き URL へのリダイレクト。未描画なら両方空）、`aspect_ratio`（生成時の指定、なければ作品の比率）、`slot_aspect_ratio`（ページに段組みが記録されているとき、枠が求める比率）、`image_size`、`shot`、`characters`（`character_id`・`prominence`）、`lyrics` — 歌詞（`kind: "lyric"`）ごとの `{"text", "line_index"}`。`line_index` は前後の空白を除いて同じ文面の原稿の行番号（0 始まり）で、なければ `null`。最上位は `job_id`・`title`・`purpose`（`comic` / `keyframes`）・`aspect_ratio`・`page_composition`・`manuscript`（`kept`、`none`＝URL 指定・キーフレーム・以前の作品で全て `null`、`unreadable`） |
| `PUT` | `/jobs/{jobID}/script` | 台本の保存。差し替えられるのはセリフの文面・話者・種別だけで、**コマの追加・削除・並べ替えは拒否します。** 合成し直すべきページを `affected_pages` で返します。ページをコードで組む作品（`page_composition: layout`）では、そのうち合成済みのページをすぐに写植し直します。ジョブに `reletter_pages` を投入し、`relettering`（`{"pages": [...]}`。投入できなかったときは `error` も）で返します。ジョブが `queued` / `running` の間は `409` |
| `POST` | `/jobs/{jobID}/regenerate` | 再生成ジョブの投入（`compose_comic` 以外の `command` とパラメータ）。`job_id` は URL のものを使い、本文の値は無視します。`202` と `Location` |
| `POST` | `/jobs/{jobID}/duplicate` | 作品を別の言語用の新しいジョブに複製します（JSON `{"lang": "en"}`。`"page_composition"` も指定でき、空なら複製元のまま）。台本とコマ画像を写し、ページは写しません。作品が無ければ `404`、`queued` / `running` の間は `409`。`202` と複製先の `Location` |
| `GET` | `/jobs/{jobID}/images/*` | コマ・ページ画像への署名付き URL リダイレクト（302） |
| `GET` | `/characters` | キャラクター一覧。ブラウザにはマスター参照画像のサムネイル付き、JSON には id・name・reference_url（画像 URL は `gs://` のまま） |
| `GET` | `/characters/{characterID}` | キャラクター詳細。ブラウザにはサイズ / アスペクト比ごとのマスター参照画像、種類ごとの補助の設定画（表情 / 別の衣装 / 小物。未登録の種類も表示）、デザインシート生成履歴の最新 12 件。JSON には `sheets`（種類 → gs:// URI）と生成履歴の全件（新しい順） |
| `GET` | `/characters/{characterID}/design-sheets` | デザインシート生成履歴の全件表示（新しい順、削除ボタン付き） |
| `DELETE` | `/characters/{characterID}/design-sheets/{jobID}` | デザインシート生成履歴 1 件の削除。単体生成ジョブなら state も削除、作品ジョブは state 内の参照だけを除きます |
| `GET` | `/characters/images/*` | デザインシート生成履歴の画像への署名付き URL リダイレクト |
| `GET` | `/characters/reference/*` | キャラクターのマスター参照画像への署名付き URL リダイレクト |
| `POST` | `/tasks/generate` | Cloud Tasks 専用のワーカー。OIDC 検証を通らないリクエストは 401、`SERVER_ROLE=web` では**ルートごと登録されない**ため 404 |

**同じリソースはルートも 1 本です。** 表現は `Accept` で決まり、`application/json` を送れば
JSON が、ブラウザの `Accept` なら画面が返ります。パスの切り方は public-docs の URL 命名規約に従います。

**副作用のあるメソッドには CSRF トークンが要ります。** フォームは `csrf_token` の hidden で、
画面の JS は `X-CSRF-Token` ヘッダーで送ります。OIDC Bearer で認証した機械はこの検証に入らず、
代わりに `ALLOWED_M2M_SERVICE_ACCOUNTS` で呼び出し元を絞ります。

台本モード・画風モード・モデル・言語・比率・登場キャラクターの検証（`GET /comic-options` の一覧に無い値や、登録されていないキャラクターは 400）は、
画面も API も同じ関数を通ります。

**画面での生成の進め方**

1. `/compose` で原稿を投入し、台本モード・画風モード・テキストモデルを選んで「台本を生成」。
   **このフォームは章立てとネームまでしか作りません**（`stop_after_script` が常に付きます）。
2. `/jobs/{jobID}` で台本を確認し、**画像モデルを選んで「コマを生成」**。作品全体でも、章カードから
   1 章だけでも始められます。途中で失敗しても「続きのコマを生成」が未生成分だけを埋めます。
3. コマが揃うと、同じ場所のボタンが「ページを合成」に変わります。
4. 気に入らないコマ・ページは詳細画面から個別に直します。シャッフル（`bi-shuffle`）は
   描き直し、鉛筆（`bi-pencil`）は指示で部分編集します（生成済み画像が入力になるため、未生成の
   コマには表示されません）。章見出しの「台本を再生成」はその章のネームだけを作り直します
   （コマは作り直しになります）。
5. セリフの手直しは「台本」タブで行います。保存すると合成し直すべきページ番号が返るので、
   そのページを「ページを合成」で作り直します。
6. 別の言語版は、詳細画面の「en 版を作る」から作ります。台本とコマを新しい作品に複製するので、
   複製先の「台本」タブでセリフを訳してから「ページを合成」を押します。コマには文字が無いので、
   描き直しません。

### 4. タスクのペイロード

Worker が受けるタスクは `command` で分岐します。各コマンドは「state をロード →
go-comic-kit の操作を実行 → state を保存」の形で、`render_comic` は生成済みのコマ・ページを飛ばします。

| `command` | 何をするか | 必須フィールド |
| --- | --- | --- |
| `compose_comic` | 章立て → 各章の台本 → 全コマ → 全ページ。`stop_after_script` で台本までで止まる。デザインシートは含まない | `source_url` または `source_text` |
| `render_comic` | 未生成のコマ・ページだけを生成。台本確認後の続行と、失敗・打ち切りからの再開を兼ねる。`chapter_id` でその章だけ、`stop_after_panels` でコマまでに絞れる | `job_id` |
| `regenerate_chapter_script` | 1 章の台本を作り直す（後続のコマ・ページは別途再生成） | `job_id`, `chapter_id` |
| `generate_design_sheet` | キャラクターデザインシートを生成 | `character_ids` |
| `regenerate_panel` | コマ 1 つを生成 / 再生成 | `job_id`, `panel_id` |
| `regenerate_page` | ページ 1 つを合成 / 再合成 | `job_id`, `page` |
| `duplicate_comic` | 別の作品の台本とコマ画像をこのジョブへ複製します（ページは写しません）。複製先に `lang` を記録します。生成は行いません | `job_id`, `source_job_id` |
| `compose_keyframes` | カット表をキーフレーム（1 カット 1 枚の単独の静止画。台本もページもなし）として取り込み、全カットを描きます。1 カットの描き直しは `regenerate_panel`、失敗した実行の残りは `render_comic`（ページは合成しません） | `cuts` |
| `reletter_pages` | ページをコードで組む作品（`page_composition: layout`）のページを合成し直し、直したセリフを反映します。画像は生成しません。画像モデルで合成する作品には使えません（`regenerate_page` を使います） | `job_id`（`pages`。空なら合成済みの全ページ） |
| `compose_comic_script` | 自分で書いた台本一式（章・ページ・段組み・コマ・セリフ）をテキスト生成なしで取り込み、全コマを描いて全ページを合成します。`stop_after_script` で取り込みの後に止まります。この作品には `regenerate_chapter_script` は使えません | `script` |

| フィールド | 説明 |
| --- | --- |
| `command` | 上の 10 個のいずれか。`POST /jobs` は `compose_comic`（省略可）・`generate_design_sheet`・`compose_keyframes`・`compose_comic_script`、`POST /jobs/{jobID}/duplicate` は `duplicate_comic` を組み立て、`POST /jobs/{jobID}/regenerate` はそれ以外を受け付けます。 |
| `job_id` | ジョブの識別子。`POST /jobs` ではサーバーが採番し、`regenerate` では URL のものを使います。成果物の置き場もこれで決まります。 |
| `source_url` / `source_text` | `compose_comic` の原稿。どちらか 1 つ。 |
| `script_mode` / `style_mode` | 台本モード（`assets/prompts/outline`・`chapter` の `.md`、ファイル名がモード名）と画風モード（`assets/prompts/styles.json`）。一覧は `GET /comic-options`。 |
| `lang` | `compose_comic` と `duplicate_comic` で、セリフを書いて文字を入れる言語。`ja`（右から左。既定。`model` のページはモデルが縦書きで、`layout` のページは横書きで写植します）か `en`（横書き・左から右）。作品に記録されます。 |
| `aspect_ratio`（漫画） | `compose_comic` の作品のコマとページの比率。`3:4` / `9:16` / `1:1`。空なら `IMAGE_ASPECT_RATIO`。作品に記録され、あとのジョブも同じ比率で描きます。 |
| `character_ids`（漫画） | `compose_comic` の作品の登場キャラクター。台本に出してよいのはこのキャラクターだけです。空なら台本モードの `cast`、モードが宣言していなければ全員。キャラクター ID を書く所では、どこでも `id@装い` で装い（go-character-kit の `looks`）を選べます。 |
| `source_job_id` | `duplicate_comic` が複製する元の作品。 |
| `page_composition` | 作品のページの組み方。作品に記録されます。`model`（画像モデルがコマからページを描いて写植する。`compose_comic` の既定）か `layout`（コードで組んで写植する。AI 呼び出しなし。`compose_comic_script` の既定）。`compose_comic`（JSON）・`compose_comic_script`・`duplicate_comic` が受け付けます。 |
| `pages` | `reletter_pages` が合成し直すページ。 |
| `title`, `cuts`（キーフレーム） | キーフレームの題名とカット表（順番どおり、最大 30 カット＝`max_keyframe_cuts`。1 ジョブは Cloud Tasks の 1 回の配信に収まる必要があるので、長い表は複数のジョブに分けます）。各カットは `{"id", "shot", "setting", "visual_anchor", "characters"}`。`id`（必須・重複不可・64 文字まで）はそのコマの `source_id` として返り、`visual_anchor`（必須）は静止画に描く内容、`characters` は `{"character_id", "prominence", "emotion", "action", "position"}`（`prominence` が空なら primary）です。 |
| `character_ids`, `aspect_ratio`（キーフレーム） | キーフレームの登場キャラクター（カットに書くキャラクターは登録済みで、指定があればこの中にいること。違えば 400）と比率。`16:9`（既定）/ `9:16` / `1:1` / `3:4`。`POST /jobs` の JSON では `style_mode`・`image_model`・`seed` も受け付けます。 |
| `text_model` | 台本を書くモデル。空なら `GEMINI_MODELS` の先頭。`POST /jobs` の JSON では `image_model` も受け付け、タスクの `model_override` になります。 |
| `model_override` | コマ・ページ・デザインシートを描くモデル。空なら `IMAGE_MODELS` の先頭。**最初の画像生成で作品に記録され、以降は既定になります。** |
| `stop_after_script` / `stop_after_panels` | 台本まで / コマまでで止める。フォームからの `compose_comic` は常に前者が付きます。 |
| `chapter_id` / `panel_id` / `page` | 対象の章（`ch01`）/ コマ（`ch01-p03`）/ ページ番号（1 始まり）。 |
| `character_ids`, `aspect_ratio`, `layout`, `reference_url_override`, `visual_cues_override` | `generate_design_sheet` の入力。`aspect_ratio` の既定は `16:9`。上書き 2 つは単一キャラクター指定時だけ効きます。 |
| `seed` / `edit_prompt` / `prompt_override` | `regenerate_panel` / `regenerate_page` / `generate_design_sheet` の生成条件。`seed` は指定したときだけモデルに送ります（受け付けないモデルがあります。省くと新しい絵になります）。`edit_prompt` を付けると生成済み画像を入力にした編集になります。 |

台本モード・画風モード・モデルの選択は `comic_state.json` に記録され、**あとから走らせるジョブが
引き継ぎます。** 台本確認後の `render_comic`、章の台本の作り直し、コマ・ページの再生成はいずれも
記録された選択を使うため、1 つの作品が途中から別のモデル・別の画風になることはありません。

```json
{
  "command": "compose_comic",
  "source_url": "https://example.com/story",
  "script_mode": "song_story",
  "style_mode": "default",
  "text_model": "<GEMINI_MODELS のいずれか>",
  "image_model": "<IMAGE_MODELS のいずれか>",
  "stop_after_script": true
}
```

```json
{
  "command": "regenerate_panel",
  "panel_id": "ch01-p03",
  "edit_prompt": "表情を笑顔にする"
}
```

**自分で書いた台本（`compose_comic_script`）**

台本を自分で書くエージェントは、原稿の代わりに台本一式を送ります。Gemini は何も書きません。ページは段を上から順に、
段はコマを読む順（日本語のページなら右から左）に、相対的な幅とともに並べます。段の `height` はそのページの他の段との相対的な高さで、
省略（または 0）は均等です。

```json
{
  "command": "compose_comic_script",
  "title": "Rooftop",
  "lang": "ja",
  "aspect_ratio": "3:4",
  "character_ids": ["char_a", "char_b"],
  "script": {"chapters": [{"title": "After school", "pages": [{"tiers": [
    {"panels": [{"id": "p1", "shot": "wide", "setting": "school rooftop, dusk", "visual_anchor": "the empty rooftop",
      "dialogues": [{"kind": "narration", "text": "放課後の屋上。"}]}]},
    {"height": 2, "panels": [
      {"id": "p2", "width": 6, "shot": "medium", "visual_anchor": "char_a finds char_b",
       "characters": [{"character_id": "char_a", "position": "right", "emotion": "relieved"},
                      {"character_id": "char_b", "position": "left"}],
       "dialogues": [{"speaker_id": "char_a", "kind": "speech", "text": "やっと見つけた！"}]},
      {"id": "p3", "width": 4, "shot": "close-up", "visual_anchor": "char_b's face",
       "characters": [{"character_id": "char_b", "emotion": "surprised"}]}
    ]}
  ]}]}]}
}
```

- **上限**（すべて `GET /comic-options` の `script_limits`）: 1 ページ 5 段・8 コマ、1 段 3 コマ、1 ジョブ 48 コマ・12 章。
  重みは 0 か 1〜100 で、段の中（幅）・ページの中（高さ）で最大が最小の 4 倍まで。セリフは 1 コマ 3 行、1 行 120 文字まで。
- **語彙**（これも `GET /comic-options`）: `shot` は `close-up` / `medium` / `wide` / `bird's-eye`（または空）、
  `prominence` は `primary` / `secondary` / `background`、`kind` は `speech` / `thought` / `shout` / `narration` / `sfx` / `lyric`。
  `speaker_id` なしで書けるのは `narration`・`sfx`・`lyric` だけです。
- コマ ID は呼び出し側のもの（一意、64 文字まで）で、`source_id` として返ります。コマ自体には通常の作品と同じく
  `ch01-p01` … が振られます。コマに出るキャラクターと話者は登録済みで、`character_ids` を指定したならその中にいること。
  それ以外はコマを名指しした 400 です。
- 各コマは枠にいちばん近い比率（`slot_aspect_ratio`）で描くので、ページに置くときの切り落としはわずかです。
  生成した作品も、章を書いた時点で同じように段組みが決まります。
- 本文は `description`・`style_mode`・`image_model`・`page_composition`（後述）・`stop_after_script`・`source_text`
  （`/panels` の `line_index` のためだけに記録する原稿）も受け付けます。
- 取り込んだ後のセリフは、ほかの作品と同じく `PUT /jobs/{jobID}/script` で直します。

**コードで組むページ（`page_composition: layout`）**

go-comic-kit が描いたコマをページの枠に置き（中央を少しだけ切り落とす）、枠線を引き、セリフを自分で写植します。話者の側へしっぽを
伸ばすフキダシ、思考の雲、叫びのギザギザ、ナレーションの箱、効果音、歌詞は下中央の小さな字幕（半透明の暗い帯に白文字）。いまは日本語のページも横書きで、縦書きは今後の予定です。
コマのプロンプトは構図の言葉だけで、読み始めの角（日本語は右上、英語は左上）に開けた背景を、歌詞のために下中央を
すっきりさせるようモデルに頼み、絵はコマの端まで描かせます（「下端を空けて」と頼んだら、モデルは白い帯をコマに描き込みました）。ページの合成に
AI を呼ばないので、台本を直すと合成済みのページは自動で写植し直され、`edit_prompt` でのページ編集は拒否します（台本かコマを
直してください）。コマに収まらないセリフは、そのコマを名指ししてジョブを失敗させます。フォントは Noto Sans JP Bold
（`assets/fonts/`、SIL Open Font License 1.1）です。

**GCS レイアウト**

```
gs://{STORY_BUCKET}/
├── comics/{jobID}/                    # 作品ジョブごとのプレフィックス
│   ├── comic_state.json               # MangaState（詳細はこれを読む）
│   ├── source.txt                     # 直接渡した原稿（source_text）。/panels の line_index 用
│   └── images/
│       ├── panel_{panelID}.png        # コマ画像（コマ ID に紐づく安定パス・上書き）
│       └── comic_page_{N}.png         # ページ画像
├── design-jobs/{jobID}/
│   └── comic_state.json               # デザインシート単体生成ジョブの state（画像は character/ 側）
├── character/{tag}/{jobID}.png        # デザインシート（作品に依存しない共有アセット）
└── character-reference/{characterID}/... # 人手で用意したマスター参照画像
```

`{tag}` はキャラクター ID（合成シートの場合は複数 ID の連結）、`{jobID}` は生成呼び出しごとに
一意なので、同じキャラクターへの再生成が過去の結果を上書きしません。デザインシート単体生成ジョブは
作品一覧ではなく `/characters/{characterID}` 側に現れます。進行状況を Firestore へ移す前のジョブには
`comics/{jobID}/status.json` が残っていますが、もう誰も読みません（「進行状況と作品一覧」を参照）。
画像はアプリから直接配信せず、署名付き URL へ 302 リダイレクトします。

**進行状況と作品一覧**

進行状況は Firestore にあります（データベース `FIRESTORE_DATABASE`、コレクション `ap-story`、ジョブ ID ごとに
1 ドキュメント、gcp-kit の `jobstatus`）。状態のほかに作品一覧の見出し — `kind`（`comic` / `design_sheet` / `keyframes`）、
`title`、`style_mode`、`chapter_count` / `panel_count` / `page_count` — を持つので、一覧の 1 ページは
クエリ 1 本（`kind == "comic"`、`?kind=keyframes` なら `"keyframes"`。`queued_at` の降順）と件数集計 1 本です。題名と件数は実行後にしか分からないので、
Worker が実行の終わりの state から書きます（失敗時も）。`queued_at` はジョブの最初の投入時刻で、同じジョブへ
後のコマンドを投入しても引き継ぐため、作品を描いても一覧の位置は動きません。

このクエリには `ap-story` コレクションの複合インデックス（`kind` 昇順、`queued_at` 降順）が要ります。
定義はインフラの Terraform にあります。キーフレームの一覧も等値の値が違うだけなので同じインデックスを使います。Firestore エミュレータはインデックスを要求しないので、不足は
デプロイして初めて分かります（一覧が 500 を返します）。

**移行前のジョブの埋め戻し（1 回限り）**

進行状況が `status.json` にあった頃のジョブには Firestore のドキュメントが無く、作るまで一覧に出ません。
`cmd/backfill-status` は `comics/` と `design-jobs/` を列挙し、`status.json` と `comic_state.json` から
サービスが持つはずのドキュメントを組み立て（`queued_at` はジョブ ID に埋め込まれた作成時刻）、
**無いときだけ作ります**（Firestore の `Create` なので上書きせず、何度流しても安全です）。`-apply` を付けない
限りドライランです。イメージには入りません。

```bash
# ドライラン: ジョブごとに 1 行（create / exists / skip / error）と集計を出し、何も書きません
go run ./cmd/backfill-status -project "$GCP_PROJECT_ID" -bucket "$STORY_BUCKET"
# 無いドキュメントを作る
go run ./cmd/backfill-status -project "$GCP_PROJECT_ID" -bucket "$STORY_BUCKET" -apply
```

`-database` の既定は `$FIRESTORE_DATABASE`、無ければ `job-status` です。`-jobs id1,id2` で対象を絞れます。
Application Default Credentials で動き、バケットの読み取りと `roles/datastore.user` が要ります（ドライランは読むだけです）。

---

## 🔄 処理シーケンス図

```mermaid
sequenceDiagram
    autonumber
    actor User as 利用者
    participant Web as Web 面 (公開)
    participant Tasks as Cloud Tasks
    participant Worker as Worker 面 (非公開)
    participant Gemini as Vertex AI
    participant Store as GCS
    participant Status as Firestore（進行状況）
    participant Slack as Slack

    Note over User, Slack: 1. 台本を作る (command=compose_comic, stop_after_script)
    User->>Web: POST /jobs （原稿・台本モード・画風モード・テキストモデル）
    Web->>Web: ジョブ ID を採番
    Web->>Status: queued を記録（見出しは引き継ぐ）
    Note right of Web: **enqueue より先に**。逆だと Worker が 1 つ前の succeeded を読んで投入を捨てます
    Web->>Tasks: enqueue(Task)
    Web-->>User: 202 受付（Location: /jobs/{jobID}）
    Tasks->>Worker: POST /tasks/generate (OIDC)
    Worker->>Status: 進行状況を読み、running を記録（1 トランザクション）
    Worker->>Gemini: 章立て → 各章の台本
    Gemini-->>Worker: 章とコマ（セリフ・構図）
    Worker->>Store: comic_state.json を書く
    Note right of Worker: **画像はまだ作りません**
    Worker->>Status: succeeded を記録（題名・画風・件数は state から）
    Worker->>Slack: 完了通知（詳細画面のリンク付き）

    Note over User, Slack: 2. 台本を確認し、コマとページを作る (command=render_comic)
    User->>Web: GET /jobs/{jobID}
    Web->>Store: comic_state.json を読む
    Web-->>User: 台本を表示（コマ数と画像モデルの選択）
    User->>Web: POST /jobs/{jobID}/regenerate （render_comic, model_override）
    Web->>Status: queued を記録
    Web->>Tasks: enqueue(Task)
    Web-->>User: 202 受付
    Tasks->>Worker: POST /tasks/generate (OIDC)
    Worker->>Store: comic_state.json を読む
    loop 未生成のコマごと（RATE_INTERVAL 間隔）
        Worker->>Gemini: コマ画像を生成
        Worker->>Store: panel_{panelID}.png を書く
    end
    Worker->>Store: comic_state.json を書く
    loop 未生成のページごと
        Worker->>Gemini: ページを合成
        Worker->>Store: comic_page_{N}.png を書く
    end
    Worker->>Store: comic_state.json を書く
    Note right of Worker: 途中で失敗しても、そこまでの state を保存してから失敗を記録します
    Worker->>Status: succeeded を記録（件数は state から）
    Worker->>Slack: 完了通知

    Note over User, Slack: 3. 見る・直す
    User->>Web: GET /jobs/{jobID}/images/comic_page_1.png
    Web-->>User: 302 → 署名付き URL
    User->>Store: 署名付き URL で直接取得
    User->>Web: POST /jobs/{jobID}/regenerate （regenerate_panel + edit_prompt）
    Note right of Web: 同じ順序（queued → enqueue → 202）で Worker がコマ 1 つを描き直します
```

## 🌳 プロジェクト構成ツリー図

```text
ap-story/
├── main.go                  # エントリポイント（サーバー起動）
├── Dockerfile               # scratch イメージ（静的バイナリのみ）
├── cloudbuild.yaml          # ビルドして2サービスへデプロイ
├── cmd/backfill-status/     # 1 回限り: 移行前のジョブに Firestore の進行状況ドキュメントを作る（イメージには入らない）
├── assets/                  # 埋め込み（prompts/outline・chapter の *.md、prompts/styles.json、templates/*.html、static/、写植用の fonts/）
└── internal/
    ├── config/              # 環境変数の読み込みとロール別検証
    ├── server/              # chi ルーター・グレースフルシャットダウン
    │   └── handlers/        #   Web 面（投入フォーム・作品とキャラクターの画面・台本の編集・画像のリダイレクト）
    ├── domain/              # Task と command・ジョブ ID・進行状況・ポート定義（Pipeline / TaskQueue / ComicRepository / Notifier / JobStatusStore）
    ├── app/                 # DI コンテナ
    ├── builder/             # 外部依存とハンドラーの組み立て（ロール別）
    ├── repository/          # comic_state.json の読み書き・作品一覧（Firestore のクエリ）・削除
    ├── pipeline/            # ワーカー本体。pipeline.go の Runner が Lifecycle を組み、planner.go が command から工程列を決め、各工程は step_*.go
    └── adapters/            # go-comic-kit の Operations / Cloud Tasks / Slack / characters.json / プロンプト（prompts/）
```

---

## 📜 ライセンス (License)

* このプロジェクトは [MIT License](https://opensource.org/licenses/MIT) の下で公開されています。
* `assets/fonts/NotoSansJP-Bold.otf` は Noto Sans JP で、SIL Open Font License 1.1 に従います（`assets/fonts/OFL-NotoSansJP.txt`）。
