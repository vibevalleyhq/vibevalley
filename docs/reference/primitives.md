# 共用的原语

由 `scripts/gen/primitives.ts` 从各地基文件夹的导出和它们文档注释的第一行写出，不手改；`vp run docs:verify` 查它是不是最新。写一个帮手之前先在这里找一找：已经有的就用，不再写一份。类型不列。

## `packages/ui/src/components`

桌面与移动端共用的 Tier 1 原子设计令牌、图标、色彩与动效

| 名字 | 文件 | 说的是 |
|---|---|---|
| `mixHexColor` | `color.ts` | Tints a `#RRGGBB` or `#RRGGBBAA` hex color at `part` (0..1) over transparent (`rgba(...)`). |
| `towardWhite` | `color.ts` | Moves a `#RRGGBB` color `part` (0..1) of the way toward pure white (`#ffffff`). |
| `hexColor` | `color.ts` | Validates a `#RRGGBB` swatch, falling back to warm parchment (`#f1e8d8`). |
| `initialOf` | `color.ts` | First uppercase character of a display name for avatar fallback badges. |
| `ICON_NAMES` | `icons.ts` | Canonical vector icon names shared across desktop (`apps/mac/ui`) and mobile (`apps/mobile`); geometry lives in `v/component/src/icon.rs`. |
| `isIconName` | `icons.ts` |  |
| `resolveIconTone` | `icons.ts` | The theme color an icon without an explicit `color` paints with: explicit `tone`, semantic fallback (`DEFAULT_ICON_TONES`), or `"ink"`. |
| `resolveIconColorHex` | `icons.ts` | Resolves an icon's hex color: explicit `color`, else the theme color of `resolveIconTone`. |
| `MOTION_DURATIONS` | `motion.ts` |  |
| `MOTION_ENTER_CLASSES` | `motion.ts` |  |
| `TACTILE_PRESS_CLASS` | `motion.ts` | Shared tactile press transition class (always gated through `motionClass`). |
| `SEMANTIC_TONES` | `tokens.ts` | Semantic design-system color tokens (light/dark adaptive, aligned with `design/tokens.json`). |
| `PAPER_TONES` | `tokens.ts` | Fixed Papertrails palette tokens defined in `theme.json#cssVars.theme`. |
| `isThemeTone` | `tokens.ts` |  |

## `packages/ui/src/widgets`

桌面与移动端共用的 Tier 2 交互原语（动作、意图与媒体源解析）

| 名字 | 文件 | 说的是 |
|---|---|---|
| `createActCore` | `act.ts` | Shared busy-counter and refusal/delivery-unknown runner for desktop and mobile. |
| `sameFormValue` | `action.ts` | Structural equality for form drafts so unchanged edits skip reactive writes and `dirty()` stays exact. |
| `createActionCore` | `action.ts` | Shared async action state machine with re-entrancy guard, `AbortSignal` propagation, and `VibeValleyApiError` formatting. |
| `createReactiveAction` | `action.ts` | Reactive async action primitive shared by desktop and mobile (`nsh` signals injected via `reactive`). |
| `createReactiveAction` | `action.ts` |  |
| `createReactiveAction` | `action.ts` |  |
| `createReactiveForm` | `action.ts` | Reactive form primitive combining `data()`, `dirty()`, `setField()`, `pending()`, `error()`, `run()`, and `reset()`. |
| `intentFaultOf` | `intent.ts` | Extracts a structured `IntentFault` from an API refusal or unexpected client error. |
| `bySeq` | `intent.ts` | A reply that carries the seq of the fold with its change (an issue moved): shown once the slice has caught up. |
| `sendReplacing` | `intent.ts` | A setting the user changes again before the first change showed (a reaction off and on, a level picked twice). |
| `normalizeIntentKind` | `intent.ts` |  |
| `createIntentRunner` | `intent.ts` | Shared state-machine runner for queued/confirming/failed write intents across desktop and mobile. |
| `attachmentResourceUri` | `media.ts` | Formats an attachment ID as its canonical `vv://attachment/<id>` resource URI. |
| `extractAttachmentIdFromSrc` | `media.ts` | Extracts an attachment ID from canonical `vv://attachment/<id>`, |
| `extractNoteAssetFromSrc` | `media.ts` | Extracts `{ noteId, path }` from canonical `vv://note/<id>/assets/<path>` or `vv://note/<id>/asset/<path>`. |
| `normalizeNoteAssetPath` | `media.ts` | Normalizes a note-relative asset/structure path (e.g. `./asset/shot.png` or `vv://note/<id>/asset/shot.png` -> `asset/shot.png`). |
| `noteFileContentToDataUri` | `media.ts` | Converts a `NoteFileContent` payload into a renderable `data:` URI when it contains image bytes or SVG markup. |
| `resolveResourceUri` | `media.ts` | Resolves canonical `vv://attachment/<id>` and `vv://note/<id>/asset[s]/<path>` URIs alongside |

## `packages/ui/src/agent`

桌面与移动端共用的 Tier 3 Agent 头像、形象与轨迹语义模型

| 名字 | 文件 | 说的是 |
|---|---|---|
| `ROLE_AVATARS` | `art.ts` |  |
| `roleAvatarUrl` | `art.ts` |  |
| `speciesPortraitUrl` | `art.ts` |  |
| `orchestratorPortraitUrl` | `art.ts` |  |
| `ownerPortraitUrl` | `art.ts` |  |
| `engineLogoUrl` | `art.ts` |  |
| `providerLogoUrl` | `art.ts` |  |
| `connectorEmblemUrl` | `art.ts` |  |
| `portraitRailDpr` | `avatar.ts` | Selects 1x/2x rail thumbnails for small avatars so lists skip decoding full-resolution masters. |
| `defaultWorkerAvatar` | `avatar.ts` | Deterministic Papertrails role avatar for a worker that has not chosen one explicitly. |
| `assignWorkerAvatars` | `avatar.ts` | Assigns distinct Papertrails avatars across a worker list by hashing each worker and probing round-robin on collisions. |
| `withDefaultWorkerAvatar` | `avatar.ts` | Preserves an explicit avatar choice, otherwise fills a deterministic Papertrails role avatar. |
| `speciesLabel` | `cast.ts` |  |
| `outfitLabel` | `cast.ts` |  |
| `swatches` | `cast.ts` |  |
| `randomLook` | `cast.ts` |  |
| `castOf` | `cast.ts` |  |
| `stagePoses` | `cast.ts` |  |
| `orchestratorLooks` | `cast.ts` |  |
| `runtimeName` | `cast.ts` | The runtime list's display label for `runtime`, falling back to its id when unlisted. |
| `stepFilters` | `trajectory.ts` |  |
| `phaseTagTone` | `trajectory.ts` | Maps a live agent session phase to a strongly-typed semantic status tag tone. |
| `trajectoryLaneNames` | `trajectory.ts` |  |
| `stepFilterLabel` | `trajectory.ts` |  |
| `isErrorStep` | `trajectory.ts` |  |
| `isToolStep` | `trajectory.ts` |  |
| `isMarkdownEvent` | `trajectory.ts` |  |
| `matchesStepFilter` | `trajectory.ts` |  |
| `stepKindOf` | `trajectory.ts` | Exhaustive strongly-typed semantic classification of one session trajectory event. |
| `stepEventIcon` | `trajectory.ts` | Exhaustive strongly-typed icon for any session trajectory event (shared by desktop & mobile). |
| `stepKindBadge` | `trajectory.ts` | Localized semantic badge label + strongly-typed `IconName` for one trajectory step. |
| `stepToneOf` | `trajectory.ts` | Strongly-typed semantic color tone for one trajectory step. |
| `stepTextOf` | `trajectory.ts` | Primary display text for one trajectory step, including formatted token usage summaries. |
| `compactTokenBadge` | `trajectory.ts` | Compact `in/out` token count badge when a step carries non-zero token usage. |
| `trajectoryStepHaystack` | `trajectory.ts` | Searchable lowercase haystack combining step label, body text, tool name, input, and output. |

## `apps/mac/ui/infra`

页面的纯地基、状态中间层与宿主适配

| 名字 | 文件 | 说的是 |
|---|---|---|
| `Root` | `Root.tsx` |  |
| `setDefaultActReporter` | `act.ts` | Installs the default refusal reporter (wired to `design/toasts` by `app/DesignHost`). |
| `reportActRefusal` | `act.ts` | Reports an action refusal through the installed host reporter. |
| `createAct` | `act.ts` | `say` tells a refusal; defaults to the installed host reporter unless a caller supplies its own. |
| `createAction` | `action.ts` | Reactive async action primitive managing `pending()`, `error()`, re-entrancy, and `AbortSignal` cleanup. |
| `createAction` | `action.ts` |  |
| `createAction` | `action.ts` |  |
| `createForm` | `action.ts` | Inertia-inspired reactive form primitive combining `data()`, `dirty()`, `setField()`, `pending()`, `error()`, `run()`, and `reset()`. |
| `agentProblemView` | `agents.ts` | Projects a typed server `AgentProblem` into display copy and its settings route when actionable. |
| `useWorkAgents` | `agents.ts` | All worker teammates on the roster (both locally dispatched and externally registered). |
| `useManagedWorkAgents` | `agents.ts` | Only locally dispatched (`managed`) worker teammates eligible for VibeValley OAR execution sessions. |
| `sortRuntimes` | `agents.ts` |  |
| `useOrchestrators` | `agents.ts` | The orchestrators' profiles, the default one first. |
| `useAgent` | `agents.ts` | A profile by its id, once the profiles are read; undefined for none or one gone. |
| `useAgentProblems` | `agents.ts` |  |
| `useWorkAgentReadiness` | `agents.ts` | Validated runtime & config readiness (from `agent.validate` + `runtime.list`) keyed by agent id for managed OAR workers. |
| `api` | `api.ts` | Calls the in-process Rust server directly through the current bridge transport. |
| `callEndpoint` | `api.ts` | Invokes a typed protocol endpoint op over the current transport, throwing `VibeValleyApiError` on refusal. |
| `reasonOf` | `api.ts` | What a refusal says, for a toast or an inline line. |
| `faultOf` | `api.ts` | The fault a refusal or connection failure carries. |
| `sha256Hex` | `api.ts` | Lowercase hex SHA-256 digest of UTF-8 `text`, computed in Rust with WebCrypto fallback for headless tests. |
| `createRequestKey` | `api.ts` | The request key of one thing the user may send again (a form's create, a button's). a new one after. |
| `background` | `api.ts` | Runs a call nobody waits on (open a URL, reveal a path): a refusal is logged, not thrown into the void. |
| `attachmentData` | `attachment.ts` | A file's bytes as attachment.create takes them: base64. |
| `decodeBase64Utf8` | `attachment.ts` | Decodes a base64 UTF-8 attachment payload back into a string. |
| `fileUrl` | `attachmentFile.ts` |  |
| `useAttachmentFile` | `attachmentFile.ts` | Where the server keeps the file (path, type), once it said. |
| `useAttachmentUrl` | `attachmentFile.ts` | The file's `file:` URL once the server said where it is. |
| `openAttachment` | `attachmentFile.ts` | Opens the attachment in the system's app for its kind (VibeValley opens it in a browser tab). |
| `playAudio` | `attachmentFile.ts` | Plays a sound file through the host (nsh has no audio on GPUI); one at a time, host.stopAudio stops it. |
| `saveFile` | `attachmentFile.ts` |  |
| `pickFile` | `attachmentFile.ts` |  |
| `uploadAudio` | `attachmentFile.ts` |  |
| `playInput` | `attachmentFile.ts` |  |
| `useInputFile` | `attachmentFile.ts` |  |
| `localPathFromUri` | `attachmentFile.ts` | Extracts an absolute local filesystem path from a POSIX path or `file:` URL. |
| `importLocalAttachment` | `attachmentFile.ts` | Imports a dropped or picked local file into CAS. |
| `ActivityContext` | `base/activity.ts` | Whether the subtree is on screen. A route the router keeps alive while another one shows provides `false`, so the |
| `useActive` | `base/activity.ts` |  |
| `isAlwaysActive` | `base/activity.ts` | True when the current reactive scope is not inside a `keepAlive` activity boundary (e.g. root `Shell`, modals, unit tests). |
| `useNow` | `base/dom.tsx` | The time, a new reading every `ms`: pooled per interval across active subscribers; a hidden kept-alive route stops subscribing. |
| `Keyed` | `base/dom.tsx` | Rebuilds its children whenever `key` changes, as a React key does: their state starts over. |
| `createSettled` | `base/dom.tsx` | The value once it has stopped changing for `ms`: what is asked of the server while someone types. |
| `variant` | `base/dom.tsx` |  |
| `createExternal` | `base/external.ts` | A store outside Solid (subscribe, get) as an accessor. it notifies when `get` returns a different value. |
| `singleLine` | `base/format.ts` | Runs of white space are one space. |
| `ago` | `base/format.ts` |  |
| `since` | `base/format.ts` |  |
| `formatDurationMs` | `base/format.ts` |  |
| `formatHumanDuration` | `base/format.ts` | Human-readable duration for conversational UI: hides sub-second timings that people |
| `tookText` | `base/format.ts` |  |
| `durationText` | `base/format.ts` | Formats a duration in seconds as `mm:ss` (or `h:mm:ss` when >= 1 hour). |
| `clockText` | `base/format.ts` | A moment's hour and minute, 24-hour (`09:05`). |
| `wallClockText` | `base/format.ts` |  |
| `numberText` | `base/format.ts` | A whole number without its .0, as the server writes ids and counts. |
| `momentText` | `base/format.ts` | A moment as a date and a time of day. |
| `shortMomentText` | `base/format.ts` | A compact timestamp: HH:MM today, M/D HH:MM earlier this year, YYYY/M/D HH:MM before that. |
| `dateClockText` | `base/format.ts` | A date + clock timestamp that always includes month/day (M/D HH:MM this year, YYYY/M/D HH:MM otherwise). |
| `yuan` | `base/format.ts` |  |
| `big` | `base/format.ts` | A large count: ten thousands in Chinese (10k units), thousands in English (12k). |
| `spentText` | `base/format.ts` |  |
| `roughSpanText` | `base/format.ts` | How long, in rough words: floored to under a minute, minutes, hours or days. Not the short span of a presence line. |
| `formatTokens` | `base/format.ts` | Formats a token count compactly (e.g. `62.4k`, `1M`). |
| `dayKeyOf` | `base/format.ts` | The local calendar day of a moment, as a bucket key (`YYYY-M-D`). |
| `dayLabel` | `base/format.ts` | A day line's words: today, yesterday, or month and day. |
| `workbenchClock` | `base/format.ts` | A 12-hour clock with its morning or afternoon word. |
| `channelTime` | `base/format.ts` | A list row's time: the clock today, yesterday, month/day this year, the full date before. |
| `isObject` | `base/guards.ts` | Not null, not an array: a record to read keys of. |
| `isObjectOrArray` | `base/guards.ts` | An object or an array. |
| `parseJsonValueObject` | `base/json.ts` | Parses `raw` as a JSON object with recursive `JsonValue` values (for `DesignJsonObject` state). |
| `asJsonObject` | `base/json.ts` | Returns a shallow plain object copy when `value` is a non-null, non-array object. |
| `parseJsonObject` | `base/json.ts` | Parses `raw` as a JSON object; returns `undefined` for blank, malformed, or non-object JSON. |
| `jsonStr` | `base/json.ts` |  |
| `jsonNum` | `base/json.ts` |  |
| `jsonBool` | `base/json.ts` |  |
| `jsonArr` | `base/json.ts` |  |
| `encodeJsonFile` | `base/json.ts` | Formats a structured document or state file as pretty-printed JSON with a trailing newline. |
| `encodePrettyJson` | `base/json.ts` | Formats a value as indented JSON for human display or clipboard copy. |
| `encodeCompactJson` | `base/json.ts` | Encodes a value as compact single-line JSON (hashes, telemetry probes, embedded widget state). |
| `escapeJsonString` | `base/json.ts` | Escapes a raw string for interpolation inside a JSON string literal without surrounding quotes. |
| `parseJsonSafe` | `base/json.ts` | Parses a JSON string without throwing. |
| `omitUndefined` | `base/omit.ts` |  |
| `isOneOf` | `base/oneOf.ts` |  |
| `applyReadline` | `base/readline.ts` | Pure Cocoa / Emacs / Readline text-editing transition over UTF-16 selection indices. |
| `inferCaretAfterEdit` | `base/readline.ts` | Computes the caret offset after a single text edit (insert/delete) by prefix/suffix diff. |
| `bindReadlineKeys` | `base/readline.ts` | Binds macOS Cocoa / Emacs readline keys (`Ctrl+A/E/B/F/P/N/K/U/W/H/D`) onto a focused multiline composer. |
| `same` | `base/same.ts` |  |
| `spelled` | `base/search.ts` | The text holds the query, ignoring case, or spells it in pinyin; query is lower case. |
| `matches` | `base/search.ts` | Every word of the query is somewhere in the texts (spelled), ignoring case; an empty query matches everything. |
| `compareStrings` | `base/search.ts` |  |
| `or` | `base/search.ts` |  |
| `createSelector` | `base/selector.ts` | Solid's `createSelector`: `isSelected(key)` is true while `source()` equals `key`, and a change of `source` wakes |
| `useInterval` | `base/timer.ts` | fn every ms for as long as the reactive owner lives, paused while a kept-alive route around it is hidden or `when` says no. |
| `useTimeout` | `base/timer.ts` | A timeout to set from a handler: setting it again replaces the one waiting, and the reactive owner's end clears it. |
| `typedMarks` | `base/typedMarks.ts` | The text with the marks just typed before the caret as the syntax they stand for. undefined when there are none. |
| `readViewport` | `base/viewport.ts` | Non-reactive point-in-time viewport read (for imperative event handlers / popup open positioning). |
| `useViewport` | `base/viewport.ts` | Activity-gated reactive viewport size. |
| `useMinWidth` | `base/viewport.ts` | Threshold-memoized width check (`width >= minPx`), frozen while hidden in `keepAlive`. |
| `useWidthBelow` | `base/viewport.ts` | Threshold-memoized width check (`width < maxPx`), frozen while hidden in `keepAlive`. |
| `useHeightBelow` | `base/viewport.ts` | Threshold-memoized height check (`height < maxPx`), frozen while hidden in `keepAlive`. |
| `call` | `bridge.ts` | One op by name, answered by the server or the shell. Never rejects for a refusal: that is an envelope with a non-zero |
| `deadline` | `bridge.ts` | A signal that aborts after `ms`: for an op that must answer in time (the shell's update check, a capture). |
| `watchSlice` | `bridge.ts` | A listener joining an active topic gets the newest cached frame at once. |
| `frame` | `bridge.ts` | The shell's frame `name` (reactive), typed by the generated `HostFrameTypes`; `null` until the first one comes. |
| `onHostEvent` | `bridge.ts` | Each event `name` the shell sends this view, typed by the generated `HostEventTypes`. Returns how to stop. |
| `onNativeEvent` | `bridge.ts` | Subscribes to a native GPUI surface push event (e.g. Dolly playback or sheet frame events). |
| `callNative` | `bridge.ts` | Invokes a native GPUI surface RPC handler registered on `HostChannel` (e.g. Dolly playback). |
| `sliceFrame` | `bridge.ts` | Reactive slice reader: the bridge is trusted, so a frame is typed as it comes. |
| `frameRev` | `bridge.ts` | The frame's revision (reactive): goes up by one per frame this view received. |
| `onLive` | `bridge.ts` | Every LiveEvent from now on. Returns how to stop listening. |
| `subscribe` | `bridge.ts` | One of api.ts's subscriptions (`channel.follow`, ...). `ended` gets `null` when the server ended it, |
| `act` | `bridge.ts` | Intent for the shell (VibeValley's own panels): open a file, stage, switch project... |
| `viewName` | `bridge.ts` | Which surface this view shows (set by Rust before the bundle loads). |
| `useBridge` | `bridged.ts` |  |
| `followed` | `channelFollow.ts` | Shared live message store for followed channels and single thread roots. |
| `useFollowed` | `channelFollow.ts` | A channel's messages while it is shown; empty with none. |
| `useMessage` | `channelFollow.ts` | A message by its place (a thread's parent) while it is shown. |
| `defaultOf` | `channelMeta.ts` | The channel words go to when none is named. |
| `channelOf` | `channelMeta.ts` | A channel by its id; none when no id is given. |
| `channelName` | `channelMeta.ts` | Display name of a channel (title for direct messages, name or title otherwise). |
| `channelLabel` | `channelMeta.ts` | Prefixed channel label (`#name` for channels/threads, title for direct messages). |
| `topsOf` | `channelMeta.ts` | The open named channels, in the sidebar order the collab slice sends them in. |
| `formatDictateElapsed` | `dictation.ts` | Minutes and seconds since dictation started, as the recording timer shows it. |
| `joinDictated` | `dictation.ts` | What has been heard so far: the settled words, then the words still being recognized. |
| `spliceDictated` | `dictation.ts` | The text with the dictated words put between `before` and `after`, and the caret right after them. |
| `createDictation` | `dictation.ts` | Dictation into one text box through the host's speech recognition; polls it while active and stops when the owner ends. |
| `walkBlocks` | `docBlocks.ts` | Visits every `DocBlock` in pre-order, parents before their `children`. |
| `mapBlocks` | `docBlocks.ts` | Transforms every `DocBlock` bottom-up through `children`, copying only the branches whose blocks change. |
| `findBlockById` | `docBlocks.ts` | Finds the first `DocBlock` matching `id` anywhere in the block tree. |
| `collectBlockIds` | `docBlocks.ts` | Collects every `DocBlock.id` across the block tree. |
| `fixtureTransport` | `fixtures.ts` | A link served from memory, as the bridge would serve it. `subscriptions`: the events each subscription (by name) |
| `useForm` | `form.ts` |  |
| `createForm` | `form/form.ts` |  |
| `formIssues` | `form/issues.ts` | Zod's issues as the form tells them; read with `reportInput`, so a missing key is told apart from a wrong type. The |
| `at` | `form/paths.ts` |  |
| `at` | `form/paths.ts` |  |
| `replace` | `form/paths.ts` |  |
| `replace` | `form/paths.ts` |  |
| `immutable` | `form/paths.ts` |  |
| `slices` | `frame.ts` |  |
| `SlicesContext` | `frame.ts` |  |
| `createSlices` | `frame.ts` | Per-slice reactive signals backed by `source`; each slice subscribes lazily on first use. |
| `useBoardSlice` | `frame.ts` |  |
| `useSessionsSlice` | `frame.ts` |  |
| `useCollabSlice` | `frame.ts` |  |
| `useInboxSlice` | `frame.ts` |  |
| `useOpsSlice` | `frame.ts` |  |
| `useFarmSlice` | `frame.ts` |  |
| `useLink` | `frame.ts` |  |
| `useRailFrame` | `frame.ts` | Activity-gated typed host shell frames (`rail`, `files`, `git`, `palette`). |
| `useFilesFrame` | `frame.ts` |  |
| `useGitFrame` | `frame.ts` |  |
| `usePaletteFrame` | `frame.ts` |  |
| `useRefreshSlice` | `frame.ts` |  |
| `useIssuesMap` | `frame.ts` |  |
| `useSessionsMap` | `frame.ts` |  |
| `useSession` | `frame.ts` |  |
| `useIssue` | `frame.ts` |  |
| `useThreadOwner` | `frame.ts` |  |
| `orchestratorMood` | `frame.ts` |  |
| `subscribeLive` | `frame.ts` | Listens to the live events; returns how to stop. Invokes `connected` on link reconnects or transport swaps (not redundantly on initial subscribe). |
| `followChannel` | `gateway.ts` |  |
| `followNote` | `gateway.ts` | A note directory's file changes after this seq, then each committed batch from now on. |
| `followSuggestions` | `gateway.ts` | A note's suggestions as they now are, then the whole list after each change. |
| `followNotePresence` | `gateway.ts` | A note's ephemeral live presence peers as a snapshot, then incremental upserts and removals. |
| `clampUpdatePercent` | `host.ts` | Clamps an update download percentage to a whole number between 0 and 100. |
| `formatUpdateTransfer` | `host.ts` | Formats downloaded/total bytes and transfer speed for the update progress UI. |
| `currentHost` | `host.ts` |  |
| `farmCallsSchema` | `hostParams.ts` |  |
| `readHostParams` | `hostParams.ts` |  |
| `readHostLocale` | `hostParams.ts` |  |
| `readHostMotion` | `hostParams.ts` |  |
| `readConnectionMode` | `hostParams.ts` |  |
| `readHostViewName` | `hostParams.ts` |  |
| `hasHostView` | `hostParams.ts` |  |
| `readChatPaneParams` | `hostParams.ts` |  |
| `readFarmFormParams` | `hostParams.ts` |  |
| `readFarmPhoneParams` | `hostParams.ts` |  |
| `readDevToolsParams` | `hostParams.ts` |  |
| `newIssueTitle` | `issueActions.ts` | Default placeholder title used when creating an untitled issue draft. |
| `actionOf` | `issueActions.ts` | Looks up the stage action descriptor matching an `IssueAct` on an issue. |
| `perform` | `issueActions.ts` | An action sent once, without an overlay (the farm's bed tools, which play their effect after it). |
| `approveShownChanges` | `issueActions.ts` | Approves the currently inspected diff revision for a change-delivering top-level issue. |
| `useIssueChanges` | `issueActions.ts` | What completing the issue would merge; read only while it is shown. |
| `createWriteKey` | `issueActions.ts` | The request key of the issue a box writes: the same words written again after a failure (a lost reply) are the same issue, made once. |
| `writeIssue` | `issueActions.ts` | The plus: an issue made at once in the backlog. With words, they are its title and its draft starts from them. |
| `libraryQuery` | `libraryQuery.ts` | The items whose names hold text, in the order sort names; the rail filters and counts them on the page. |
| `useLiveVoice` | `liveVoice.ts` | Shared MOSS Live voice call controller used by WhiteboardMeetingBar, NativeCall, and FarmPhone. |
| `retryRead` | `query.ts` |  |
| `refetchOnRelink` | `query.ts` |  |
| `agentsQuery` | `query.ts` |  |
| `providerVoicesQuery` | `query.ts` |  |
| `providerQuery` | `query.ts` |  |
| `settingsQuery` | `query.ts` |  |
| `runtimesQuery` | `query.ts` |  |
| `repoLanguagesQuery` | `query.ts` |  |
| `repoActivityQuery` | `query.ts` |  |
| `notesListQuery` | `query.ts` |  |
| `sessionsListQuery` | `query.ts` |  |
| `hostAssetsDirQuery` | `query.ts` |  |
| `hostCodeCommitFilesQuery` | `query.ts` |  |
| `hostAppletsQuery` | `query.ts` |  |
| `sessionEventsQuery` | `query.ts` |  |
| `sessionApprovalsQuery` | `query.ts` |  |
| `settingValidateQuery` | `query.ts` |  |
| `issueRetroQuery` | `query.ts` |  |
| `issueDigestQuery` | `query.ts` |  |
| `issueTriageQuery` | `query.ts` |  |
| `issueCommentsQuery` | `query.ts` |  |
| `issueGithubListQuery` | `query.ts` |  |
| `issueHistoryListQuery` | `query.ts` |  |
| `issueTimelineQuery` | `query.ts` |  |
| `issueRunsQuery` | `query.ts` |  |
| `debugTimelineListQuery` | `query.ts` |  |
| `runtimeMcpListQuery` | `query.ts` |  |
| `runtimeMcpServerListQuery` | `query.ts` |  |
| `githubGetQuery` | `query.ts` |  |
| `memoryListQuery` | `query.ts` |  |
| `memoryRecallQuery` | `query.ts` |  |
| `skillsListQuery` | `query.ts` |  |
| `machinesListQuery` | `query.ts` |  |
| `noteGetQuery` | `query.ts` |  |
| `noteDocViewQuery` | `query.ts` |  |
| `entityLinksListQuery` | `query.ts` |  |
| `noteBaseViewQuery` | `query.ts` |  |
| `noteMediaFileQuery` | `query.ts` |  |
| `useAgents` | `query.ts` |  |
| `useAgentTemplates` | `query.ts` |  |
| `useRepos` | `query.ts` |  |
| `useSettings` | `query.ts` |  |
| `useRuntimes` | `query.ts` |  |
| `useAgentsMap` | `query.ts` | Shared WeakMap-cached `id -> Agent` index across all callers for the same query array reference. |
| `useRuntimesMap` | `query.ts` | Shared WeakMap-cached `id -> RuntimeInfo` index across all callers for the same query array reference. |
| `deepEqual` | `query/cache.ts` | Fast structural equality with early exit and zero JSON string allocation on query settlement. |
| `defineQuery` | `query/cache.ts` | A query over a typed fetch (`api.*`): the answer is already in its type, so nothing decodes it again. |
| `createQueryClient` | `query/cache.ts` |  |
| `defineEndpointQuery` | `query/endpoint.ts` | Defines a typed query bound to a generated protocol op, deriving its cache key and resource tags automatically. |
| `keyedQuery` | `query/endpoint.ts` | Appends reactive revision/version tokens to a typed endpoint query descriptor without bypassing contract tags. |
| `endpointQuery` | `query/endpoint.ts` | Shared singleton query descriptor factory for `op`, preventing conflicting definitions across components. |
| `useEndpointQuery` | `query/endpoint.ts` | Reactive query hook bound directly to a protocol op with automatic cache key and resource-tag wiring. |
| `mutateEndpoint` | `query/endpoint.ts` | Executes a typed protocol write op and invalidates all affected resource tags after commit. |
| `useEndpointMutation` | `query/endpoint.ts` | Reactive mutation hook bound to a protocol op with offline guard, refusal reporting, and automatic resource-tag invalidation. |
| `useQueryClient` | `query/solid.tsx` | The client of the nearest QueryProvider, else one for the whole app. |
| `QueryProvider` | `query/solid.tsx` |  |
| `useQuery` | `query/solid.tsx` |  |
| `ready` | `query/solid.tsx` |  |
| `fixOf` | `readiness.ts` | What a feature lacks, in words, and the settings page that fixes it (SettingsStatus.readiness says what lacks). |
| `fixHrefOf` | `readiness.ts` | Settings route for an optional typed remediation target, or undefined when none applies. |
| `sortRepos` | `repos.ts` | Newest commit first, then by name. |
| `number` | `repos.ts` | As toLocaleString('zh-CN') writes it: 「12,345」. |
| `percent` | `repos.ts` | Formats a 0..1 share as a compact percentage string. |
| `languageShares` | `repos.ts` | By label, aliases merged, most lines first; past `top`, the rest is one Other (one leftover keeps its name). |
| `richNative` | `rich.ts` |  |
| `coreBridge` | `rich.ts` | Returns the synchronous Rust `VvCore` native bridge (or test override in headless tests). |
| `plainText` | `rich.ts` | Markdown read as plain words on one line, by Rust; a host without `VvCore` (headless tests) gets the text on one line. |
| `githubRepositoryName` | `rich.ts` | The repository name of a GitHub home URL the user typed, by Rust; none for anything else or without `VvCore`. |
| `wikilinkSegments` | `rich.ts` | Cuts `text` at wikilinks via Rust (`VvCore.wikilinkSegments`); headless tests without `VvCore` keep text whole. |
| `parseInlineSpans` | `rich.ts` | Parses inline Markdown into structured spans via Rust (`VvCore.parseInlineSpans`); undefined when `VvCore` is absent (headless tests). |
| `docListOrdinals` | `rich.ts` | Each sibling's number in a numbered list, counted by Rust (`VvCore.docListOrdinals`); 0 for a block that is not numbered. |
| `imageDiffMask` | `rich.ts` | The difference mask of a before and an after screenshot, computed by Rust off the UI thread (`VvRichExport.imageDiffMask`); none without it. |
| `setCoreBridgeForTest` | `rich.ts` | Installs a synchronous `VvCore` stub for headless `nsh test` runs; returns a cleanup callback. |
| `nativeDocTableComponent` | `rich.ts` | Returns the native Rust `VvDocTable` component when `vibevalley/rich` is available, else undefined (headless tests). |
| `nativeTimelineComponent` | `rich.ts` | Returns the native Rust `VvTimeline` component when `vibevalley/rich` is available, else undefined (headless tests). |
| `nativeTrajectoryComponent` | `rich.ts` | Returns the native Rust `VvTrajectory` component when `vibevalley/rich` is available, else undefined (headless tests). |
| `nativeMotionStageComponent` | `rich.ts` | Returns the native Rust `VvMotionStage` component backed by `v-dolly` (zero WebView/HTML). |
| `inspectDolly` | `rich.ts` | Validates and inspects a Dolly scene source via pure-Rust `v-dolly`. |
| `installNativeI18n` | `rich.ts` | Routes `@vibevalley/i18n` through native Rust `VvI18n` when the host registers it. |
| `appHistory` | `router/context.tsx` | The one history of the app's page, for code outside the tree (the host's "open this route"). |
| `useRouter` | `router/context.tsx` |  |
| `Router` | `router/context.tsx` |  |
| `ScopedRouter` | `router/context.tsx` | The router as seen from a subtree that reads `location` instead of the app's: a route kept alive while hidden |
| `useLocation` | `router/context.tsx` |  |
| `useParams` | `router/context.tsx` |  |
| `useSearchValues` | `router/context.tsx` |  |
| `useSearch` | `router/context.tsx` |  |
| `useSearchParams` | `router/context.tsx` |  |
| `internalUrl` | `router/history.ts` |  |
| `linkHref` | `router/history.ts` |  |
| `memoryHistory` | `router/history.ts` |  |
| `updateSearch` | `router/history.ts` |  |
| `emptyKeepAlive` | `router/keepAlive.ts` |  |
| `showKept` | `router/keepAlive.ts` | Shows `key`: it becomes the newest, and once more than `max` are kept the least recently shown ones are dropped. |
| `Link` | `router/link.tsx` |  |
| `NavLink` | `router/link.tsx` |  |
| `Navigate` | `router/link.tsx` |  |
| `pathSegments` | `router/matching.ts` |  |
| `route` | `router/matching.ts` |  |
| `route` | `router/matching.ts` |  |
| `route` | `router/matching.ts` |  |
| `compareRoutes` | `router/matching.ts` |  |
| `ambiguousRoutes` | `router/matching.ts` |  |
| `useMatches` | `router/routes.tsx` |  |
| `Routes` | `router/routes.tsx` |  |
| `Outlet` | `router/routes.tsx` | The matched route at this depth. With `keepAlive`, the last `keepAlive` routes shown whose `meta.keepAlive` is |
| `attemptCodec` | `router/search.ts` | A decode or an encode, or undefined when it fails; a Schema that decodes asynchronously never admits a value. |
| `searchParam` | `router/search.ts` | One value of a search key, read with `schema`: a key given twice does not decode. |
| `search` | `router/search.ts` |  |
| `useSaveSettings` | `settings.ts` | Saves, and the settings the server answers with are the cached ones from then on. |
| `useUpdates` | `settings.ts` | The desktop's own update as it is now and as it changes (Host.update); undefined where the host is not updated from |
| `createSignal` | `solid.ts` |  |
| `createSignal` | `solid.ts` |  |
| `createSignal` | `solid.ts` |  |
| `createMemo` | `solid.ts` |  |
| `createEffect` | `solid.ts` | Solid 2's split effect: `compute` is tracked, `apply(value, prev)` runs |
| `onSettled` | `solid.ts` | Runs once the owner has mounted; its returned function runs when the owner goes. |
| `onCleanup` | `solid.ts` |  |
| `untrack` | `solid.ts` |  |
| `createContext` | `solid.ts` |  |
| `useContext` | `solid.ts` | An nsh context is its own accessor. |
| `getOwner` | `solid.ts` | nsh has no owner handle; callers only test it for presence. |
| `SOUNDS` | `sound.ts` | Named UI and farm sound effects supported by the native audio engine. |
| `playSound` | `sound.ts` | Plays a sound unless muted; stays silent when no host is attached. |
| `atom` | `state/atom.ts` |  |
| `Registry` | `state/atom.ts` | Where atoms' values live: the page's one, or a test's or a story's own. |
| `pageRegistry` | `state/atom.ts` | The page's one registry. |
| `RegistryContext` | `state/atom.ts` | Every atom's value lives in one registry for the page; the page's own unless a test or a story gives another. |
| `useRegistry` | `state/atom.ts` |  |
| `useAtom` | `state/atom.ts` | An atom's value as an accessor: subscribed while the component lives, never suspending. |
| `onPage` | `state/atom.ts` | The atom held for the registry's life, built and subscribed lazily on first access rather than at module import. |
| `defineAtom` | `state/atom.ts` | A value of the page's that lasts until it closes (a dialog the shell and a page both open, the farm's overlays). |
| `linkIn` | `state/atom.ts` | Whether the stream link is up now, read from its source: subscribing would open and close a slice stream. |
| `sliceIn` | `state/atom.ts` | The registry's latest value for one slice kind. |
| `subscribeSlice` | `state/atom.ts` | Re-subscribes when a test swaps the registry's source, emitting its current value at once. |
| `subscribeLink` | `state/atom.ts` | Re-subscribes when a test swaps the registry's source, emitting the current link at once. |
| `useLatest` | `state/atom.ts` | The answer to the newest `key()` while the component lives; undefined while there is nothing to ask. |
| `noteTypeLabel` | `state/contentNav.ts` |  |
| `contentSidebarOpen` | `state/contentNav.ts` |  |
| `contentBrowseBucket` | `state/contentNav.ts` |  |
| `activeNoteType` | `state/contentNav.ts` |  |
| `contentPresenting` | `state/contentNav.ts` |  |
| `contentFocusMediaId` | `state/contentNav.ts` |  |
| `templatePickerState` | `state/contentNav.ts` |  |
| `contentSearchOpen` | `state/contentNav.ts` |  |
| `templatePickerContextFor` | `state/contentNav.ts` |  |
| `pinnedKeys` | `state/contentNav.ts` |  |
| `isPinned` | `state/contentNav.ts` |  |
| `togglePinned` | `state/contentNav.ts` |  |
| `openTemplatePicker` | `state/contentNav.ts` |  |
| `closeTemplatePicker` | `state/contentNav.ts` |  |
| `openContentSearch` | `state/contentNav.ts` |  |
| `closeContentSearch` | `state/contentNav.ts` |  |
| `recordContentPath` | `state/contentNav.ts` |  |
| `safeLastContentPath` | `state/contentNav.ts` |  |
| `noteFacetOf` | `state/contentNav.ts` |  |
| `mediaKindOf` | `state/contentNav.ts` |  |
| `countContentHub` | `state/contentNav.ts` | Single count formula shared by `ContentSidebar` badges and `LibraryPage` bucket views. |
| `countForBucket` | `state/contentNav.ts` |  |
| `defineIntent` | `state/intent.ts` |  |
| `defineIntent` | `state/intent.ts` |  |
| `defineIntent` | `state/intent.ts` |  |
| `useIntentRunner` | `state/intent.ts` | A type's intents in the page's registry, for a caller that only starts them (no list to watch). |
| `useIntents` | `state/intent.ts` | A type's intents in the page's registry, with the list as an accessor. |
| `pendingNewIssue` | `state/issueDraft.ts` | Prefilled issue draft handed off from a channel message when promoting to an issue. |
| `ScaleValues` | `state/prefs.ts` | The workbench's size, in percent; the farm keeps its own whole-number scaling. |
| `StartValues` | `state/prefs.ts` | Where / opens. |
| `prefsNow` | `state/prefs.ts` | The choices now; read in a computation or a component, it follows them. |
| `setTheme` | `state/prefs.ts` |  |
| `setScale` | `state/prefs.ts` |  |
| `setStart` | `state/prefs.ts` |  |
| `setLibraryTile` | `state/prefs.ts` |  |
| `setWidth` | `state/prefs.ts` | A pane's width; none puts it back to its default. |
| `rememberPick` | `state/prefs.ts` | Who and where an issue was given to, for the next quick add and the farm's next job: "" for no one is the orchestrator's. |
| `usePrefs` | `state/prefs.ts` | One of the choices, following it. |
| `sessionActivityAt` | `state/sessionStatus.ts` |  |
| `sessionStatusBadge` | `state/sessionStatus.ts` |  |
| `sessionStatusLabel` | `state/sessionStatus.ts` |  |
| `createPersistentStorage` | `state/storage.ts` | Synchronous `localStorage`-compatible cache hydrated asynchronously at boot |
| `setActiveStorageHydrated` | `state/storage.ts` |  |
| `isStorageHydrated` | `state/storage.ts` | Reactive flag that turns `true` once boot hydration from native `Storage` settles. |
| `defineStored` | `state/stored.ts` | A choice kept on this machine, read and set as the page's value; `name` is unique across the page. |
| `orFallback` | `state/stored.ts` | A field of a stored struct that reads as `fallback` when it is missing or does not decode, so one bad field does not throw away the others. |
| `voiceHudOpen` | `state/voiceHud.ts` | Global floating voice trajectory HUD open state. |
| `voiceHudState` | `state/voiceHud.ts` | Latest live voice snapshot observed globally across all surfaces. |
| `openVoiceHud` | `state/voiceHud.ts` |  |
| `closeVoiceHud` | `state/voiceHud.ts` |  |
| `voiceHudStepCount` | `state/voiceHud.ts` |  |
| `setVoiceHudState` | `state/voiceHud.ts` |  |
| `transport` | `transport.ts` | The typed transport over the current link; every link here is in-process or a fixture, so it is trusted. |
| `link` | `transport.ts` | The raw link under the transport: only for host ops, which the contract does not type yet (#255 1c). |
| `setLink` | `transport.ts` | Swaps the link (at start-up: the bridge, or a story's fixtures). |
| `onTransportChange` | `transport.ts` |  |
| `installUiErrorLogging` | `uiLogger.ts` | Always-on UI error & console.warn/error forwarder: captures uncaught errors, |
| `createVdpPerfTracker` | `vdpProbe.ts` | Records route-switch view-commit latency and main-thread long tasks into bounded ring buffers; `createVdpPerfTracker` starts its heartbeat at once. |
| `isVdpEnabled` | `vdpProbe.ts` | Returns whether VDP probing is active in the current hosted view. |
| `registerVdpNode` | `vdpProbe.ts` | Registers an inspectable/pressable UI node when VDP is enabled; instant no-op when off. |
| `useVdpNode` | `vdpProbe.ts` | Registers an inspectable UI node tied to the current nsh reactive owner lifetime. |
| `VdpAnchor` | `vdpProbe.ts` | Non-visual reactive anchor that registers a non-interactive VDP region/figure node while mounted inside JSX branches. |
| `installVdpProbe` | `vdpProbe.ts` | Installs the VDP UI probe on the current hosted view. |
