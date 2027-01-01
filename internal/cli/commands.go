package cli

import "github.com/alecthomas/kong"

// RootCLI is the Kong declarative command tree mirroring crates/cli (all 21 domain groups).
type RootCLI struct {
	Server  string           `name:"server" help:"Server base URL (defaults to VIBEVALLEY_SERVER, auth.json, server.json, or channel port)."`
	Token   string           `name:"token" help:"Bearer token for remote authentication."`
	DryRun  bool             `name:"dry-run" help:"Preview what a mutating command would do without changing state."`
	JSON    bool             `name:"json" help:"Print raw protocol JSON instead of human-readable text."`
	Version kong.VersionFlag `name:"version" short:"V" help:"Print version information."`

	// Work domain
	Issue   IssueCmd   `cmd:"" help:"Manage issues, transitions, reviews, diffs, and watches."`
	Session SessionCmd `cmd:"" help:"Inspect and stop worker execution sessions."`
	Repo    RepoCmd    `cmd:"" help:"Manage repositories and submit pull requests."`
	Cron    CronCmd    `cmd:"" help:"Schedule recurring or one-shot jobs."`

	// Team domain
	Bot     AgentCmd   `cmd:"" help:"Manage bot profiles."`
	Agent   AgentCmd   `cmd:"" help:"Manage bot profiles (alias of bot)."`
	Runtime RuntimeCmd `cmd:"" help:"Inspect and refresh coding runtimes."`
	Memory  MemoryCmd  `cmd:"" help:"Manage bot memories."`

	// Collab domain
	Channel ChannelCmd `cmd:"" help:"List, create, pin, and message channels."`
	Chat    ChatCmd    `cmd:"" help:"Send a message or list recent messages in a channel."`

	// Content domain
	Note       NoteCmd       `cmd:"" help:"Manage notes, block docs, multi-dimensional bases, canvases, and media."`
	Motion     MotionCmd     `cmd:"" hidden:"" help:"Inspect and render local Motion motion scenes."`
	Library    LibraryCmd    `cmd:"" help:"Manage media library items."`
	Media      MediaCmd      `cmd:"" help:"Inspect media jobs and upload binary media inputs."`
	Attachment AttachmentCmd `cmd:"" help:"Upload and download raw attachments."`

	// Infra domain
	State   StateCmd   `cmd:"" help:"Snapshot or stream state slices from /api/v1/slice/<name>."`
	Setting SettingCmd `cmd:"" help:"Read, validate, and update server settings."`
	Auth    AuthCmd    `cmd:"" help:"Manage CLI authentication credentials and active server identity."`
	User    UserCmd    `cmd:"" help:"Manage team users, profiles, and invitations."`
	Remote  RemoteCmd  `cmd:"" help:"Manage remote access listener, pairing codes, and paired devices."`
	Machine MachineCmd `cmd:"" help:"List execution machines and run the outbound machine daemon."`
	Doctor  DoctorCmd  `cmd:"" help:"Verify home, server, SSE slice stream, runtimes, and model key."`
	Debug   DebugCmd   `cmd:"" help:"Discover and live-debug running VibeValley instances over VDP."`
	Schema  SchemaCmd  `cmd:"" help:"Export machine-readable protocol schema (openapi, jsonschema, mcp)."`
}

// SchemaCmd exports machine-readable API schemas from internal/protocol.
type SchemaCmd struct {
	Format string `name:"format" default:"openapi" help:"Schema format: openapi, jsonschema, or mcp."`
}

// ── Infra commands ───────────────────────────────────────────────────────────

type AuthCmd struct {
	Login     AuthLoginCmd     `cmd:"" help:"Authenticate with a server via team password, pairing code, pair URL, or Bearer token."`
	Bootstrap AuthBootstrapCmd `cmd:"" help:"Initialize the first owner account on a fresh team server."`
	Register  AuthRegisterCmd  `cmd:"" help:"Register a team account using an invitation code."`
	Token     AuthTokenCmd     `cmd:"" help:"Manage personal access tokens (vv_pat_) and sessions."`
	Whoami    AuthWhoamiCmd    `cmd:"" help:"Verify active authentication identity and probe server connectivity."`
	Status    AuthStatusCmd    `cmd:"" help:"Show active server target, auth mode, stored device info, and connectivity."`
	Logout    AuthLogoutCmd    `cmd:"" help:"Remove stored credentials from <home>/auth.json."`
}

type AuthLoginCmd struct {
	ServerURL   string  `arg:"" optional:"" help:"Remote server base URL (optional when --pair-url or --server is set)."`
	User        *string `name:"user" help:"Team user handle or email for password login."`
	Password    *string `name:"password" help:"Team user password."`
	PasswordEnv *string `name:"password-env" help:"Environment variable holding team user password."`
	Code        *string `name:"code" help:"One-time 6-character pairing code from 'vibevalley remote code'."`
	PairURL     *string `name:"pair-url" help:"Pairing deep link (vibevalley://pair?url=...&code=...)."`
	Name        *string `name:"name" help:"Device display name recorded on the server."`
	Scope       *string `name:"scope" help:"Requested Bearer token scope (default remote:default)."`
}

type AuthBootstrapCmd struct {
	ServerURL   string  `arg:"" optional:"" help:"Team server base URL."`
	Handle      string  `name:"handle" required:"" help:"Owner handle (lowercase [a-z0-9._-])."`
	Name        *string `name:"name" help:"Owner display name."`
	Email       *string `name:"email" help:"Optional email address."`
	Password    *string `name:"password" help:"Owner password (min 8 chars)."`
	PasswordEnv *string `name:"password-env" help:"Environment variable holding password."`
	DeviceName  *string `name:"device-name" help:"Device label for this session."`
}

type AuthRegisterCmd struct {
	ServerURL   string  `arg:"" optional:"" help:"Team server base URL."`
	Invite      string  `name:"invite" required:"" help:"Team invitation code (vv_inv_...)."`
	Handle      string  `name:"handle" required:"" help:"Desired handle (lowercase [a-z0-9._-])."`
	Name        *string `name:"name" help:"Display name."`
	Email       *string `name:"email" help:"Optional email address."`
	Password    *string `name:"password" help:"Account password (min 8 chars)."`
	PasswordEnv *string `name:"password-env" help:"Environment variable holding password."`
	DeviceName  *string `name:"device-name" help:"Device label for this session."`
}

type AuthTokenCmd struct {
	List   AuthTokenListCmd   `cmd:"" help:"List your active sessions and personal access tokens."`
	Create AuthTokenCreateCmd `cmd:"" help:"Mint a new personal access token (vv_pat_)."`
	Revoke AuthTokenRevokeCmd `cmd:"" help:"Revoke one of your tokens by id."`
}

type AuthTokenListCmd struct{}
type AuthTokenCreateCmd struct {
	Name  string  `name:"name" required:"" help:"Label for this personal access token."`
	Days  *int64  `name:"days" help:"Optional expiration in days."`
	Scope *string `name:"scope" help:"Optional scope (default remote:default)."`
}
type AuthTokenRevokeCmd struct {
	ID string `arg:"" help:"Token id to revoke."`
}

type UserCmd struct {
	Me      UserMeCmd      `cmd:"" help:"Show the authenticated user's profile."`
	List    UserListCmd    `cmd:"" help:"List team members."`
	Create  UserCreateCmd  `cmd:"" help:"Create a team user (owner/admin only)."`
	Update  UserUpdateCmd  `cmd:"" help:"Update a team user's role, status, or name (owner/admin only)."`
	Profile UserProfileCmd `cmd:"" help:"Update your own profile."`
	Invite  UserInviteCmd  `cmd:"" help:"Create, list, or revoke team invitation codes."`
}

type UserMeCmd struct{}
type UserListCmd struct{}
type UserCreateCmd struct {
	Handle      string  `name:"handle" required:"" help:"User handle."`
	Name        *string `name:"name" help:"Display name."`
	Email       *string `name:"email" help:"Optional email."`
	Password    *string `name:"password" help:"Optional initial password."`
	PasswordEnv *string `name:"password-env" help:"Environment variable holding initial password."`
	Role        *string `name:"role" enum:",member,admin,owner" help:"User role (member, admin, or owner)."`
}
type UserUpdateCmd struct {
	ID     string  `arg:"" help:"Target user id."`
	Role   *string `name:"role" enum:",member,admin,owner" help:"New role."`
	Status *string `name:"status" enum:",active,disabled" help:"New account status."`
	Name   *string `name:"name" help:"New display name."`
	Email  *string `name:"email" help:"New email address."`
}
type UserProfileCmd struct {
	Name   *string `name:"name" help:"Display name."`
	Email  *string `name:"email" help:"Email address."`
	Avatar *string `name:"avatar" help:"Avatar URL."`
}
type UserInviteCmd struct {
	Create UserInviteCreateCmd `cmd:"" help:"Mint a team invitation code."`
	List   UserInviteListCmd   `cmd:"" help:"List team invitation codes."`
	Revoke UserInviteRevokeCmd `cmd:"" help:"Revoke an invitation code."`
}
type UserInviteCreateCmd struct {
	Role    *string `name:"role" enum:",member,admin" help:"Role assigned to invited users (member or admin)."`
	MaxUses *int64  `name:"max-uses" help:"Maximum redemptions (default 1, 0 for unlimited)."`
	Hours   *int64  `name:"hours" help:"Expiration in hours (default 168 / 7 days)."`
}
type UserInviteListCmd struct{}
type UserInviteRevokeCmd struct {
	Code string `arg:"" help:"Invite code to revoke."`
}

type AuthWhoamiCmd struct{}
type AuthStatusCmd struct{}
type AuthLogoutCmd struct {
	Revoke bool `name:"revoke" help:"Best-effort revoke this paired device on the server before removing local credentials."`
}

type RemoteCmd struct {
	Status  RemoteStatusCmd  `cmd:"" help:"Show remote listener status, LAN / Tailscale addresses, and paired devices."`
	Enable  RemoteEnableCmd  `cmd:"" help:"Enable and start the authenticated remote HTTP listener."`
	Disable RemoteDisableCmd `cmd:"" help:"Disable and stop the remote HTTP listener."`
	Code    RemoteCodeCmd    `cmd:"" help:"Mint a one-time 6-character pairing code and deep-link pair URL."`
	Revoke  RemoteRevokeCmd  `cmd:"" help:"Revoke a paired remote device by id."`
}

type RemoteStatusCmd struct{}
type RemoteEnableCmd struct {
	Bind *string `name:"bind" help:"Optional bind IP address."`
	Port *uint16 `name:"port" help:"Optional listening port."`
}
type RemoteDisableCmd struct{}
type RemoteCodeCmd struct {
	Scope *string `name:"scope" help:"Optional requested Bearer token scope."`
}
type RemoteRevokeCmd struct {
	DeviceID string `arg:"" help:"Paired device id to revoke."`
}

type StateCmd struct {
	Slice   string `name:"slice" enum:",board,sessions,collab,inbox,ops,farm" default:"" help:"Specific slice to inspect or stream."`
	Watch   bool   `name:"watch" help:"Keep streaming slice updates continuously."`
	Timeout int64  `name:"timeout" default:"0" help:"Timeout in seconds."`
}

type DoctorCmd struct {
	Timeout int64 `name:"timeout" default:"5" help:"Timeout in seconds for /api/v1/slice/board SSE check."`
	Metrics bool  `name:"metrics" help:"Include diagnostic metrics/bundle summary."`
}

type SettingCmd struct {
	Get      SettingGetCmd      `cmd:"" help:"Show current settings, paths, key sources, and feature readiness."`
	Update   SettingUpdateCmd   `cmd:"" help:"Update one or more server settings."`
	Validate SettingValidateCmd `cmd:"" help:"Validate candidate settings without saving."`
}

type SettingGetCmd struct{}
type SettingFields struct {
	Locale      *string `name:"locale" help:"Interface language (zh or en)."`
	DeepSeekKey *string `name:"deepseek-key" help:"DeepSeek API key."`
	GitHubToken *string `name:"github-token" help:"GitHub personal access token."`
}
type SettingUpdateCmd struct{ SettingFields }
type SettingValidateCmd struct{ SettingFields }

type MachineCmd struct {
	List MachineListCmd `cmd:"" help:"List registered execution machines."`
	Up   MachineUpCmd   `cmd:"" help:"Run the outbound remote machine execution daemon."`
	Exec MachineExecCmd `cmd:"" help:"Execute a bash command on a local or remote machine."`
}
type MachineListCmd struct{}
type MachineUpCmd struct {
	Code      *string `name:"code" help:"One-time pairing code for machine registration."`
	PairURL   *string `name:"pair-url" help:"Pairing deep link."`
	Name      *string `name:"name" help:"Machine display name."`
	MachineID *string `name:"id" help:"Stable remote machine identifier (defaults to hostname)."`
	Workdir   *string `name:"workdir" help:"Default working directory on this machine for sessions and bash."`
	Ephemeral bool    `name:"ephemeral" help:"Register as an ephemeral machine removed on disconnect."`
}
type MachineExecCmd struct {
	Machine   string   `name:"machine" default:"local" help:"Target machine id (default: local)."`
	Cwd       *string  `name:"cwd" help:"Optional working directory on the target machine."`
	TimeoutMs *int64   `name:"timeout-ms" help:"Optional timeout in milliseconds (default 60000, max 300000)."`
	Command   []string `arg:"" help:"Bash command to execute."`
}

// ── Work commands ────────────────────────────────────────────────────────────

type IssueCmd struct {
	List     IssueListCmd     `cmd:"" help:"List issues."`
	Show     IssueShowCmd     `cmd:"" help:"Show one issue by id or number."`
	Watch    IssueWatchCmd    `cmd:"" help:"Watch live board updates for an issue."`
	Create   IssueCreateCmd   `cmd:"" help:"Create a new issue."`
	Edit     IssueEditCmd     `cmd:"" help:"Edit an issue."`
	Status   IssueStatusCmd   `cmd:"" help:"Transition an issue's status."`
	Comment  IssueCommentCmd  `cmd:"" help:"List, add, or delete issue comments."`
	Review   IssueReviewCmd   `cmd:"" help:"Submit a review decision on an issue."`
	Diff     IssueDiffCmd     `cmd:"" help:"Show git diff for an issue."`
	Timeline IssueTimelineCmd `cmd:"" help:"Show issue execution timeline."`
	Delete   IssueDeleteCmd   `cmd:"" help:"Delete an issue."`
	Digest   IssueDigestCmd   `cmd:"" help:"Show morning issue digest."`
	Triage   IssueTriageCmd   `cmd:"" help:"List, confirm, or dismiss backlog triage proposals."`
}

type IssueListCmd struct {
	Status   string `name:"status" help:"Filter by issue status."`
	Assignee string `name:"assignee" help:"Filter by assignee agent id."`
	Repo     string `name:"repo" help:"Filter by repository id."`
}
type IssueShowCmd struct {
	ID string `arg:"" help:"Issue number or id."`
}
type IssueWatchCmd struct {
	ID      string `arg:"" optional:"" help:"Optional issue number or id."`
	Timeout int64  `name:"timeout" default:"0" help:"Timeout in seconds."`
}
type IssueCreateCmd struct {
	Title       string `arg:"" help:"Issue title."`
	Description string `name:"description" help:"Issue description (inline, '-', or '@file')."`
	Priority    string `name:"priority" help:"Issue priority."`
	Repo        string `name:"repo" help:"Repository id."`
	Assignee    string `name:"assignee" help:"Assignee agent id."`
}
type IssueEditCmd struct {
	ID          string  `arg:"" help:"Issue number or id."`
	Title       *string `name:"title" help:"New title."`
	Description *string `name:"description" help:"New description."`
	Priority    *string `name:"priority" help:"New priority."`
}
type IssueStatusCmd struct {
	ID     string `arg:"" help:"Issue number or id."`
	Status string `arg:"" help:"Target issue status."`
}
type IssueCommentCmd struct {
	List   IssueCommentListCmd   `cmd:"" help:"List comments on an issue."`
	Add    IssueCommentAddCmd    `cmd:"" help:"Add a comment to an issue."`
	Delete IssueCommentDeleteCmd `cmd:"" help:"Delete a comment."`
}
type IssueCommentListCmd struct {
	ID string `arg:"" help:"Issue number or id."`
}
type IssueCommentAddCmd struct {
	ID   string `arg:"" help:"Issue number or id."`
	Body string `arg:"" help:"Comment text (inline, '-', or '@file')."`
}
type IssueCommentDeleteCmd struct {
	CommentID string `arg:"" help:"Comment id."`
}
type IssueReviewCmd struct {
	ID       string `arg:"" help:"Issue number or id."`
	Decision string `arg:"" help:"Review decision (approve or request_changes)."`
	Summary  string `name:"summary" help:"Optional review summary."`
}
type IssueDiffCmd struct {
	ID string `arg:"" help:"Issue number or id."`
}
type IssueTimelineCmd struct {
	ID string `arg:"" help:"Issue number or id."`
}
type IssueDeleteCmd struct {
	ID string `arg:"" help:"Issue number or id."`
}
type IssueDigestCmd struct{}
type IssueTriageCmd struct {
	List    struct{} `cmd:"" help:"List pending triage proposals."`
	Confirm struct {
		ID string `arg:"" help:"Triage proposal id."`
	} `cmd:"" help:"Confirm a triage proposal."`
	Dismiss struct {
		ID string `arg:"" help:"Triage proposal id."`
	} `cmd:"" help:"Dismiss a triage proposal."`
}

type SessionCmd struct {
	List     SessionListCmd     `cmd:"" help:"List worker sessions."`
	Show     SessionShowCmd     `cmd:"" help:"Show one session."`
	Events   SessionEventsCmd   `cmd:"" help:"List recorded events for a session."`
	Stop     SessionStopCmd     `cmd:"" help:"Stop a running session."`
	Compact  SessionCompactCmd  `cmd:"" help:"Compact session context."`
	RunCode  SessionRunCodeCmd  `cmd:"" name:"run-code" help:"Run code inside a session."`
	Approval SessionApprovalCmd `cmd:"" help:"List or resolve session approvals."`
}
type SessionListCmd struct{}
type SessionShowCmd struct {
	ID string `arg:"" help:"Session id."`
}
type SessionEventsCmd struct {
	ID    string `arg:"" help:"Session id."`
	Limit int    `name:"limit" default:"50" help:"Max events to fetch."`
}
type SessionStopCmd struct {
	ID string `arg:"" help:"Session id."`
}
type SessionCompactCmd struct {
	ID string `arg:"" help:"Session id."`
}
type SessionRunCodeCmd struct {
	ID   string `arg:"" help:"Session id."`
	Code string `arg:"" help:"Code snippet (inline, '-', or '@file')."`
}
type SessionApprovalCmd struct {
	List struct {
		SessionID string `arg:"" optional:"" help:"Optional session id filter."`
	} `cmd:"" help:"List pending approvals."`
	Resolve struct {
		ID         string `arg:"" help:"Session id."`
		TaskID     string `name:"task" required:"" help:"Durable task id."`
		ToolCallID string `name:"tool-call" required:"" help:"Tool call id."`
		Decision   string `arg:"" enum:"allow,deny" help:"Decision (allow or deny)."`
		Reason     string `name:"reason" help:"Optional decision reason."`
	} `cmd:"" help:"Resolve a pending approval."`
}

type RepoCmd struct {
	List    struct{}       `cmd:"" help:"List repositories."`
	Create  RepoCreateCmd  `cmd:"" help:"Register a repository."`
	Mount   RepoMountCmd   `cmd:"" help:"Mount a local directory as a repository."`
	Unmount RepoUnmountCmd `cmd:"" help:"Unmount a repository."`
}
type RepoCreateCmd struct {
	Name string `arg:"" help:"Repository name."`
	Path string `name:"path" help:"Local filesystem path."`
}
type RepoMountCmd struct {
	Path string `arg:"" help:"Local repository path."`
	Name string `name:"name" help:"Optional repository name."`
}
type RepoUnmountCmd struct {
	ID string `arg:"" help:"Repository id."`
}

type CronCmd struct {
	List   struct{}      `cmd:"" help:"List scheduled cron jobs."`
	Create CronCreateCmd `cmd:"" help:"Create a scheduled cron job."`
	Edit   CronEditCmd   `cmd:"" help:"Update a scheduled cron job."`
	Delete CronDeleteCmd `cmd:"" help:"Delete a scheduled cron job."`
}
type CronCreateCmd struct {
	Name     string `name:"name" required:"" help:"Cron job name."`
	Schedule string `name:"schedule" required:"" help:"Cron expression, 'every:<N>m', or 'daily:<HH:MM>'."`
	Prompt   string `name:"prompt" required:"" help:"Prompt to execute."`
	Channel  string `name:"channel" help:"Optional target channel id."`
	Agent    string `name:"agent" help:"Optional target bot id."`
	Repo     string `name:"repo" help:"Optional repository id."`
	Tz       string `name:"tz" help:"Optional IANA timezone (default UTC)."`
}
type CronEditCmd struct {
	ID      string `arg:"" help:"Cron job id."`
	Enabled *bool  `name:"enabled" help:"Enable or disable."`
}
type CronDeleteCmd struct {
	ID string `arg:"" help:"Cron job id."`
}

// ── Team commands ────────────────────────────────────────────────────────────

type AgentCmd struct {
	List   struct{}       `cmd:"" help:"List bot profiles."`
	Create AgentCreateCmd `cmd:"" help:"Create a bot profile."`
	Update AgentUpdateCmd `cmd:"" help:"Update a bot profile (preserves omitted fields)."`
	Delete AgentDeleteCmd `cmd:"" help:"Delete a bot profile."`
}
type AgentCreateCmd struct {
	Name    string `name:"name" required:"" help:"Bot display name."`
	Role    string `name:"role" help:"Legacy role label."`
	Runtime string `name:"runtime" help:"Coding runtime id."`
	Model   string `name:"model" help:"Default model id."`
	Effort  string `name:"effort" help:"Reasoning effort level."`
	Prompt  string   `name:"prompt" help:"System prompt / persona instructions."`
	Skills  []string `name:"skill" sep:"," help:"Skill ids attached to this bot."`
	Avatar  string   `name:"avatar" help:"Avatar identifier or URL."`
	Enabled *bool    `name:"enabled" help:"Whether the bot is enabled (default true)."`
}
type AgentUpdateCmd struct {
	ID      string  `arg:"" help:"Bot id or handle."`
	Name    *string `name:"name" help:"New display name."`
	Runtime *string `name:"runtime" help:"New runtime id."`
	Model   *string `name:"model" help:"New default model id."`
	Effort  *string `name:"effort" help:"New reasoning effort level."`
	Prompt  *string `name:"prompt" help:"New system prompt / persona instructions."`
	Skills  *string `name:"skill" help:"Comma-separated skill ids attached to this bot (empty string clears)."`
	Avatar  *string `name:"avatar" help:"New avatar identifier or URL."`
	Enabled *bool   `name:"enabled" help:"Enable or disable the bot."`
}
type AgentDeleteCmd struct {
	ID string `arg:"" help:"Bot id."`
}

type RuntimeCmd struct {
	List    struct{} `cmd:"" help:"List detected coding runtimes."`
	Refresh struct {
		ID string `arg:"" optional:"" help:"Optional runtime id (refreshes all when omitted)."`
	} `cmd:"" help:"Re-probe installed coding runtimes."`
	Mcp RuntimeMcpCmd `cmd:"" help:"Serve the OAR heterogeneous subagent MCP server over stdio."`
}

type RuntimeMcpCmd struct {
	Runtimes       []string `name:"runtime" sep:"," help:"Optional comma-separated or repeated list of allowed runtime IDs."`
	MaxRunning     int      `name:"max-running" default:"0" help:"Max concurrently running subagents (default 4)."`
	MaxDepth       int      `name:"max-depth" default:"0" help:"Max nested subagent delegation depth (default 1)."`
	RecordDir      string   `name:"record-dir" help:"Optional directory for subagent voyage JSONL recordings."`
	Cwd            string   `name:"cwd" help:"Optional default working directory for spawned subagents."`
	PermissionMode string   `name:"permission-mode" enum:",Ask,AcceptEdits,Bypass,Plan" default:"" help:"Permission policy for spawned subagents (default Bypass)."`
}

type MemoryCmd struct {
	List   MemoryListCmd   `cmd:"" help:"List bot memories."`
	Search MemorySearchCmd `cmd:"" help:"Search memories by query."`
	Create MemoryCreateCmd `cmd:"" help:"Create a memory entry."`
	Delete MemoryDeleteCmd `cmd:"" help:"Delete a memory entry."`
}
type MemoryListCmd struct {
	Agent string `name:"agent" help:"Bot id whose memories to list."`
}
type MemorySearchCmd struct {
	Query string `arg:"" help:"Search query."`
	Agent string `name:"agent" help:"Optional bot id filter."`
	Repo  string `name:"repo" help:"Optional repository filter."`
}
type MemoryCreateCmd struct {
	Agent   string `name:"agent" required:"" help:"Bot id owning the memory."`
	Title   string `name:"title" help:"Optional memory title."`
	Content string `name:"content" required:"" help:"Memory body text."`
	Repo    string `name:"repo" help:"Optional repository id."`
	Scope   string `name:"scope" enum:",agent,repo,farm" default:"" help:"Optional memory scope."`
}
type MemoryDeleteCmd struct {
	ID    string `arg:"" help:"Memory id."`
	Agent string `name:"agent" required:"" help:"Bot id owning the memory."`
}

// ── Collab commands ──────────────────────────────────────────────────────────

type ChannelCmd struct {
	List     struct{}           `cmd:"" help:"List channels."`
	Create   ChannelCreateCmd   `cmd:"" help:"Create a channel."`
	Update   ChannelUpdateCmd   `cmd:"" help:"Update channel settings, machine, or linked repository."`
	Direct   ChannelDirectCmd   `cmd:"" help:"Open or create a direct channel with a bot or participant."`
	Thread   ChannelThreadCmd   `cmd:"" help:"Open or create a thread under a message."`
	Archive  ChannelArchiveCmd  `cmd:"" help:"Archive or unarchive a channel."`
	Reaction ChannelReactionCmd `cmd:"" help:"Add or remove a reaction on a message."`
	Member   ChannelMemberCmd   `cmd:"" help:"Add or remove channel members."`
	Delete   ChannelDeleteCmd   `cmd:"" help:"Delete a channel."`
	Pin      ChannelPinCmd      `cmd:"" help:"List or update pinned messages."`
	Message  ChannelMessageCmd  `cmd:"" help:"List, send, search, or delete channel messages."`
}
type ChannelDirectCmd struct {
	Target string `arg:"" help:"Bot id or participant identifier."`
}
type ChannelThreadCmd struct {
	MessageID string `arg:"" help:"Parent message id."`
}
type ChannelArchiveCmd struct {
	ID  string `arg:"" help:"Channel id."`
	Off bool   `name:"off" help:"Restore an archived channel instead of archiving it."`
}
type ChannelReactionCmd struct {
	MessageID string `arg:"" help:"Message id."`
	Emoji     string `arg:"" help:"Reaction emoji."`
	Off       bool   `name:"off" help:"Remove the reaction instead of adding it."`
}
type ChannelCreateCmd struct {
	Name    string   `arg:"" help:"Channel name."`
	Desc    string   `name:"desc" help:"Optional channel description."`
	Repo    string   `name:"repo" help:"Optional linked repository id."`
	Members []string `name:"member" help:"Optional participant or bot ids to add to the channel."`
}
type ChannelUpdateCmd struct {
	ID           string   `arg:"" help:"Channel id."`
	Name         string   `name:"name" help:"New channel name."`
	Desc         string   `name:"desc" help:"New channel description."`
	Repo         string   `name:"repo" help:"Bind linked repository id."`
	ClearRepo    bool     `name:"clear-repo" help:"Unbind linked repository."`
	Machine      string   `name:"machine" help:"Target execution machine id."`
	ClearMachine bool     `name:"clear-machine" help:"Clear execution machine override (default local)."`
	Members      []string `name:"member" help:"Replace channel bot members with the specified ids."`
}
type ChannelMemberCmd struct {
	Add struct {
		ChannelID   string `arg:"" help:"Channel id."`
		Participant string `arg:"" help:"Participant id or agent profile id."`
	} `cmd:"" help:"Add a member to a channel."`
	Remove struct {
		ChannelID   string `arg:"" help:"Channel id."`
		Participant string `arg:"" help:"Participant id or agent profile id."`
	} `cmd:"" help:"Remove a member from a channel."`
}
type ChannelDeleteCmd struct {
	ID string `arg:"" help:"Channel id."`
}
type ChannelPinCmd struct {
	List struct {
		ChannelID string `arg:"" help:"Channel id."`
	} `cmd:"" help:"List pinned messages."`
	Set struct {
		ChannelID string `arg:"" help:"Channel id."`
		MessageID string `arg:"" help:"Message id."`
		Pinned    bool   `name:"pinned" default:"true" help:"Pin state."`
	} `cmd:"" help:"Pin or unpin a message."`
}
type ChannelMessageCmd struct {
	List struct {
		ChannelID string `arg:"" help:"Channel id."`
		Limit     int    `name:"limit" default:"30" help:"Max messages."`
	} `cmd:"" help:"List channel messages."`
	Send struct {
		ChannelID string `arg:"" help:"Channel id."`
		Content   string `arg:"" help:"Message text (inline, '-', or '@file')."`
	} `cmd:"" help:"Send a channel message."`
	Search struct {
		Query   string `arg:"" help:"Search query."`
		Channel string `name:"channel" help:"Optional channel id filter."`
	} `cmd:"" help:"Search channel messages."`
	Delete struct {
		MessageID string `arg:"" help:"Message id."`
	} `cmd:"" help:"Delete a channel message."`
}

type ChatCmd struct {
	Message   string `arg:"" optional:"" help:"Message to send to the channel."`
	ChannelID string `name:"channel" help:"Target channel id (default general)."`
}

// ── Content commands ─────────────────────────────────────────────────────────

type NoteCmd struct {
	List       struct{}          `cmd:"" help:"List notes."`
	Show       NoteIDArg         `cmd:"" help:"Show note metadata."`
	Read       NoteIDArg         `cmd:"" help:"Read primary note content."`
	Export     NoteExportCmd     `cmd:"" help:"Export a doc note to HTML or Markdown."`
	Create     NoteCreateCmd     `cmd:"" help:"Create a new directory-backed note."`
	Version    NoteVersionCmd    `cmd:"" help:"Cut an immutable snapshot version of a note."`
	Update     NoteUpdateCmd     `cmd:"" help:"Update note metadata."`
	Delete     NoteIDArg         `cmd:"" help:"Delete a note."`
	Move       NoteMoveCmd       `cmd:"" help:"Move a note in the page tree."`
	Links      NoteLinksCmd      `cmd:"" help:"List outgoing links and backlinks."`
	DocView    NoteIDArg         `cmd:"" name:"doc-view" help:"Inspect doc blocks."`
	DocAppend  NoteDocAppendCmd  `cmd:"" name:"doc-append" help:"Append a block to a doc note."`
	BaseView   NoteIDArg         `cmd:"" name:"base-view" help:"Inspect a base note."`
	BaseUpsert NoteBaseUpsertCmd `cmd:"" name:"base-upsert" help:"Upsert a row into a base note."`
	BaseRun    NoteBaseRunCmd    `cmd:"" name:"base-run" help:"Run an agent column on a base note."`
	Cover      NoteCoverCmd      `cmd:"" help:"Set note cover image."`
	Type       NoteTypeCmd       `cmd:"" help:"Inspect registered note types."`
	File       NoteFileCmd       `cmd:"" help:"Manage files inside a note directory."`
	Suggestion NoteSuggestionCmd `cmd:"" help:"List, create, accept, or reject note suggestions."`
	History    NoteHistoryCmd    `cmd:"" help:"Inspect, restore, fork, or undo note history."`
}
type NoteIDArg struct {
	ID string `arg:"" help:"Note id."`
}
type NoteExportCmd struct {
	ID     string `arg:"" help:"Note id."`
	Format string `name:"format" enum:"html,md" default:"html" help:"Export format."`
	Preset string `name:"preset" enum:"doc,slides" default:"doc" help:"Page preset."`
	Output string `short:"o" name:"output" help:"Output file path."`
}
type NoteCreateCmd struct {
	Title   string `arg:"" help:"Note title."`
	Type    string `name:"type" enum:"doc,base,canvas,media" default:"doc" help:"Note type."`
	Parent  string `name:"parent" help:"Optional parent note id."`
	Content string `name:"content" help:"Optional initial content (inline, '-', or '@file')."`
}
type NoteVersionCmd struct {
	ID      string `arg:"" help:"Note id."`
	Content string `name:"content" help:"Optional updated content."`
	Note    string `name:"note" help:"Snapshot description."`
}
type NoteUpdateCmd struct {
	ID    string  `arg:"" help:"Note id."`
	Title *string `name:"title" help:"New title."`
}
type NoteMoveCmd struct {
	ID     string  `arg:"" help:"Note id."`
	Parent *string `name:"parent" help:"New parent note id."`
	Order  int     `name:"order" default:"0" help:"Sort order."`
}
type NoteLinksCmd struct {
	Kind string `arg:"" enum:"note,issue" help:"Entity kind."`
	ID   string `arg:"" help:"Entity id or issue number."`
}
type NoteDocAppendCmd struct {
	ID      string `arg:"" help:"Note id."`
	Content string `arg:"" help:"Block markdown/text."`
}
type NoteBaseUpsertCmd struct {
	ID   string `arg:"" help:"Note id."`
	JSON string `arg:"" help:"Row JSON payload."`
}
type NoteBaseRunCmd struct {
	ID     string `arg:"" help:"Note id."`
	Column string `arg:"" help:"Agent column id."`
}
type NoteCoverCmd struct {
	ID   string `arg:"" help:"Note id."`
	Path string `arg:"" help:"Cover path or URL."`
}
type NoteTypeCmd struct {
	List struct{} `cmd:"" help:"List note types."`
	Read struct {
		Type string `arg:"" help:"Note type name."`
	} `cmd:"" help:"Read note type schema."`
}
type NoteFileCmd struct {
	List struct {
		ID string `arg:"" help:"Note id."`
	} `cmd:"" help:"List files in note."`
	Get struct {
		ID   string `arg:"" help:"Note id."`
		Path string `arg:"" help:"Relative path."`
	} `cmd:"" help:"Read a file from note."`
	Write struct {
		ID      string `arg:"" help:"Note id."`
		Path    string `arg:"" help:"Relative path."`
		Content string `arg:"" help:"File content (inline, '-', or '@file')."`
	} `cmd:"" help:"Write a file in note."`
	Batch struct {
		ID   string `arg:"" help:"Note id."`
		JSON string `arg:"" help:"Batch JSON operations."`
	} `cmd:"" help:"Apply batch file operations."`
	Delete struct {
		ID   string `arg:"" help:"Note id."`
		Path string `arg:"" help:"Relative path."`
	} `cmd:"" help:"Delete a file from note."`
}
type NoteSuggestionCmd struct {
	List struct {
		ID string `arg:"" help:"Note id."`
	} `cmd:"" help:"List pending note suggestions."`
	Create struct {
		ID   string `arg:"" help:"Note id."`
		JSON string `arg:"" help:"Suggestion JSON payload."`
	} `cmd:"" help:"Create a note suggestion."`
	Accept struct {
		ID           string `arg:"" help:"Note id."`
		SuggestionID string `arg:"" help:"Suggestion id."`
	} `cmd:"" help:"Accept a note suggestion."`
	Reject struct {
		ID           string `arg:"" help:"Note id."`
		SuggestionID string `arg:"" help:"Suggestion id."`
	} `cmd:"" help:"Reject a note suggestion."`
}
type NoteHistoryCmd struct {
	List struct {
		ID string `arg:"" help:"Note id."`
	} `cmd:"" help:"List note history commits."`
	Preview struct {
		ID      string `arg:"" help:"Note id."`
		Version string `arg:"" help:"Frontier/version."`
	} `cmd:"" help:"Preview note at version."`
	Restore struct {
		ID      string `arg:"" help:"Note id."`
		Version string `arg:"" help:"Frontier/version."`
	} `cmd:"" help:"Restore note to version."`
	Fork struct {
		ID      string `arg:"" help:"Note id."`
		Version string `arg:"" help:"Frontier/version."`
	} `cmd:"" help:"Fork note at version."`
	UndoOrigin struct {
		ID     string `arg:"" help:"Note id."`
		Origin string `arg:"" help:"Origin key to undo."`
	} `cmd:"" name:"undo-origin" help:"Selectively undo commits by origin."`
	Compact struct {
		ID string `arg:"" help:"Note id."`
	} `cmd:"" help:"Compact note CRDT history."`
}

type MotionCmd struct {
	Init struct {
		Path string `arg:"" optional:"" default:"project.tsx" help:"Scene file path."`
	} `cmd:"" help:"Create a starter Motion scene."`
	Inspect struct {
		Path string `arg:"" help:"Scene file path."`
	} `cmd:"" help:"Inspect a Motion scene."`
	Render struct {
		Path   string `arg:"" help:"Scene file path."`
		Output string `short:"o" name:"output" help:"Output file path."`
	} `cmd:"" help:"Render a Motion scene."`
}

type LibraryCmd struct {
	List struct{} `cmd:"" help:"List library items."`
	Add  struct {
		Title string `arg:"" help:"Item title."`
		URL   string `name:"url" help:"Optional item URL."`
	} `cmd:"" help:"Add a library item."`
	Delete struct {
		ID string `arg:"" help:"Library item id."`
	} `cmd:"" help:"Delete a library item."`
}

type MediaCmd struct {
	Job struct {
		List struct{} `cmd:"" help:"List media jobs."`
		Show struct {
			ID string `arg:"" help:"Media job id."`
		} `cmd:"" help:"Show one media job."`
		Cancel struct {
			ID string `arg:"" help:"Media job id."`
		} `cmd:"" help:"Cancel a media job."`
	} `cmd:"" help:"Inspect and cancel media jobs."`
	Input struct {
		List   struct{} `cmd:"" help:"List uploaded media inputs."`
		Upload struct {
			Path string `arg:"" help:"Local media file path."`
		} `cmd:"" help:"Upload a binary media input."`
		Delete struct {
			ID string `arg:"" help:"Media input id."`
		} `cmd:"" help:"Delete a media input."`
	} `cmd:"" help:"Manage uploaded media inputs."`
}

type AttachmentCmd struct {
	Upload struct {
		Path        string `arg:"" help:"Local file path."`
		ContentType string `name:"content-type" help:"Optional MIME type."`
	} `cmd:"" help:"Upload a raw attachment."`
	Get struct {
		ID     string `arg:"" help:"Attachment id."`
		Output string `short:"o" name:"output" help:"Destination file path."`
	} `cmd:"" help:"Download a raw attachment."`
}

type DebugCmd struct {
	Discover    struct{} `cmd:"" help:"Discover live VibeValley VDP debug instances."`
	Version     struct{} `cmd:"" help:"Query VDP version."`
	State       struct{} `cmd:"" help:"Dump VDP app state."`
	ServerSlice struct {
		Slice string `arg:"" help:"Slice name."`
	} `cmd:"" name:"server-slice" help:"Read server slice over VDP."`
	ServerRPC struct {
		Op   string `arg:"" help:"RPC op name."`
		Body string `arg:"" optional:"" default:"{}" help:"JSON payload."`
	} `cmd:"" name:"server-rpc" help:"Invoke server RPC over VDP."`
	Call struct {
		Method string `arg:"" help:"VDP method name."`
		Params string `arg:"" optional:"" default:"{}" help:"JSON params."`
	} `cmd:"" help:"Call raw VDP method."`
}
