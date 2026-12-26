# 🎨 AP Story

[![CI](https://github.com/shouni/ap-story/actions/workflows/ci.yml/badge.svg)](https://github.com/shouni/ap-story/actions/workflows/ci.yml)
[![Status](https://img.shields.io/badge/Status-Active-brightgreen)](#)
[![Language](https://img.shields.io/badge/Language-Go-blue)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Platform-Cloud%20Run-blue?logo=google-cloud)](https://cloud.google.com/run)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

English | [日本語](README.ja.md)

## 🚀 About - check the script, then draw the panels and pages

**AP Story** is a service on Cloud Run + Cloud Tasks that generates comics from a manuscript.

It reads a manuscript (a URL or text) and, through [go-comic-kit](https://github.com/shouni/go-comic-kit)
operations, generates "chapters → name (script) → panel images → page images" as asynchronous jobs.
Artifacts and the state document (`comic_state.json`) live in GCS. Job progress
(`queued` / `running` / `succeeded` / `failed`) is one Firestore document per job (collection `ap-story`),
which also carries what the works list shows, so the list is a Firestore query.

* **The script and the images are separate stages.** The web form makes only the chapters and the name;
  image generation starts on the work's detail page, once the panel count is visible.
* **Work can resume midway.** The state is saved at each break in the process, and `render_comic` fills in only
  the panels and pages not yet generated.
* **Panels and pages can be fixed one by one.** Redraws and edit instructions ("make the expression a smile")
  are enqueued as jobs.
* **Script dialogue can be fixed from the screen and the API.** Fixed dialogue appears in the art once the affected pages are recomposed.
* **People and machines use the same URLs.** Browsers use a Google OAuth session and AI agents use
  service-account OIDC (M2M), on the same routes, told apart by `Accept` and the shape of the body.
  The same API can also be called through the MCP gateway.

One image is deployed, by `SERVER_ROLE`, as **two services: the web face (public) and the worker face (private)**
(`cloudbuild.yaml`).

---

## 📦 Usage

### 1. Configuration

`ValidateEssentialConfig` validates only what each role needs.

**Required for every role**

| Variable | Description |
| --- | --- |
| `SERVER_ROLE` | `web` / `worker` / `both` (`both` is for local development). **Unset or unknown values are a startup error.** Only the faces the role serves are assembled, and only their routes are registered. |
| `GCP_PROJECT_ID` | GCP project ID. Gemini is called through Vertex AI. Running locally requires ADC. |
| `GCP_LOCATION_ID` | Region of the Cloud Tasks queue (e.g. `asia-northeast1`). There is no default; unset is a startup error. |
| `STORY_BUCKET` | GCS bucket **name** for artifacts and state (without `gs://`; it is stripped if present). |
| `FIRESTORE_DATABASE` | Firestore **database** holding job progress (Default: `job-status`, shared by the sibling services; ap-story uses the `ap-story` collection, a constant in the code). The web face records `queued` and lists works, the worker records the outcome, so both runtime SAs need `roles/datastore.user`. Empty is a startup error. |

**Required on the web face (`web` / `both`)**

| Variable | Description |
| --- | --- |
| `GEMINI_MODELS` | Models for the script (chapters and chapter scripts). **Comma-separated, the head is the default**; the list becomes the form's options and the allowlist at enqueue. There is no default value. The worker does not read it (each job carries its own model names). |
| `IMAGE_MODELS` | Models for images (design sheets, panels, pages). Treated the same as `GEMINI_MODELS`. |
| `CLOUD_TASKS_QUEUE_ID` | Name of the queue to enqueue onto. |
| `WORKER_URL` | URL of the worker **service**. Do not include a path. |
| `TASK_CALLER_SERVICE_ACCOUNT_EMAIL` | The caller SA put on tasks. **Cloud Tasks issues the token**; this process signs nothing. |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | Google OAuth client. |
| `SESSION_FIRESTORE_DATABASE` / `SESSION_FIRESTORE_COLLECTION` | Firestore holding sessions (both default to `sessions`). The database must differ from `FIRESTORE_DATABASE` (startup fails otherwise): a database name cannot be changed later. |
| `ALLOWED_EMAILS` / `ALLOWED_DOMAINS` | Who may log in (comma-separated). **If both are empty, the service does not start.** |
| `ALLOWED_M2M_SERVICE_ACCOUNTS` | SAs allowed when machines (such as the MCP gateway) call with an OIDC Bearer token (comma-separated). Empty means the service does not start. |

**Required on the worker face (`worker` / `both`)**

| Variable | Description |
| --- | --- |
| `TASK_AUDIENCE_URL` | Audience for OIDC verification. Unset, `SERVICE_URL` is used. When web and worker are split, it is **the URL of the worker, the callee**. |
| `ALLOWED_TASK_SERVICE_ACCOUNTS` | Caller SAs to accept (comma-separated). Specify the **enqueuing side's** SA. Web and worker run as separate SAs, so the worker lists "someone else's SA". |
| `TASK_DISPATCH_DEADLINE` | How long Cloud Tasks waits for the worker's response (e.g. `30m`; Cloud Tasks' own limit is also `30m`). **There is no default; unset fails startup.** |
| `PIPELINE_TIMEOUT` | Cap for one worker task (the whole stage sequence, script → panels → pages). **There is no default; unset, unlimited, or anything at or above `TASK_DISPATCH_DEADLINE` is refused at startup.** |

Three values decide the worker's run time, and this ordering must hold. The effective cap is **the smallest value**.

```
PIPELINE_TIMEOUT  <  TASK_DISPATCH_DEADLINE  <=  Cloud Run timeout
     (app)                  (task)                  (service)
```

None of the three has a default in the app; only the infrastructure's Terraform decides the values.

**Optional**

| Variable | Description |
| --- | --- |
| `SERVICE_URL` / `PORT` | Public URL and listening port (Default: `http://localhost:8080` / `8080`). `SERVICE_URL` is also the OAuth redirect target, the M2M audience and the source of Slack notice links, so **set the web URL on the worker too**. |
| `CHARACTERS_JSON_PATH` | go-character-kit's `characters.json` (GCS or local). Unset, go-character-kit's embedded default character definitions are used. Read at startup (a file that cannot be read or parsed stops startup), then reloaded every `CHARACTERS_RELOAD_INTERVAL`, so an added character or sheet appears without a restart. |
| `CHARACTERS_RELOAD_INTERVAL` | How often `CHARACTERS_JSON_PATH` is read again (Default: `5m`). `0` turns reloading off (changes then need a restart); a negative value fails startup. A reload that cannot read or parse the file keeps the last good roster and logs a warning. The web and worker services reload separately, so they may disagree for up to one interval. |
| `IMAGE_ASPECT_RATIO` | Aspect ratio shared by panels, pages and design sheets (`1:1` / `3:4` / `9:16` / `16:9`). Unset means `3:4`. A comic that names its own `aspect_ratio` uses that instead, and records it. |
| `PANEL_IMAGE_SIZE` / `PAGE_IMAGE_SIZE` | Resolution of generated images (`1K` / `2K`). Unset means `1K` for panels and `2K` for pages, sheets and keyframes (keyframes follow `PAGE_IMAGE_SIZE`). |
| `MAX_CHAPTERS` / `MAX_PANELS_PER_CHAPTER` / `MAX_PANELS_PER_PAGE` | Caps on chapters, panels per chapter and panels per page. Unset means go-comic-kit's defaults. A script mode that declares `max_chapters` / `max_panels` / `max_panels_per_page` in its front matter uses its own (`song_story` is one page of up to 8 panels, so it declares 8 for both of the last two). |
| `MAX_CONCURRENCY` | Concurrency of batch generation (default `1` = sequential). |
| `RATE_INTERVAL` | Minimum interval between AI calls (Default: `10s`; `0` means unlimited). **Throughput is capped by 1/`RATE_INTERVAL`, not by `MAX_CONCURRENCY`.** With the defaults `compose_comic` makes up to 84 AI calls, which is at least 14 minutes even at `10s`, so before raising it check that it still fits within the three tiers above. |
| `REQUEST_TIMEOUT` | Cap for a single external AI call (Default: `5m`). One image takes tens of seconds, so anything below `2m` logs a warning at startup. |
| `SLACK_WEBHOOK_URL` | Where completion and failure notices go. Unset disables notices. Only the worker face uses it. |

> Environment variables hold only **settings decided by the deployment target**. Values that vary per work,
> such as the manuscript, modes and models, travel in the task payload (JSON) and are recorded in `comic_state.json`.

### 2. Startup

```bash
go run .        # SERVER_ROLE is required
```

Only the faces `SERVER_ROLE` serves are assembled.

| Role | What is assembled | Exposed routes |
| --- | --- | --- |
| `web` | Submission forms, the work and character screens, enqueueing onto Cloud Tasks, Firestore for sessions | `/`, `/compose/*`, `/comic-options`, `/jobs/*`, `/characters/*`, `/auth/*` |
| `worker` | The pipeline (go-comic-kit + Vertex AI + GCS + notices) | `POST /tasks/generate` |
| `both` | Both (for local development) | All of the above |

In production one image is deployed as two Cloud Run services (`cloudbuild.yaml`).
The worker's ingress is `internal`, so only Cloud Tasks can reach it, and it runs as a different SA from the web.
The SA and IAM definitions live in the infrastructure's Terraform.

Running `go run .` with `SERVER_ROLE=both` lets you see the screens, but **Cloud Tasks cannot deliver to
localhost, so enqueued jobs never run on the worker.** Verify logic with `go test ./... -race`.

### 3. HTTP endpoints

**There is one authentication.** `auth.Protected` accepts both an OIDC Bearer token and a session, so
people and machines can call the same URLs. Only `GET /health` and `/static/*` sit outside authentication,
and they are registered regardless of role.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/health` | Health check (`/healthz` is not used, because Cloud Run's default domain treats it as a reserved path and it never reaches the container). No authentication |
| `GET` | `/static/*` | The embedded CSS / JS and Bootstrap / Bootstrap Icons under `vendor/`. No authentication. `vendor/` is `public, max-age=31536000, immutable`; the app's own assets are `public, max-age=300, must-revalidate` |
| `GET` | `/auth/login` `/auth/callback` `/auth/logout` | Google OAuth login, callback and logout |
| `GET` | `/` | Home page (shows a few recent works) |
| `GET` | `/compose` | Script generation form. Choose the script mode, art-style mode, text model, dialogue language, image ratio and cast. **The image model is chosen on the work's detail page** |
| `GET` | `/compose/design-sheet` | Standalone design-sheet form. `?character_id=` preselects a character |
| `GET` | `/comic-options` | The script modes and art-style modes (with descriptions of their use) and model lists (the head is the default) a generation job can specify, with `langs` and `aspect_ratios`, plus `keyframe_aspect_ratios` and `max_keyframe_cuts` for `compose_keyframes`, and for `compose_comic_script` and script edits the vocabularies `shots`, `prominences`, `dialogue_kinds`, `speakerless_dialogue_kinds`, `page_compositions`, `panel_aspect_ratios` and the `script_limits` (`max_tiers`, `max_tier_panels`, `max_page_panels`, `min_weight`, `max_weight`, `max_weight_ratio`, `max_chapters`, `max_panels`, `max_dialogues_per_panel`, `max_dialogue_runes`). A script mode also lists its format (`cast`, `max_chapters`, `max_panels`, `max_panels_per_page`) when it declares one. It is the allowlist at enqueue itself, the same content as the form's `<select>` |
| `POST` | `/jobs` | Enqueue a job. A form body is the screen, a JSON body a machine. `command` is `compose_comic` (when omitted) or `generate_design_sheet`, or, JSON only, `compose_keyframes` (a cut list) or `compose_comic_script` (a whole script, see "A script you wrote" below). The server mints the job ID. The JSON body is limited to 512 KiB. Accepted with `202` and `Location: /jobs/{jobID}` |
| `GET` | `/jobs` | Works (every job except standalone design sheets), newest submission first. `?page=` (20 per page). One Firestore query plus a count; no `comic_state.json` is read. Works that are `queued` / `running` / `failed` are listed too, with `state`; one without a title yet shows its job ID. Browsers get the list page, `Accept: application/json` gets `items` and the paging fields. `?kind=keyframes` lists the keyframe sets instead (`compose_keyframes`); any other `kind` is a 400 |
| `GET` | `/jobs/{jobID}` | One job, at the same URL from enqueue to delete. Browsers get the detail page (panel and page generation buttons, the script tab, individual regeneration); a keyframe set gets its own page instead, one card per cut with its cut ID, shot, setting, `visual_anchor` and characters, sized to the set's ratio. JSON gets the progress and, when the state can be read, the contents of `comic_state.json` under `comic`, plus `page_composition` (`model` / `layout`) and `slot_aspect_ratios` (panel ID → the ratio the panel is drawn at because its page has a recorded layout). Design-sheet jobs get the progress only |
| `DELETE` | `/jobs/{jobID}` | Delete all artifacts and the job's progress document together (`204`). The screen's delete button also sends DELETE via fetch |
| `GET` | `/jobs/{jobID}/script` | Returns only the editable part of the script (chapter headings and each panel's dialogue). No generation records or prompts |
| `GET` | `/jobs/{jobID}/panels` | JSON only, for machines (a video pipeline): every panel in script order — `panel_id`, `source_id` (the cut ID of a keyframe), `chapter_id`, `image_uri` (`gs://`) and `image_url` (`/jobs/{jobID}/images/...`, a redirect to a signed URL; both empty until drawn), `aspect_ratio` (as requested, else the work's), `slot_aspect_ratio` (the ratio its slot on the page asks for, when the page has a recorded layout), `image_size`, `shot`, `characters` (`character_id`, `prominence`) and `lyrics` — each sung line (`kind: "lyric"`) as `{"text", "line_index"}`, where `line_index` is the zero-based line of the manuscript with the same text after trimming, or `null`. The top level has `job_id`, `title`, `purpose` (`comic` / `keyframes`), `aspect_ratio`, `page_composition` and `manuscript`: `kept`, `none` (a URL source, a keyframe set or an older work: every index is `null`) or `unreadable` |
| `PUT` | `/jobs/{jobID}/script` | Save the script. Only the dialogue's text, speaker and kind, and each panel's `feature` (大ゴマ) mark can be replaced (an omitted `feature` keeps the mark). A moved mark has its pages planned again: `layout` reports `pages`, `redraw_panels` (drawn panels whose slot now wants another ratio: `panel_id`, `drawn_at`, `slot_ratio`; redraw them with `regenerate_panel`) and `squeezed_features` (marks that still share a tier), and the pages join `affected_pages`; **adding, removing or reordering panels is rejected.** The pages to recompose are returned in `affected_pages`. On a work laid out in code (`page_composition: layout`) the composed ones among them are lettered again right away: `reletter_pages` is queued on the job and reported as `relettering` (`{"pages": [...]}`, plus `error` when it could not be queued). `409` while the job is `queued` / `running` |
| `POST` | `/jobs/{jobID}/regenerate` | Enqueue a regeneration job (a `command` other than `compose_comic`, and its parameters). The URL's `job_id` is used and the body's value is ignored. `202` and `Location` |
| `POST` | `/jobs/{jobID}/duplicate` | Copy a work into a new job for another language (JSON `{"lang": "en"}`, optionally `"page_composition"`; empty keeps the source's). The script and the panel images are copied; the pages are not. `404` when the work does not exist, `409` while it is `queued` / `running`. `202` and `Location` of the copy |
| `GET` | `/jobs/{jobID}/images/*` | Redirect (302) to a signed URL of a panel or page image |
| `GET` | `/characters` | Character list. Browsers get thumbnails of the master reference images; JSON gets id, name and reference_url (image URLs stay `gs://`) |
| `GET` | `/characters/{characterID}` | Character detail. Browsers get the master reference images per size / aspect ratio, the looks (how the character is dressed for a particular work, each with the `id@look` a request names and the visual cues it drops and adds), the supplementary sheets by kind (expressions / separate costume / props, with unregistered kinds marked) and the latest 12 design-sheet generations; JSON gets `sheets` (kind → gs:// URI), `looks` (each with its `id`, images as gs:// URIs, `drop_cues` and `add_cues`) and the whole generation history (newest first) |
| `GET` | `/characters/{characterID}/design-sheets` | The whole design-sheet generation history (newest first, with delete buttons) |
| `DELETE` | `/characters/{characterID}/design-sheets/{jobID}` | Delete one design-sheet generation record. For a standalone job the state is deleted too; for a comic job only the reference inside the state is removed |
| `GET` | `/characters/images/*` | Redirect to a signed URL of a design-sheet history image |
| `GET` | `/characters/reference/*` | Redirect to a signed URL of a character's master reference image |
| `POST` | `/tasks/generate` | The Cloud Tasks-only worker. A request that fails OIDC verification gets 401; with `SERVER_ROLE=web` **the route is not registered at all**, so 404 |

**One resource, one route.** The representation is decided by `Accept`: send `application/json` and you get
JSON, send a browser's `Accept` and you get a page. Paths follow the URL naming convention in public-docs.

**Methods with side effects need a CSRF token.** Forms send it in the hidden `csrf_token` field and the
screen's JS in the `X-CSRF-Token` header. Machines authenticated with an OIDC Bearer token skip this check;
instead, callers are restricted by `ALLOWED_M2M_SERVICE_ACCOUNTS`.

Validation of the script mode, art-style mode, models, language, ratio and cast (a value not listed by `GET /comic-options`, or a character that is not registered, is a 400)
goes through the same function for the screen and the API.

**Generating from the screen**

1. Submit the manuscript at `/compose`, choose the script mode, art-style mode and text model, and press "台本を生成" (generate script).
   **This form makes only the chapters and the name** (`stop_after_script` is always set).
2. Check the script at `/jobs/{jobID}`, then **choose the image model and press "コマを生成" (generate panels)**. You can start with the
   whole work or, from a chapter card, with a single chapter. If it fails midway, "続きのコマを生成" (generate remaining panels) fills in only what is missing.
3. Once the panels are all there, the button in the same place changes to "ページを合成" (compose pages).
4. Fix individual panels and pages you do not like from the detail page. Shuffle (`bi-shuffle`) draws the
   panel again and the pencil (`bi-pencil`) makes a partial edit by instruction (it takes the generated image as input, so it is
   not shown for panels not yet generated). "台本を再生成" (regenerate script) on a chapter heading remakes only that chapter's name
   (its panels have to be remade).
5. Touch up dialogue in the "台本" (script) tab. Saving returns the page numbers that need recomposing, so
   remake those pages with "ページを合成".
6. For another language, press "en 版を作る" (make the en edition) on the detail page. It copies the script and the
   panels into a new work. Translate the dialogue in the copy's "台本" tab, then press "ページを合成": the panels
   carry no text, so they are not drawn again.

### 4. Task payload

Tasks received by the worker branch on `command`. Each command takes the form "load the state →
run the go-comic-kit operation → save the state", and `render_comic` skips panels and pages already generated.

| `command` | What it does | Required fields |
| --- | --- | --- |
| `compose_comic` | Chapters → each chapter's script → every panel → every page. `stop_after_script` stops after the script. Design sheets are not included | `source_url` or `source_text` |
| `render_comic` | Generates only the panels and pages not yet generated. It is both the continuation after checking the script and the resume after a failure or cutoff. `chapter_id` narrows it to that chapter, `stop_after_panels` to panels only | `job_id` |
| `regenerate_chapter_script` | Remakes one chapter's script (the following panels and pages are regenerated separately) | `job_id`, `chapter_id` |
| `generate_design_sheet` | Generates a character design sheet | `character_ids` |
| `regenerate_panel` | Generates / regenerates one panel | `job_id`, `panel_id` |
| `regenerate_page` | Composes / recomposes one page | `job_id`, `page` |
| `duplicate_comic` | Copies another work's script and panel images into this job, without its pages, and records `lang` on the copy. Nothing is generated | `job_id`, `source_job_id` |
| `compose_keyframes` | Imports a cut list as a keyframe set (one standalone still per cut, no script, no pages), then draws every cut. `regenerate_panel` redoes one cut; `render_comic` fills in cuts a failed run left out and composes no pages | `cuts` |
| `reletter_pages` | Composes pages of a work laid out in code (`page_composition: layout`) again so edited dialogue reaches them. No image is generated. Refused on a model-composed work (use `regenerate_page`) | `job_id` (`pages`, empty: every composed page) |
| `compose_comic_script` | Imports a script you wrote whole (chapters, pages, tier layouts, panels, dialogue) without generating any text, then draws every panel and composes every page. `stop_after_script` stops after the import. `regenerate_chapter_script` is refused on such a work | `script` |

| Field | Description |
| --- | --- |
| `command` | One of the ten above. `POST /jobs` accepts `compose_comic` (may be omitted), `generate_design_sheet`, `compose_keyframes` and `compose_comic_script`; `POST /jobs/{jobID}/duplicate` builds `duplicate_comic`; `POST /jobs/{jobID}/regenerate` accepts the rest. |
| `job_id` | The job's identifier. For `POST /jobs` the server mints it; for `regenerate` the URL's is used. It also decides where the artifacts go. |
| `source_url` / `source_text` | The manuscript for `compose_comic`. Exactly one of them. |
| `script_mode` / `style_mode` | The script mode (`.md` files in `assets/prompts/outline` and `chapter`; the file name is the mode name) and the art-style mode (`assets/prompts/styles.json`). Listed by `GET /comic-options`. |
| `lang` | The language the dialogue is written and lettered in for `compose_comic` and `duplicate_comic`: `ja` (read right to left; the default — lettered vertically by the model on `model` pages, horizontally on `layout` pages) or `en` (horizontal, read left to right). Recorded on the work. |
| `panel_count` (comic) | The exact number of panels each chapter of a `compose_comic` work is written with. 0 or empty lets the script decide. Above the script mode's `max_panels` (go-comic-kit's 8 for a mode that declares none) is a 400. Recorded on the work, so a regenerated chapter has as many. |
| `aspect_ratio` (comic) | The ratio of a `compose_comic` work's panels and pages: `3:4` / `9:16` / `1:1`. Empty means `IMAGE_ASPECT_RATIO`. Recorded on the work, so later jobs draw at the same ratio. |
| `character_ids` (comic) | The cast of a `compose_comic` work: the only characters its script may use. Empty means the script mode's own `cast`, or every character when the mode declares none. Wherever a job takes a character ID, `id@look` names a character wearing one of her `looks` (go-character-kit). |
| `source_job_id` | The work `duplicate_comic` copies from. |
| `page_composition` | How a work's pages are composed, recorded on it: `layout` (laid out and lettered in code, no AI call; the default of `compose_comic` and `compose_comic_script` since 2026-12-07) or `model` (the image model draws each page from the panels and letters it; a work with none recorded is this). `compose_comic` (JSON), `compose_comic_script` and `duplicate_comic` take it. |
| `pages` | The pages `reletter_pages` composes again. |
| `title`, `cuts` (keyframes) | The keyframe set's title and its cut list, in order, at most 30 cuts (`max_keyframe_cuts`; one job is one Cloud Tasks dispatch, so a longer list is split into several jobs). Each cut is `{"id", "shot", "setting", "visual_anchor", "characters"}`: `id` (required, unique, up to 64 characters) comes back as `source_id` on its panel, `visual_anchor` (required) is what the still shows, and `characters` are `{"character_id", "prominence", "emotion", "action", "position"}` (an empty `prominence` means primary). |
| `character_ids`, `aspect_ratio` (keyframes) | The cast of a keyframe set (every character a cut names must be registered and, when the cast is given, in it; otherwise 400) and its ratio: `16:9` (default) / `9:16` / `1:1` / `3:4`. The JSON of `POST /jobs` also takes `style_mode`, `image_model` and `seed`. |
| `text_model` | The model that writes the script. Empty means the head of `GEMINI_MODELS`. The JSON of `POST /jobs` also accepts `image_model`, which becomes the task's `model_override`. |
| `model_override` | The model that draws panels, pages and design sheets. Empty means the head of `IMAGE_MODELS`. **It is recorded on the work at the first image generation and becomes the default from then on.** |
| `stop_after_script` / `stop_after_panels` | Stop after the script / after the panels. A `compose_comic` from the form always carries the former. |
| `chapter_id` / `panel_id` / `page` | The target chapter (`ch01`) / panel (`ch01-p03`) / page number (1-based). |
| `character_ids`, `aspect_ratio`, `layout`, `expressions`, `reference_url_override`, `visual_cues_override` | Input to `generate_design_sheet`. `aspect_ratio` defaults to `16:9`. The two overrides apply only when a single character is given. `layout` is empty (three-view turnaround), `single` (one full-body pose, a reference anchor), one of the supplementary sheets `expressions` / `outfit` / `parts`, or `portrait` (one calm front-facing head-and-shoulders face, for a video tool's face slot; not a sheet kind, so it is not curated into `sheets`), which take one character at a time; anything else is a 400. `expressions` (JSON only) replaces the standard six faces of `layout=expressions` with your own: 2 to 6 descriptions of at most 400 characters, one portrait each in reading order; with any other layout it is a 400. A character with no `reference_url` is drawn from her `visual_cues` alone (a new character's first sheet). |
| `seed` / `edit_prompt` / `prompt_override` | Generation conditions for `regenerate_panel` / `regenerate_page` / `generate_design_sheet`. `seed` is sent to the model only when given (some image models refuse it; without it the model draws a new picture), and adding `edit_prompt` makes it an edit that takes the generated image as input. |

The choices of script mode, art-style mode and models are recorded in `comic_state.json`, and **jobs run later
inherit them.** `render_comic` after checking the script, remaking a chapter's script, and regenerating panels and pages
all use the recorded choices, so one work never switches to a different model or art style midway.

```json
{
  "command": "compose_comic",
  "source_url": "https://example.com/story",
  "script_mode": "song_story",
  "style_mode": "default",
  "text_model": "<one of GEMINI_MODELS>",
  "image_model": "<one of IMAGE_MODELS>",
  "stop_after_script": true
}
```

```json
{
  "command": "regenerate_panel",
  "panel_id": "ch01-p03",
  "edit_prompt": "make the expression a smile"
}
```

**A script you wrote (`compose_comic_script`)**

An agent that writes the script itself sends it whole instead of a manuscript; no Gemini call writes anything.
Each page lists its tiers top to bottom, and each tier its panels in reading order (right to left on a Japanese
page) with relative widths; a tier's `height` is relative to the page's other tiers. Omitted (or 0) means an even share.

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

- **Limits** (all in `GET /comic-options` → `script_limits`): at most 5 tiers and 8 panels per page, 3 per tier,
  48 panels per job, 12 chapters; weights 0 or 1-100 with the largest at most 4 times the smallest within a tier
  (widths) or a page (heights); up to 3 dialogue lines per panel, 120 characters each.
- **Vocabularies** (also in `GET /comic-options`): `shot` is one of `close-up` / `medium` / `wide` / `bird's-eye`
  (or empty), `prominence` one of `primary` / `secondary` / `background`, `kind` one of `speech` / `thought` /
  `shout` / `narration` / `sfx` / `lyric`. Only `narration`, `sfx` and `lyric` may have no `speaker_id`.
- Panel IDs are yours (unique, up to 64 characters) and come back as `source_id`; the panels themselves get
  `ch01-p01` … as in any work. Every character named in a panel or as a speaker must be registered and, when
  `character_ids` is given, in it. Anything else is a 400 naming the panel.
- Every panel is drawn at the accepted ratio nearest its slot (`slot_aspect_ratio`), so placing it on the page
  crops very little. A generated work gets its layouts planned the same way when a chapter is written.
- The body also takes `description`, `style_mode`, `image_model`, `page_composition` (see below), `stop_after_script`
  and `source_text` (a manuscript kept only as a record, for `/panels`' `line_index`).
- The script's dialogue is edited afterwards with `PUT /jobs/{jobID}/script`, like any work's.

**Pages laid out in code (`page_composition: layout`)**

go-comic-kit places every drawn panel into its slot on the page (a light center crop), frames it, and letters the dialogue
itself: balloons with tails toward the speaker's side, thought clouds, shout bursts, narration boxes, sound effects, and a
a compact caption at the bottom centre for sung lines (white on a translucent dark veil). All text is set horizontally for now, on Japanese pages too; vertical setting is planned. The panel prompts ask the
model, in composition terms only, for open background in the corner where reading starts (top right on a Japanese page,
top left on an English one) and an uncluttered lower centre for sung lines, with the scene running to every edge: asked
for a strip, the model painted a blank band into the panel. Composing a page costs no AI call, so a script edit re-letters the composed pages it touched on its own, and an
edit to a page with `edit_prompt` is refused (edit its script or its panels instead). Lettering that does not fit its panel
fails the job naming the panel. The font is Noto Sans JP Bold (`assets/fonts/`, SIL Open Font License 1.1).

**GCS layout**

```
gs://{STORY_BUCKET}/
├── comics/{jobID}/                    # prefix per comic job
│   ├── comic_state.json               # MangaState (the detail page reads this)
│   ├── source.txt                     # the inline manuscript (source_text), for /panels' line_index
│   └── images/
│       ├── panel_{panelID}.png        # panel image (stable path tied to the panel ID, overwritten)
│       └── comic_page_{N}.png         # page image
├── design-jobs/{jobID}/
│   └── comic_state.json               # state of a standalone design-sheet job (images are under character/)
├── character/{tag}/{jobID}.png        # design sheet (a shared asset independent of any work)
└── character-reference/{characterID}/... # hand-prepared master reference images
```

`{tag}` is the character ID (for a composed sheet, several IDs joined), and `{jobID}` is unique per
generation call, so regenerating the same character never overwrites past results. Standalone
design-sheet jobs appear under `/characters/{characterID}`, not in the works list.
Jobs made before progress moved to Firestore still have a `comics/{jobID}/status.json`; nothing reads it
any more (see "Job progress and the works list").
Images are never served by the app directly; it 302-redirects to a signed URL.

**Job progress and the works list**

Progress lives in Firestore: database `FIRESTORE_DATABASE`, collection `ap-story`, one document per
job ID (gcp-kit's `jobstatus`). Besides the state it carries the works list's headline — `kind`
(`comic` / `design_sheet` / `keyframes`), `title`, `style_mode`, `chapter_count` / `panel_count` / `page_count` — so a list
page is one query (`kind == "comic"`, or `"keyframes"` for `?kind=keyframes`, ordered by `queued_at` descending) and one count. The title and the
counts are known only after a run; the worker writes them from the state the run ended with, on failure too.
`queued_at` is the job's first submission and is kept when later commands are queued on the same job, so
rendering a work does not move it in the list.

The query needs a composite index on the `ap-story` collection: `kind` ascending, `queued_at` descending.
It is defined in the infrastructure's Terraform; the keyframe listing uses the same index, since only the equality value differs. The Firestore emulator does not enforce indexes, so a
missing one shows only once deployed (the list answers 500).

**Backfilling jobs made before the move (one-off)**

Jobs created while progress was in `status.json` have no Firestore document and do not appear in the list
until one is created. `cmd/backfill-status` lists `comics/` and `design-jobs/`, builds the document the
service would hold from `status.json` and `comic_state.json` (`queued_at` from the creation time in the job
ID), and **creates it only when it is missing** (Firestore `Create`, so it never overwrites and is safe to
run again). It is a dry run unless `-apply` is given. It is not built into the image.

```bash
# dry run: prints one line per job (create / exists / skip / error) and a summary; writes nothing
go run ./cmd/backfill-status -project "$GCP_PROJECT_ID" -bucket "$STORY_BUCKET"
# create the missing documents
go run ./cmd/backfill-status -project "$GCP_PROJECT_ID" -bucket "$STORY_BUCKET" -apply
```

`-database` defaults to `$FIRESTORE_DATABASE` or `job-status`; `-jobs id1,id2` limits the run. It uses
Application Default Credentials, which need read access to the bucket and `roles/datastore.user` (a dry run
only reads).

---

## 🔄 Sequence diagram

```mermaid
sequenceDiagram
    autonumber
    actor User as User
    participant Web as Web face (public)
    participant Tasks as Cloud Tasks
    participant Worker as Worker face (private)
    participant Gemini as Vertex AI
    participant Store as GCS
    participant Status as Firestore (progress)
    participant Slack as Slack

    Note over User, Slack: 1. Make the script (command=compose_comic, stop_after_script)
    User->>Web: POST /jobs (manuscript, script mode, art-style mode, text model)
    Web->>Web: Mint the job ID
    Web->>Status: Record queued (headline carried over)
    Note right of Web: **Before the enqueue.** In reverse, the worker reads the previous succeeded and drops the submission
    Web->>Tasks: enqueue(Task)
    Web-->>User: 202 Accepted (Location: /jobs/{jobID})
    Tasks->>Worker: POST /tasks/generate (OIDC)
    Worker->>Status: Read progress, record running (one transaction)
    Worker->>Gemini: Chapters → each chapter's script
    Gemini-->>Worker: Chapters and panels (dialogue, composition)
    Worker->>Store: Write comic_state.json
    Note right of Worker: **No images yet**
    Worker->>Status: Record succeeded (title, style and counts from the state)
    Worker->>Slack: Completion notice (with a link to the detail page)

    Note over User, Slack: 2. Check the script, make panels and pages (command=render_comic)
    User->>Web: GET /jobs/{jobID}
    Web->>Store: Read comic_state.json
    Web-->>User: Show the script (panel count and image model picker)
    User->>Web: POST /jobs/{jobID}/regenerate (render_comic, model_override)
    Web->>Status: Record queued
    Web->>Tasks: enqueue(Task)
    Web-->>User: 202 Accepted
    Tasks->>Worker: POST /tasks/generate (OIDC)
    Worker->>Store: Read comic_state.json
    loop Each panel not yet generated (RATE_INTERVAL apart)
        Worker->>Gemini: Generate the panel image
        Worker->>Store: Write panel_{panelID}.png
    end
    Worker->>Store: Write comic_state.json
    loop Each page not yet generated
        Worker->>Gemini: Compose the page
        Worker->>Store: Write comic_page_{N}.png
    end
    Worker->>Store: Write comic_state.json
    Note right of Worker: Even on a failure midway, the state so far is saved before the failure is recorded
    Worker->>Status: Record succeeded (counts from the state)
    Worker->>Slack: Completion notice

    Note over User, Slack: 3. View and fix
    User->>Web: GET /jobs/{jobID}/images/comic_page_1.png
    Web-->>User: 302 → signed URL
    User->>Store: Fetch directly with the signed URL
    User->>Web: POST /jobs/{jobID}/regenerate (regenerate_panel + edit_prompt)
    Note right of Web: In the same order (queued → enqueue → 202), the worker redraws one panel
```

## 🌳 Project structure

```text
ap-story/
├── main.go                  # entry point (starts the server)
├── Dockerfile               # scratch image (static binary only)
├── cloudbuild.yaml          # build and deploy to the two services
├── cmd/backfill-status/     # one-off: create Firestore progress documents for jobs made before the move (not in the image)
├── assets/                  # embedded (prompts/outline and chapter *.md, prompts/styles.json, templates/*.html, static/, fonts/ for lettering)
└── internal/
    ├── config/              # loading environment variables and per-role validation
    ├── server/              # chi router, graceful shutdown
    │   └── handlers/        #   the web face (submission forms, work and character screens, script editing, image redirects)
    ├── domain/              # Task and commands, job IDs, progress, port definitions (Pipeline / TaskQueue / ComicRepository / Notifier / JobStatusStore)
    ├── app/                 # DI container
    ├── builder/             # assembling external dependencies and handlers (per role)
    ├── repository/          # reading and writing comic_state.json, the works list (Firestore query), deletion
    ├── pipeline/            # the worker itself: the Runner in pipeline.go builds the Lifecycle, planner.go picks the stage sequence from the command, and each stage is a step_*.go
    └── adapters/            # go-comic-kit Operations / Cloud Tasks / Slack / characters.json / prompts (prompts/)
```

---

## 📜 License

* This project is released under the [MIT License](https://opensource.org/licenses/MIT).
* `assets/fonts/NotoSansJP-Bold.otf` is Noto Sans JP, licensed under the SIL Open Font License 1.1 (`assets/fonts/OFL-NotoSansJP.txt`).
