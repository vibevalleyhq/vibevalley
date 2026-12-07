// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "./codec";
import { ParticipantId } from "./schemaHelpers";
import * as T from "./shapes.gen";

/** A string read as one kind of id. The only place a plain string becomes a branded one without a check of its own. */
const branded = <B extends T.Branded<string>>(): z.ZodType<B, string> =>
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- a brand is a promise about where the string came from, not a shape to check
  z.string().transform((s) => s as B);

export { ParticipantId };

export const AgentProblemLevel = z.enum(T.AgentProblemLevelValues) satisfies Codec<T.AgentProblemLevel>;
export const Missing = z.enum(T.MissingValues) satisfies Codec<T.Missing>;
export const AgentProblem = z.object({
  field: z.string(),
  level: AgentProblemLevel,
  text: z.string(),
  fix: z.exactOptional(Missing),
}) satisfies Codec<T.AgentProblem>;
export const PersonaMode = z.enum(T.PersonaModeValues) satisfies Codec<T.PersonaMode>;
export const Toolset = z.enum(T.ToolsetValues) satisfies Codec<T.Toolset>;
export const MCPServerStdio = z.object({
  type: z.literal("stdio"),
  name: z.string(),
  command: z.string(),
  args: z.array(z.string()),
  env: z.record(z.string(), z.string()),
}) satisfies Codec<T.MCPServerStdio>;
export const MCPServerHTTP = z.object({
  type: z.literal("http"),
  name: z.string(),
  url: z.string(),
  headers: z.record(z.string(), z.string()),
}) satisfies Codec<T.MCPServerHTTP>;
export const MCPServer = z.discriminatedUnion("type", [MCPServerStdio, MCPServerHTTP]) satisfies Codec<T.MCPServer>;
export const Species = z.enum(T.SpeciesValues) satisfies Codec<T.Species>;
export const Outfit = z.enum(T.OutfitValues) satisfies Codec<T.Outfit>;
export const Build = z.enum(T.BuildValues) satisfies Codec<T.Build>;
export const Head = z.enum(T.HeadValues) satisfies Codec<T.Head>;
export const OrchestratorLook = z.enum(T.OrchestratorLookValues) satisfies Codec<T.OrchestratorLook>;
export const Look = z.object({
  species: Species.nullable(),
  outfit: Outfit.nullable(),
  orchestrator: OrchestratorLook.nullable(),
  build: Build,
  head: Head,
  body: z.string(),
  trim: z.string(),
  hat: z.string(),
  eye: z.string(),
  avatar: z.exactOptional(z.string()),
}) satisfies Codec<T.Look>;
export const AgentFrom = z.object({
  template: z.string(),
  version: z.number(),
}) satisfies Codec<T.AgentFrom>;
export const AgentExecutionMode = z.enum(T.AgentExecutionModeValues) satisfies Codec<T.AgentExecutionMode>;
export const AgentRole = z.enum(T.AgentRoleValues) satisfies Codec<T.AgentRole>;
export const Agent = z.object({
  id: z.string(),
  code: z.string(),
  name: z.string(),
  role: AgentRole,
  mode: AgentExecutionMode,
  duty: z.string(),
  enabled: z.boolean(),
  runtime: z.string(),
  machineId: z.exactOptional(z.string()),
  model: z.string(),
  effort: z.string(),
  persona: z.string(),
  personaMode: PersonaMode,
  skills: z.array(z.string()),
  toolsets: z.array(Toolset),
  mcpServers: z.array(MCPServer),
  disallowedTools: z.array(z.string()),
  env: z.record(z.string(), z.string()),
  workdir: z.string(),
  tags: z.array(z.string()),
  look: Look,
  voice: z.exactOptional(z.string()),
  from: z.exactOptional(AgentFrom),
  defaultRuntime: z.exactOptional(z.string()),
}) satisfies Codec<T.Agent>;
export const AgentTemplateSource = z.enum(T.AgentTemplateSourceValues) satisfies Codec<T.AgentTemplateSource>;
export const TemplateCategory = z.enum(T.TemplateCategoryValues) satisfies Codec<T.TemplateCategory>;
export const AgentTemplate = z.object({
  id: z.string(),
  version: z.number(),
  role: AgentRole,
  name: z.string(),
  duty: z.string(),
  tags: z.array(z.string()),
  runtime: z.string(),
  model: z.string(),
  effort: z.string(),
  personaMode: PersonaMode,
  look: Look,
  persona: z.string(),
  source: AgentTemplateSource,
  category: z.exactOptional(TemplateCategory),
  style: z.exactOptional(z.string()),
  skills: z.array(z.string()),
  installed: z.array(z.string()),
}) satisfies Codec<T.AgentTemplate>;
export const AgentValidateRequest = z.object({
  agents: z.array(Agent),
}) satisfies Codec<T.AgentValidateRequest>;
export const AgentValidation = z.object({
  id: z.string(),
  problems: z.array(AgentProblem),
}) satisfies Codec<T.AgentValidation>;
export const Skill = z.object({
  id: z.string(),
  name: z.string(),
  description: z.string(),
  body: z.string(),
  builtIn: z.exactOptional(z.boolean()),
}) satisfies Codec<T.Skill>;
export const AgentDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<T.AgentDeleteInput>;
export const AgentRegisterInput = z.object({
  id: z.exactOptional(z.string()),
  name: z.string(),
  runtime: z.exactOptional(z.string()),
  duty: z.exactOptional(z.string()),
  avatar: z.exactOptional(z.string()),
  code: z.exactOptional(z.string()),
  tags: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.AgentRegisterInput>;
export const AgentTemplateInstallInput = z.object({
  id: z.string(),
  runtime: z.exactOptional(z.string()),
}) satisfies Codec<T.AgentTemplateInstallInput>;
export const AgentTemplateUpdateInput = z.object({
  agent: z.string(),
}) satisfies Codec<T.AgentTemplateUpdateInput>;
export const AgentTemplateAddInput = z.object({
  path: z.string(),
}) satisfies Codec<T.AgentTemplateAddInput>;
export const SkillDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<T.SkillDeleteInput>;
export const Attachment = z.object({
  id: z.string(),
  name: z.string(),
  type: z.string(),
  size: z.number(),
  width: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
}) satisfies Codec<T.Attachment>;
export const AttachmentUpload = z.object({
  name: z.string(),
  type: z.string(),
  data: z.string(),
}) satisfies Codec<T.AttachmentUpload>;
export const AttachmentImportPathInput = z.object({
  path: z.string(),
  name: z.exactOptional(z.string()),
  mime: z.exactOptional(z.string()),
}) satisfies Codec<T.AttachmentImportPathInput>;
export const AttachmentFileInput = z.object({
  id: z.string(),
}) satisfies Codec<T.AttachmentFileInput>;
export const AttachmentFile = z.object({
  path: z.string(),
  type: z.string(),
  name: z.string(),
}) satisfies Codec<T.AttachmentFile>;
export const MessageKind = z.enum(T.MessageKindValues) satisfies Codec<T.MessageKind>;
export const FeedFoldEntry = z.object({
  sender: z.string(),
  at: z.number(),
  dayKey: z.string(),
  isReply: z.boolean(),
  hasReactions: z.boolean(),
  startsThread: z.boolean(),
}) satisfies Codec<T.FeedFoldEntry>;
export const FeedFoldRow = z.object({
  continues: z.boolean(),
  newDay: z.boolean(),
}) satisfies Codec<T.FeedFoldRow>;
export const SwitchTargetKind = z.enum(T.SwitchTargetKindValues) satisfies Codec<T.SwitchTargetKind>;
export const SwitchTarget = z.object({
  kind: SwitchTargetKind,
  id: z.string(),
  label: z.string(),
  hint: z.string(),
  unread: z.number(),
  at: z.number(),
}) satisfies Codec<T.SwitchTarget>;
export const ChannelSummary = z.object({
  unreadTotal: z.number(),
  unreadUnder: z.record(z.string(), z.number()),
}) satisfies Codec<T.ChannelSummary>;
export const Notify = z.enum(T.NotifyValues) satisfies Codec<T.Notify>;
export const Embed = z.object({
  url: z.string(),
  title: z.string(),
  description: z.string(),
  site: z.string(),
  image: z.string(),
}) satisfies Codec<T.Embed>;
export const Reaction = z.object({
  emoji: z.string(),
  by: z.array(z.string()),
}) satisfies Codec<T.Reaction>;
export const Actor = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("user"),
  id: z.string(),
  name: z.exactOptional(z.string()),
}), z.object({
  kind: z.literal("agent"),
  id: z.string(),
  role: AgentRole,
  name: z.exactOptional(z.string()),
  forUser: z.exactOptional(z.boolean()),
}), z.object({
  kind: z.literal("system"),
  id: z.string(),
  name: z.exactOptional(z.string()),
})]) satisfies Codec<T.Actor>;
export const MessageId = branded<T.MessageId>();
export const NoteId = branded<T.NoteId>();
export const NoteType = z.enum(T.NoteTypeValues) satisfies Codec<T.NoteType>;
export const NoteCard = z.object({
  id: NoteId,
  title: z.string(),
  noteType: NoteType,
  version: z.number(),
  note: z.string(),
}) satisfies Codec<T.NoteCard>;
export const NoteViewContext = z.object({
  noteId: NoteId,
  noteType: NoteType,
  title: z.string(),
  seq: z.exactOptional(z.number()),
  version: z.exactOptional(z.number()),
  activePath: z.exactOptional(z.string()),
  slideId: z.exactOptional(z.string()),
  slideIndex: z.exactOptional(z.number()),
  time: z.exactOptional(z.number()),
  activeArtboard: z.exactOptional(z.string()),
  activeDataset: z.exactOptional(z.string()),
  activeTab: z.exactOptional(z.string()),
  selectedIds: z.exactOptional(z.array(z.string())),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteViewContext>;
export const Outcome = z.enum(T.OutcomeValues) satisfies Codec<T.Outcome>;
export const SessionId = branded<T.SessionId>();
export const Spent = z.object({
  tokens: z.number(),
  cny: z.exactOptional(z.number()),
}) satisfies Codec<T.Spent>;
export const ChatMessage = z.object({
  id: MessageId,
  number: z.number(),
  channel: z.string(),
  from: z.string(),
  actor: Actor,
  name: z.string(),
  agent: z.exactOptional(z.string()),
  kind: MessageKind,
  text: z.string(),
  mentions: z.array(z.string()),
  session: z.exactOptional(SessionId),
  run: z.exactOptional(z.string()),
  outcome: Outcome.nullable(),
  spent: z.exactOptional(Spent),
  spoken: z.boolean(),
  sendKey: z.exactOptional(z.string()),
  at: z.number(),
  revision: z.number(),
  replyTo: z.exactOptional(z.number()),
  edited: z.exactOptional(z.number()),
  deleted: z.exactOptional(z.number()),
  pinned: z.exactOptional(z.number()),
  reactions: z.array(Reaction),
  attachments: z.array(Attachment),
  embeds: z.array(Embed),
  note: z.exactOptional(NoteCard),
  viewContext: z.exactOptional(NoteViewContext),
}) satisfies Codec<T.ChatMessage>;
export const ChannelType = z.enum(T.ChannelTypeValues) satisfies Codec<T.ChannelType>;
export const SubjectKind = z.enum(T.SubjectKindValues) satisfies Codec<T.SubjectKind>;
export const ChannelLast = z.object({
  from: z.string(),
  name: z.string(),
  text: z.string(),
  at: z.number(),
}) satisfies Codec<T.ChannelLast>;
export const Channel = z.object({
  id: z.string(),
  type: ChannelType,
  default: z.boolean(),
  peer: z.exactOptional(z.string()),
  orchestrator: z.exactOptional(z.string()),
  members: z.exactOptional(z.array(z.string())),
  parent: z.exactOptional(z.string()),
  category: z.string(),
  position: z.exactOptional(z.number()),
  archived: z.exactOptional(z.number()),
  notify: Notify,
  root: z.exactOptional(MessageId),
  rootNumber: z.exactOptional(z.number()),
  name: z.exactOptional(z.string()),
  description: z.string(),
  repo: z.exactOptional(z.string()),
  subjectKind: SubjectKind.nullable(),
  subjectId: z.exactOptional(z.string()),
  lastNumber: z.exactOptional(z.number()),
  replies: z.number(),
  read: z.exactOptional(z.number()),
  unread: z.exactOptional(z.number()),
  title: z.string(),
  last: z.exactOptional(ChannelLast),
  at: z.number(),
}) satisfies Codec<T.Channel>;
export const UserMention = z.object({
  message: ChatMessage,
  channel: z.string(),
  address: z.string(),
}) satisfies Codec<T.UserMention>;
export const Chat = z.object({
  channels: z.array(Channel),
  userMentions: z.array(UserMention),
}) satisfies Codec<T.Chat>;
export const ChannelEvent = z.discriminatedUnion("_tag", [z.object({
  _tag: z.literal("Message"),
  message: ChatMessage,
}), z.object({
  _tag: z.literal("Delta"),
  messageId: z.string(),
  chunk: z.string(),
}), z.object({
  _tag: z.literal("Reset"),
})]) satisfies Codec<T.ChannelEvent>;
export const ChannelCommand = z.object({
  name: z.string(),
  args: z.string(),
}) satisfies Codec<T.ChannelCommand>;
export const SayRequest = z.object({
  id: z.string(),
  text: z.string(),
  from: z.exactOptional(ParticipantId),
  fromName: z.exactOptional(z.string()),
  viewContext: z.exactOptional(NoteViewContext),
  replyTo: z.exactOptional(z.number()),
  attachments: z.exactOptional(z.array(z.string())),
  station: z.exactOptional(z.number()),
  agent: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  sendKey: z.exactOptional(z.string()),
  to: z.exactOptional(z.string()),
  command: z.exactOptional(ChannelCommand),
}) satisfies Codec<T.SayRequest>;
export const ChannelUpdate = z.object({
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  name: z.exactOptional(z.string()),
  category: z.exactOptional(z.string()),
  before: z.exactOptional(z.string()),
  members: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.ChannelUpdate>;
export const ChannelRequest = z.object({
  name: z.string(),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
}) satisfies Codec<T.ChannelRequest>;
export const ChatReadRequest = z.object({
  number: z.number(),
}) satisfies Codec<T.ChatReadRequest>;
export const MessageEdit = z.object({
  id: MessageId,
  text: z.string(),
  from: z.exactOptional(ParticipantId),
  attachments: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.MessageEdit>;
export const NotifyRequest = z.object({
  id: z.string(),
  notify: Notify,
}) satisfies Codec<T.NotifyRequest>;
export const ReactionSet = z.object({
  id: MessageId,
  emoji: z.string(),
  on: z.boolean(),
  from: z.exactOptional(ParticipantId),
}) satisfies Codec<T.ReactionSet>;
export const OnSet = z.object({
  id: z.string(),
  on: z.boolean(),
}) satisfies Codec<T.OnSet>;
export const MessageSearch = z.object({
  text: z.string(),
  channel: z.exactOptional(z.string()),
}) satisfies Codec<T.MessageSearch>;
export const ChannelUnread = z.object({
  channel: z.string(),
  unread: z.number(),
  mentionsYou: z.boolean(),
  latest: z.exactOptional(z.string()),
}) satisfies Codec<T.ChannelUnread>;
export const MessageHit = z.object({
  message: ChatMessage,
  channel: z.string(),
  address: z.string(),
}) satisfies Codec<T.MessageHit>;
export const FactMessageChanged = z.object({
  type: z.literal("messageChanged"),
  at: z.number(),
  message: ChatMessage,
  thread: z.exactOptional(z.string()),
  answers: z.exactOptional(SessionId),
}) satisfies Codec<T.FactMessageChanged>;
export const FactChannelChanged = z.object({
  type: z.literal("channelChanged"),
  at: z.number(),
  channel: Channel,
}) satisfies Codec<T.FactChannelChanged>;
export const FactChannelRemoved = z.object({
  type: z.literal("channelRemoved"),
  at: z.number(),
  id: z.string(),
}) satisfies Codec<T.FactChannelRemoved>;
export const FactUserMentionsChanged = z.object({
  type: z.literal("userMentionsChanged"),
  at: z.number(),
  mentions: z.array(UserMention),
}) satisfies Codec<T.FactUserMentionsChanged>;
export const ChannelUpdateInput = z.object({
  id: z.string(),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  name: z.exactOptional(z.string()),
  category: z.exactOptional(z.string()),
  before: z.exactOptional(z.string()),
  members: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.ChannelUpdateInput>;
export const ChannelDefaultSetInput = z.object({
  id: z.string(),
}) satisfies Codec<T.ChannelDefaultSetInput>;
export const ChannelMessageListInput = z.object({
  id: z.string(),
  before: z.exactOptional(z.number()),
  limit: z.exactOptional(z.number()),
}) satisfies Codec<T.ChannelMessageListInput>;
export const ChannelMarkReadInput = z.object({
  id: z.string(),
  number: z.number(),
  from: z.exactOptional(ParticipantId),
}) satisfies Codec<T.ChannelMarkReadInput>;
export const ChannelMessageDeleteInput = z.object({
  id: MessageId,
}) satisfies Codec<T.ChannelMessageDeleteInput>;
export const ChannelPinSetInput = z.object({
  id: MessageId,
  on: z.boolean(),
}) satisfies Codec<T.ChannelPinSetInput>;
export const ChannelPinListInput = z.object({
  id: z.string(),
}) satisfies Codec<T.ChannelPinListInput>;
export const ChannelThreadCreateInput = z.object({
  id: MessageId,
  requestKey: z.exactOptional(z.string()),
}) satisfies Codec<T.ChannelThreadCreateInput>;
export const ChannelDirectCreateInput = z.object({
  agent: z.string(),
  from: z.exactOptional(ParticipantId),
}) satisfies Codec<T.ChannelDirectCreateInput>;
export const ChannelMarkUnreadInput = z.object({
  id: z.string(),
  number: z.number(),
  from: z.exactOptional(ParticipantId),
}) satisfies Codec<T.ChannelMarkUnreadInput>;
export const IssueId = branded<T.IssueId>();
export const SuggestionId = branded<T.SuggestionId>();
export const Validation = z.object({
  problem: z.string(),
}) satisfies Codec<T.Validation>;
export const ActorKind = z.enum(T.ActorKindValues) satisfies Codec<T.ActorKind>;
export const Retry = z.object({
  attempt: z.number(),
  of: z.exactOptional(z.number()),
}) satisfies Codec<T.Retry>;
export const Preview = z.object({
  does: z.array(z.string()),
}) satisfies Codec<T.Preview>;
export const Applied = z.object({
  seq: z.number(),
}) satisfies Codec<T.Applied>;
export const KeySource = z.enum(T.KeySourceValues) satisfies Codec<T.KeySource>;
export const KeyStatus = z.object({
  source: KeySource.nullable(),
  hint: z.exactOptional(z.string()),
}) satisfies Codec<T.KeyStatus>;
export const Locale = z.enum(T.LocaleValues) satisfies Codec<T.Locale>;
export const CompareAnnotationSide = z.enum(T.CompareAnnotationSideValues) satisfies Codec<T.CompareAnnotationSide>;
export const CompareAnnotationTone = z.enum(T.CompareAnnotationToneValues) satisfies Codec<T.CompareAnnotationTone>;
export const CompareImage = z.object({
  attachment: z.exactOptional(z.string()),
  url: z.exactOptional(z.string()),
  label: z.exactOptional(z.string()),
}) satisfies Codec<T.CompareImage>;
export const CompareAnnotation = z.object({
  n: z.number(),
  side: z.exactOptional(CompareAnnotationSide),
  rect: z.tuple([z.number(), z.number(), z.number(), z.number()]),
  tone: z.exactOptional(CompareAnnotationTone),
  note: z.string(),
}) satisfies Codec<T.CompareAnnotation>;
export const CompareSpec = z.object({
  title: z.exactOptional(z.string()),
  before: z.exactOptional(CompareImage),
  after: z.exactOptional(CompareImage),
  image: z.exactOptional(CompareImage),
  annotations: z.exactOptional(z.array(CompareAnnotation)),
}) satisfies Codec<T.CompareSpec>;
export const CompareMarkdownSegment = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("markdown"),
  text: z.string(),
}), z.object({
  kind: z.literal("compare"),
  raw: z.string(),
  spec: CompareSpec,
})]) satisfies Codec<T.CompareMarkdownSegment>;
export const ConnectorID = z.enum(T.ConnectorIDValues) satisfies Codec<T.ConnectorID>;
export const ConnectorState = z.enum(T.ConnectorStateValues) satisfies Codec<T.ConnectorState>;
export const ConnectorStatus = z.object({
  id: ConnectorID,
  state: ConnectorState,
  qr: z.string(),
  pairCode: z.string(),
  channel: z.exactOptional(z.string()),
  user: z.exactOptional(z.string()),
  since: z.exactOptional(z.number()),
  lastInbound: z.exactOptional(z.number()),
  pausedUntil: z.exactOptional(z.number()),
  pending: z.number(),
  error: z.string(),
}) satisfies Codec<T.ConnectorStatus>;
export const ConnectorLogin = z.object({
  force: z.exactOptional(z.boolean()),
  appId: z.exactOptional(z.string()),
  secret: z.exactOptional(z.string()),
}) satisfies Codec<T.ConnectorLogin>;
export const VerifyRequest = z.object({
  code: z.string(),
}) satisfies Codec<T.VerifyRequest>;
export const ConnectorsChannelRequest = z.object({
  channel: z.string(),
}) satisfies Codec<T.ConnectorsChannelRequest>;
export const FactConnectorChanged = z.object({
  type: z.literal("connectorChanged"),
  at: z.number(),
  status: ConnectorStatus,
}) satisfies Codec<T.FactConnectorChanged>;
export const ConnectorLoginInput = z.object({
  id: z.string(),
  force: z.exactOptional(z.boolean()),
  appId: z.exactOptional(z.string()),
  secret: z.exactOptional(z.string()),
}) satisfies Codec<T.ConnectorLoginInput>;
export const ConnectorVerifyInput = z.object({
  id: z.string(),
  code: z.string(),
}) satisfies Codec<T.ConnectorVerifyInput>;
export const ConnectorLogoutInput = z.object({
  id: z.string(),
}) satisfies Codec<T.ConnectorLogoutInput>;
export const ConnectorChannelSetInput = z.object({
  id: z.string(),
  channel: z.string(),
}) satisfies Codec<T.ConnectorChannelSetInput>;
export const CallState = z.enum(T.CallStateValues) satisfies Codec<T.CallState>;
export const Repo = z.object({
  path: z.string(),
  commits: z.number(),
}) satisfies Codec<T.Repo>;
export const CommitCount = z.object({
  total: z.number(),
  repos: z.array(Repo),
}) satisfies Codec<T.CommitCount>;
export const CronWhenDaily = z.object({
  kind: z.literal("daily"),
  time: z.string(),
}) satisfies Codec<T.CronWhenDaily>;
export const CronWhenEvery = z.object({
  kind: z.literal("every"),
  minutes: z.number(),
}) satisfies Codec<T.CronWhenEvery>;
export const CronWhenExpr = z.object({
  kind: z.literal("cron"),
  expr: z.string(),
}) satisfies Codec<T.CronWhenExpr>;
export const CronWhenOnce = z.object({
  kind: z.literal("once"),
  at: z.number(),
}) satisfies Codec<T.CronWhenOnce>;
export const CronWhenWeekly = z.object({
  kind: z.literal("weekly"),
  days: z.array(z.number()),
  time: z.string(),
}) satisfies Codec<T.CronWhenWeekly>;
export const CronWhen = z.discriminatedUnion("kind", [CronWhenOnce, CronWhenEvery, CronWhenDaily, CronWhenWeekly, CronWhenExpr]) satisfies Codec<T.CronWhen>;
export const Cron = z.object({
  id: z.string(),
  name: z.string(),
  text: z.string(),
  channel: z.string(),
  agent: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  when: CronWhen,
  tz: z.string(),
  enabled: z.boolean(),
  created: z.number(),
  lastRun: z.exactOptional(z.number()),
  by: ActorKind,
  pending: z.boolean(),
}) satisfies Codec<T.Cron>;
export const InboxFromOrchestrator = z.object({
  kind: z.literal("orchestrator"),
}) satisfies Codec<T.InboxFromOrchestrator>;
export const InboxFromRuntime = z.object({
  kind: z.literal("runtime"),
}) satisfies Codec<T.InboxFromRuntime>;
export const InboxFromSession = z.object({
  kind: z.literal("session"),
  id: SessionId,
  name: z.string(),
  agent: z.string(),
}) satisfies Codec<T.InboxFromSession>;
export const InboxFrom = z.discriminatedUnion("kind", [InboxFromSession, InboxFromOrchestrator, InboxFromRuntime]) satisfies Codec<T.InboxFrom>;
export const InboxKind = z.enum(T.InboxKindValues) satisfies Codec<T.InboxKind>;
export const InboxTargetChat = z.object({
  kind: z.literal("chat"),
  channel: z.string(),
}) satisfies Codec<T.InboxTargetChat>;
export const InboxTargetIssue = z.object({
  kind: z.literal("issue"),
  id: IssueId,
}) satisfies Codec<T.InboxTargetIssue>;
export const InboxTargetRuntime = z.object({
  kind: z.literal("runtime"),
  taskId: z.string(),
  sessionId: z.exactOptional(SessionId),
}) satisfies Codec<T.InboxTargetRuntime>;
export const InboxTargetSession = z.object({
  kind: z.literal("session"),
  id: SessionId,
}) satisfies Codec<T.InboxTargetSession>;
export const InboxTarget = z.discriminatedUnion("kind", [InboxTargetSession, InboxTargetIssue, InboxTargetChat, InboxTargetRuntime]) satisfies Codec<T.InboxTarget>;
export const InboxWords = z.object({
  label: z.string(),
  title: z.string(),
  body: z.string(),
  tray: z.string(),
}) satisfies Codec<T.InboxWords>;
export const InboxItem = z.object({
  id: z.string(),
  kind: InboxKind,
  from: InboxFrom,
  who: z.string(),
  text: z.string(),
  at: z.number(),
  target: InboxTarget,
  words: InboxWords,
}) satisfies Codec<T.InboxItem>;
export const AcceptanceProgress = z.object({
  passed: z.number(),
  failed: z.number(),
  pending: z.number(),
  notApplicable: z.number(),
  total: z.number(),
}) satisfies Codec<T.AcceptanceProgress>;
export const ActorRef = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("user"),
  id: z.string(),
}), z.object({
  kind: z.literal("agent"),
  id: z.string(),
})]) satisfies Codec<T.ActorRef>;
export const Execution = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("worker"),
  session: SessionId,
  startedAt: z.number(),
}), z.object({
  kind: z.literal("orchestrator"),
  session: z.string(),
  startedAt: z.number(),
})]) satisfies Codec<T.Execution>;
export const Assignment = z.object({
  id: z.string(),
  issue: IssueId,
  agent: z.string(),
  assignedAt: z.number(),
  endedAt: z.exactOptional(z.number()),
  executions: z.array(Execution),
}) satisfies Codec<T.Assignment>;
export const Conflict = z.object({
  base: z.string(),
  files: z.array(z.string()),
}) satisfies Codec<T.Conflict>;
export const Deliverable = z.enum(T.DeliverableValues) satisfies Codec<T.Deliverable>;
export const ReviewRevision = z.object({
  baseCommit: z.string(),
  tree: z.string(),
}) satisfies Codec<T.ReviewRevision>;
export const CodeReview = z.object({
  at: z.number(),
  revision: ReviewRevision,
}) satisfies Codec<T.CodeReview>;
export const ProjectCheckStatus = z.enum(T.ProjectCheckStatusValues) satisfies Codec<T.ProjectCheckStatus>;
export const ProjectCheckReceipt = z.object({
  targetBranch: z.string(),
  targetCommit: z.string(),
  sourceTree: z.string(),
  candidateCommit: z.string(),
  candidateTree: z.string(),
  status: ProjectCheckStatus,
  command: z.exactOptional(z.string()),
  output: z.exactOptional(z.string()),
}) satisfies Codec<T.ProjectCheckReceipt>;
export const DeliveryEvidence = z.object({
  reviews: z.array(CodeReview),
  check: z.exactOptional(ProjectCheckReceipt),
  mergedCommit: z.exactOptional(z.string()),
}) satisfies Codec<T.DeliveryEvidence>;
export const DeliveryReceipt = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("pull_request"),
  url: z.string(),
  number: z.exactOptional(z.number()),
  branch: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}), z.object({
  kind: z.literal("commit"),
  sha: z.string(),
  branch: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}), z.object({
  kind: z.literal("note"),
  noteId: NoteId,
  title: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}), z.object({
  kind: z.literal("answer"),
  summary: z.string(),
})]) satisfies Codec<T.DeliveryReceipt>;
export const Finding = z.object({
  id: z.string(),
  text: z.string(),
  at: z.number(),
  resolved: z.boolean(),
}) satisfies Codec<T.Finding>;
export const IssueAnswer = z.object({
  conclusion: z.string(),
  evidence: z.array(z.string()),
  unsure: z.array(z.string()),
  next: z.array(z.string()),
}) satisfies Codec<T.IssueAnswer>;
export const IssueCanceled = z.enum(T.IssueCanceledValues) satisfies Codec<T.IssueCanceled>;
export const IssueConstraints = z.object({
  check: z.exactOptional(z.string()),
  scope: z.array(z.string()),
  acceptance: z.boolean(),
}) satisfies Codec<T.IssueConstraints>;
export const IssueLastRun = z.object({
  startedAt: z.number(),
  endedAt: z.exactOptional(z.number()),
  outcome: z.exactOptional(Outcome),
}) satisfies Codec<T.IssueLastRun>;
export const HumanPauseSource = z.enum(T.HumanPauseSourceValues) satisfies Codec<T.HumanPauseSource>;
export const ResumeCondition = z.enum(T.ResumeConditionValues) satisfies Codec<T.ResumeCondition>;
export const HumanPause = z.object({
  source: HumanPauseSource,
  clearCondition: ResumeCondition,
  pausedAt: z.number(),
  sessionId: z.exactOptional(z.string()),
  note: z.exactOptional(z.string()),
}) satisfies Codec<T.HumanPause>;
export const MandateStrength = z.enum(T.MandateStrengthValues) satisfies Codec<T.MandateStrength>;
export const IssueMandate = z.object({
  originTriggerId: z.exactOptional(z.string()),
  strength: MandateStrength,
  maxBotReviewRounds: z.number(),
  autoSubmitPr: z.boolean(),
  pause: z.exactOptional(HumanPause),
}) satisfies Codec<T.IssueMandate>;
export const IssueMove = z.enum(T.IssueMoveValues) satisfies Codec<T.IssueMove>;
export const IssueStatus = z.enum(T.IssueStatusValues) satisfies Codec<T.IssueStatus>;
export const IssueMoveOption = z.object({
  to: IssueStatus,
  does: IssueMove,
}) satisfies Codec<T.IssueMoveOption>;
export const IssueRefining = z.object({
  session: SessionId,
  name: z.string(),
}) satisfies Codec<T.IssueRefining>;
export const IssueRelationKind = z.enum(T.IssueRelationKindValues) satisfies Codec<T.IssueRelationKind>;
export const IssueRelation = z.object({
  kind: IssueRelationKind,
  issue: IssueId,
}) satisfies Codec<T.IssueRelation>;
export const IssueAct = z.enum(T.IssueActValues) satisfies Codec<T.IssueAct>;
export const ActWords = z.enum(T.ActWordsValues) satisfies Codec<T.ActWords>;
export const IssueAction = z.discriminatedUnion("does", [z.object({
  does: z.literal("move"),
  act: IssueAct,
  status: IssueStatus,
  words: ActWords,
}), z.object({
  does: z.literal("say"),
  act: IssueAct,
}), z.object({
  does: z.literal("stop"),
  act: IssueAct,
})]) satisfies Codec<T.IssueAction>;
export const IssuePromptKind = z.enum(T.IssuePromptKindValues) satisfies Codec<T.IssuePromptKind>;
export const IssueStageKind = z.enum(T.IssueStageKindValues) satisfies Codec<T.IssueStageKind>;
export const StuckReason = z.enum(T.StuckReasonValues) satisfies Codec<T.StuckReason>;
export const IssueStage = z.object({
  state: IssueStageKind,
  since: z.exactOptional(z.number()),
  stuck: z.exactOptional(StuckReason),
  lead: z.exactOptional(IssueAct),
  acts: z.array(IssueAction),
  prompt: z.exactOptional(IssuePromptKind),
}) satisfies Codec<T.IssueStage>;
export const Landing = z.enum(T.LandingValues) satisfies Codec<T.Landing>;
export const Priority = z.enum(T.PriorityValues) satisfies Codec<T.Priority>;
export const PullRequestState = z.enum(T.PullRequestStateValues) satisfies Codec<T.PullRequestState>;
export const PullRequest = z.object({
  url: z.string(),
  number: z.number(),
  state: PullRequestState,
}) satisfies Codec<T.PullRequest>;
export const Question = z.object({
  question: z.string(),
  options: z.array(z.string()),
}) satisfies Codec<T.Question>;
export const Issue = z.object({
  constraints: z.exactOptional(IssueConstraints),
  id: IssueId,
  number: z.number(),
  title: z.string(),
  description: z.string(),
  mandate: IssueMandate,
  conflict: z.exactOptional(Conflict),
  repo: z.exactOptional(z.string()),
  machineId: z.exactOptional(z.string()),
  assignments: z.array(Assignment),
  assignedAgent: z.exactOptional(z.string()),
  sessions: z.exactOptional(z.array(SessionId)),
  priority: Priority,
  rank: z.exactOptional(z.number()),
  createdAt: z.number(),
  queuedAt: z.exactOptional(z.number()),
  closedAt: z.exactOptional(z.number()),
  delivered: z.exactOptional(Landing),
  canceled: z.exactOptional(IssueCanceled),
  parent: z.exactOptional(IssueId),
  blockedBy: z.array(IssueId),
  cron: z.exactOptional(z.string()),
  status: IssueStatus,
  moves: z.array(IssueMoveOption),
  pullRequest: z.exactOptional(PullRequest),
  deliver: Deliverable,
  reviewedAt: z.exactOptional(z.number()),
  deliveryEvidence: z.exactOptional(DeliveryEvidence),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
  findings: z.array(Finding),
  questions: z.array(Question),
  refining: z.exactOptional(IssueRefining),
  lastRun: z.exactOptional(IssueLastRun),
  answer: z.exactOptional(IssueAnswer),
  stage: IssueStage,
  attachments: z.exactOptional(z.array(Attachment)),
  tags: z.exactOptional(z.array(z.string())),
  startAt: z.exactOptional(z.number()),
  dueAt: z.exactOptional(z.number()),
  owner: z.exactOptional(ActorRef),
  relations: z.exactOptional(z.array(IssueRelation)),
  projects: z.exactOptional(z.array(z.string())),
  bodyNoteId: NoteId,
  acceptanceNoteId: z.exactOptional(NoteId),
  acceptance: z.exactOptional(AcceptanceProgress),
}) satisfies Codec<T.Issue>;
export const MachinePlatform = z.enum(T.MachinePlatformValues) satisfies Codec<T.MachinePlatform>;
export const MachineStatus = z.enum(T.MachineStatusValues) satisfies Codec<T.MachineStatus>;
export const Machine = z.object({
  id: z.string(),
  name: z.string(),
  here: z.boolean(),
  online: z.boolean(),
  joinedAt: z.number(),
  platform: z.exactOptional(MachinePlatform),
  status: z.exactOptional(MachineStatus),
  ephemeral: z.exactOptional(z.boolean()),
  runtimes: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.Machine>;
export const MediaAudioFormat = z.enum(T.MediaAudioFormatValues) satisfies Codec<T.MediaAudioFormat>;
export const MediaAudioMetadataSource = z.enum(T.MediaAudioMetadataSourceValues) satisfies Codec<T.MediaAudioMetadataSource>;
export const MediaAudioMetadata = z.object({
  source: MediaAudioMetadataSource,
  sampleRate: z.exactOptional(z.number()),
  duration: z.exactOptional(z.number()),
  channels: z.exactOptional(z.number()),
  bitDepth: z.exactOptional(z.number()),
}) satisfies Codec<T.MediaAudioMetadata>;
export const MediaAudioSegment = z.object({
  speaker: z.string(),
  text: z.string(),
  start: z.number(),
  end: z.number(),
}) satisfies Codec<T.MediaAudioSegment>;
export const MediaAudioVoice = z.object({
  id: z.string(),
  name: z.string(),
  createdAtSeconds: z.number(),
}) satisfies Codec<T.MediaAudioVoice>;
export const MediaAudioResult = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("clone"),
  voice: MediaAudioVoice,
}), z.object({
  kind: z.literal("transcription"),
  text: z.string(),
  segments: z.array(MediaAudioSegment),
})]) satisfies Codec<T.MediaAudioResult>;
export const MediaAudioUsage = z.object({
  inputCharacters: z.exactOptional(z.number()),
  promptTokens: z.exactOptional(z.number()),
  completionTokens: z.exactOptional(z.number()),
  totalTokens: z.exactOptional(z.number()),
  inputAudioSeconds: z.exactOptional(z.number()),
}) satisfies Codec<T.MediaAudioUsage>;
export const MediaCloneRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  input: z.string(),
  name: z.exactOptional(z.string()),
  consent: z.literal(true),
}) satisfies Codec<T.MediaCloneRequest>;
export const MediaInputKind = z.enum(T.MediaInputKindValues) satisfies Codec<T.MediaInputKind>;
export const MediaInputReference = z.object({
  id: z.string(),
  kind: MediaInputKind,
  name: z.string(),
  mime: z.string(),
  size: z.number(),
  hash: z.string(),
}) satisfies Codec<T.MediaInputReference>;
export const MediaPhase = z.enum(T.MediaPhaseValues) satisfies Codec<T.MediaPhase>;
export const MediaSource = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("user"),
}), z.object({
  kind: z.literal("orchestrator"),
  agent: z.string(),
  channel: z.string(),
})]) satisfies Codec<T.MediaSource>;
export const MediaSpeakersRequestSegments = z.object({
  speaker: z.string(),
  text: z.string(),
}) satisfies Codec<T.MediaSpeakersRequestSegments>;
export const MediaSpeakersRequestSpeakers = z.object({
  id: z.string(),
  voice: z.string(),
}) satisfies Codec<T.MediaSpeakersRequestSpeakers>;
export const MediaSpeakersRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  speakers: z.array(MediaSpeakersRequestSpeakers),
  segments: z.array(MediaSpeakersRequestSegments),
  format: MediaAudioFormat,
}) satisfies Codec<T.MediaSpeakersRequest>;
export const MediaTranscriptionRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  input: z.string(),
  allowUpload: z.literal(true),
  diarize: z.exactOptional(z.boolean()),
  keyterms: z.exactOptional(z.array(z.string())),
  streaming: z.exactOptional(z.boolean()),
}) satisfies Codec<T.MediaTranscriptionRequest>;
export const MediaVoiceDesignRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  text: z.string(),
  instruction: z.string(),
  format: MediaAudioFormat,
}) satisfies Codec<T.MediaVoiceDesignRequest>;
export const MediaAudioJob = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("speakers"),
  id: z.string(),
  prompt: z.string(),
  model: z.string(),
  connection: z.string(),
  revision: z.number(),
  source: MediaSource,
  phase: MediaPhase,
  phaseText: z.string(),
  problem: z.string(),
  format: MediaAudioFormat.nullable(),
  contentType: z.string().nullable(),
  metadata: z.exactOptional(MediaAudioMetadata),
  usage: z.exactOptional(MediaAudioUsage),
  input: MediaInputReference.nullable(),
  resultInput: MediaInputReference.nullable(),
  attachment: z.exactOptional(Attachment),
  previewInput: z.string().nullable(),
  result: MediaAudioResult.nullable(),
  canCancel: z.boolean(),
  canRetryDownload: z.boolean(),
  canResume: z.boolean(),
  canCleanup: z.boolean(),
  canRelease: z.boolean(),
  createdAt: z.number(),
  updatedAt: z.number(),
  request: MediaSpeakersRequest,
}), z.object({
  kind: z.literal("voiceDesign"),
  id: z.string(),
  prompt: z.string(),
  model: z.string(),
  connection: z.string(),
  revision: z.number(),
  source: MediaSource,
  phase: MediaPhase,
  phaseText: z.string(),
  problem: z.string(),
  format: MediaAudioFormat.nullable(),
  contentType: z.string().nullable(),
  metadata: z.exactOptional(MediaAudioMetadata),
  usage: z.exactOptional(MediaAudioUsage),
  input: MediaInputReference.nullable(),
  resultInput: MediaInputReference.nullable(),
  attachment: z.exactOptional(Attachment),
  previewInput: z.string().nullable(),
  result: MediaAudioResult.nullable(),
  canCancel: z.boolean(),
  canRetryDownload: z.boolean(),
  canResume: z.boolean(),
  canCleanup: z.boolean(),
  canRelease: z.boolean(),
  createdAt: z.number(),
  updatedAt: z.number(),
  request: MediaVoiceDesignRequest,
}), z.object({
  kind: z.literal("clone"),
  id: z.string(),
  prompt: z.string(),
  model: z.string(),
  connection: z.string(),
  revision: z.number(),
  source: MediaSource,
  phase: MediaPhase,
  phaseText: z.string(),
  problem: z.string(),
  format: MediaAudioFormat.nullable(),
  contentType: z.string().nullable(),
  metadata: z.exactOptional(MediaAudioMetadata),
  usage: z.exactOptional(MediaAudioUsage),
  input: MediaInputReference.nullable(),
  resultInput: MediaInputReference.nullable(),
  attachment: z.exactOptional(Attachment),
  previewInput: z.string().nullable(),
  result: MediaAudioResult.nullable(),
  canCancel: z.boolean(),
  canRetryDownload: z.boolean(),
  canResume: z.boolean(),
  canCleanup: z.boolean(),
  canRelease: z.boolean(),
  createdAt: z.number(),
  updatedAt: z.number(),
  request: MediaCloneRequest,
}), z.object({
  kind: z.literal("transcription"),
  id: z.string(),
  prompt: z.string(),
  model: z.string(),
  connection: z.string(),
  revision: z.number(),
  source: MediaSource,
  phase: MediaPhase,
  phaseText: z.string(),
  problem: z.string(),
  format: MediaAudioFormat.nullable(),
  contentType: z.string().nullable(),
  metadata: z.exactOptional(MediaAudioMetadata),
  usage: z.exactOptional(MediaAudioUsage),
  input: MediaInputReference.nullable(),
  resultInput: MediaInputReference.nullable(),
  attachment: z.exactOptional(Attachment),
  previewInput: z.string().nullable(),
  result: MediaAudioResult.nullable(),
  canCancel: z.boolean(),
  canRetryDownload: z.boolean(),
  canResume: z.boolean(),
  canCleanup: z.boolean(),
  canRelease: z.boolean(),
  createdAt: z.number(),
  updatedAt: z.number(),
  request: MediaTranscriptionRequest,
})]) satisfies Codec<T.MediaAudioJob>;
export const MediaImageJobKind = z.enum(T.MediaImageJobKindValues) satisfies Codec<T.MediaImageJobKind>;
export const MediaImageUsage = z.object({
  images: z.number(),
  width: z.number(),
  height: z.number(),
}) satisfies Codec<T.MediaImageUsage>;
export const MediaImageJob = z.object({
  kind: MediaImageJobKind,
  id: z.string(),
  prompt: z.string(),
  model: z.string(),
  connection: z.string(),
  revision: z.number(),
  source: MediaSource,
  usage: z.exactOptional(MediaImageUsage),
  phase: MediaPhase,
  phaseText: z.string(),
  problem: z.string(),
  attachment: z.exactOptional(Attachment),
  canCancel: z.boolean(),
  canRetryDownload: z.boolean(),
  createdAt: z.number(),
  updatedAt: z.number(),
}) satisfies Codec<T.MediaImageJob>;
export const MediaSpeechJobKind = z.enum(T.MediaSpeechJobKindValues) satisfies Codec<T.MediaSpeechJobKind>;
export const MediaSpeechJob = z.object({
  kind: MediaSpeechJobKind,
  id: z.string(),
  prompt: z.string(),
  model: z.string(),
  connection: z.string(),
  revision: z.number(),
  source: MediaSource,
  voice: z.string(),
  format: MediaAudioFormat,
  contentType: z.exactOptional(z.string()),
  metadata: z.exactOptional(MediaAudioMetadata),
  usage: z.exactOptional(MediaAudioUsage),
  canResume: z.exactOptional(z.boolean()),
  canRelease: z.boolean(),
  phase: MediaPhase,
  phaseText: z.string(),
  problem: z.string(),
  attachment: z.exactOptional(Attachment),
  resultInput: MediaInputReference.nullable(),
  canCancel: z.boolean(),
  canRetryDownload: z.boolean(),
  createdAt: z.number(),
  updatedAt: z.number(),
}) satisfies Codec<T.MediaSpeechJob>;
export const MediaCleanup = z.enum(T.MediaCleanupValues) satisfies Codec<T.MediaCleanup>;
export const MediaUnderstandingAuthorization = z.object({
  channel: z.string(),
  expiresAt: z.number(),
}) satisfies Codec<T.MediaUnderstandingAuthorization>;
export const MediaUnderstandingJobKind = z.enum(T.MediaUnderstandingJobKindValues) satisfies Codec<T.MediaUnderstandingJobKind>;
export const MediaUnderstandingPhase = z.enum(T.MediaUnderstandingPhaseValues) satisfies Codec<T.MediaUnderstandingPhase>;
export const MediaUnderstandingResultIncompleteReason = z.enum(T.MediaUnderstandingResultIncompleteReasonValues) satisfies Codec<T.MediaUnderstandingResultIncompleteReason>;
export const MediaUnderstandingResultUsage = z.object({
  inputTokens: z.number(),
  outputTokens: z.number(),
  totalTokens: z.number(),
}) satisfies Codec<T.MediaUnderstandingResultUsage>;
export const MediaUnderstandingStatus = z.enum(T.MediaUnderstandingStatusValues) satisfies Codec<T.MediaUnderstandingStatus>;
export const MediaUnderstandingResult = z.object({
  model: z.string(),
  text: z.string(),
  status: MediaUnderstandingStatus,
  incompleteReason: MediaUnderstandingResultIncompleteReason.nullable(),
  usage: MediaUnderstandingResultUsage,
}) satisfies Codec<T.MediaUnderstandingResult>;
export const MediaUnderstandingJob = z.object({
  kind: MediaUnderstandingJobKind,
  id: z.string(),
  prompt: z.string(),
  inputs: z.array(MediaInputReference),
  model: z.string(),
  connection: z.string(),
  revision: z.number(),
  source: MediaSource,
  authorization: MediaUnderstandingAuthorization.nullable(),
  phase: MediaUnderstandingPhase,
  phaseText: z.string(),
  problem: z.string(),
  result: MediaUnderstandingResult.nullable(),
  cleanup: MediaCleanup,
  cleanupText: z.string(),
  canCancel: z.boolean(),
  canCleanup: z.boolean(),
  canRetryDownload: z.literal(false),
  createdAt: z.number(),
  updatedAt: z.number(),
}) satisfies Codec<T.MediaUnderstandingJob>;
export const MediaJob = z.union([MediaImageJob, MediaUnderstandingJob, MediaSpeechJob, MediaAudioJob]) satisfies Codec<T.MediaJob>;
export const AgentTally = z.object({
  hired: z.number(),
  harvested: z.number(),
  failed: z.number(),
}) satisfies Codec<T.AgentTally>;
export const DailyTaskKind = z.enum(T.DailyTaskKindValues) satisfies Codec<T.DailyTaskKind>;
export const DailyTask = z.object({
  id: z.string(),
  kind: DailyTaskKind,
  title: z.string(),
  detail: z.string(),
  progress: z.number(),
  target: z.number(),
  rewardCoins: z.number(),
  completed: z.boolean(),
  settled: z.boolean(),
  settledAt: z.exactOptional(z.number()),
}) satisfies Codec<T.DailyTask>;
export const DailyTaskBoard = z.object({
  day: z.string(),
  tasks: z.array(DailyTask),
  settledCoinsToday: z.number(),
}) satisfies Codec<T.DailyTaskBoard>;
export const ProgressTitle = z.object({
  id: z.string(),
  tier: z.number(),
}) satisfies Codec<T.ProgressTitle>;
export const Unlock = z.object({
  id: z.string(),
  tier: z.number(),
  at: z.number(),
}) satisfies Codec<T.Unlock>;
export const Progress = z.object({
  coins: z.number(),
  streak: z.number(),
  bestStreak: z.number(),
  counts: z.record(z.string(), z.number()),
  unlocked: z.array(Unlock),
  title: z.exactOptional(ProgressTitle),
  agents: z.record(z.string(), AgentTally),
  multiplier: z.exactOptional(z.number()),
  purchased: z.exactOptional(z.array(z.string())),
  daily: z.exactOptional(DailyTaskBoard),
}) satisfies Codec<T.Progress>;
export const ContextRef = z.object({
  kind: z.literal("channel"),
  id: z.string(),
}) satisfies Codec<T.ContextRef>;
export const SessionPermissionMode = z.enum(T.SessionPermissionModeValues) satisfies Codec<T.SessionPermissionMode>;
export const ExecutionPolicy = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("directCwd"),
  repo: z.exactOptional(z.string()),
  permissionMode: SessionPermissionMode,
}), z.object({
  kind: z.literal("sandboxDir"),
})]) satisfies Codec<T.ExecutionPolicy>;
export const LastRun = z.object({
  needsReconciliation: z.exactOptional(z.boolean()),
  outcome: Outcome,
  summary: z.string(),
  at: z.number(),
  spent: z.exactOptional(Spent),
  answer: z.exactOptional(IssueAnswer),
  fix: z.exactOptional(Missing),
}) satisfies Codec<T.LastRun>;
export const SessionClose = z.enum(T.SessionCloseValues) satisfies Codec<T.SessionClose>;
export const PhaseClosed = z.object({
  _tag: z.literal("closed"),
  at: z.number(),
  closed: SessionClose,
}) satisfies Codec<T.PhaseClosed>;
export const PhaseDone = z.object({
  _tag: z.literal("done"),
}) satisfies Codec<T.PhaseDone>;
export const PhaseFailed = z.object({
  _tag: z.literal("failed"),
}) satisfies Codec<T.PhaseFailed>;
export const PhaseResting = z.object({
  _tag: z.literal("resting"),
}) satisfies Codec<T.PhaseResting>;
export const SessionAction = z.enum(T.SessionActionValues) satisfies Codec<T.SessionAction>;
export const Doing = z.object({
  action: SessionAction,
  label: z.string(),
}) satisfies Codec<T.Doing>;
export const PhaseWorking = z.object({
  _tag: z.literal("working"),
  since: z.number(),
  quietSince: z.exactOptional(z.number()),
  retry: z.exactOptional(Retry),
  doing: Doing,
}) satisfies Codec<T.PhaseWorking>;
export const Phase = z.discriminatedUnion("_tag", [PhaseWorking, PhaseDone, PhaseFailed, PhaseResting, PhaseClosed]) satisfies Codec<T.Phase>;
export const SessionController = z.enum(T.SessionControllerValues) satisfies Codec<T.SessionController>;
export const SessionMode = z.enum(T.SessionModeValues) satisfies Codec<T.SessionMode>;
export const SubagentStatus = z.enum(T.SubagentStatusValues) satisfies Codec<T.SubagentStatus>;
export const SubagentStepStatus = z.enum(T.SubagentStepStatusValues) satisfies Codec<T.SubagentStepStatus>;
export const SubagentStep = z.object({
  step: z.string(),
  status: SubagentStepStatus,
}) satisfies Codec<T.SubagentStep>;
export const ToolAction = z.enum(T.ToolActionValues) satisfies Codec<T.ToolAction>;
export const SubagentThread = z.object({
  threadId: z.string(),
  agentName: z.exactOptional(z.string()),
  parentThreadId: z.exactOptional(z.string()),
  turnId: z.exactOptional(z.string()),
  steps: z.exactOptional(z.array(SubagentStep)),
  task: z.exactOptional(z.string()),
  status: z.exactOptional(SubagentStatus),
  lastActivity: z.exactOptional(z.string()),
  lastAction: z.exactOptional(ToolAction),
  updatedAt: z.number(),
}) satisfies Codec<T.SubagentThread>;
export const SubagentWait = z.object({
  threadId: z.string(),
  callId: z.string(),
  targets: z.array(z.string()),
}) satisfies Codec<T.SubagentWait>;
export const SessionSubagents = z.object({
  run: z.string(),
  rootThreadId: z.string(),
  disconnectedAt: z.exactOptional(z.number()),
  threads: z.array(SubagentThread),
  waits: z.array(SubagentWait),
}) satisfies Codec<T.SessionSubagents>;
export const SessionSubject = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("issue"),
  id: IssueId,
}), z.object({
  kind: z.literal("channel"),
  id: z.string(),
}), z.object({
  kind: z.literal("workspace"),
  repo: z.string(),
}), z.object({
  kind: z.literal("orchestrator"),
  agentId: z.string(),
})]) satisfies Codec<T.SessionSubject>;
export const SessionTelemetry = z.object({
  inputTokens: z.number(),
  cacheReadTokens: z.number(),
  outputTokens: z.number(),
  cacheWriteTokens: z.exactOptional(z.number()),
  reasoningTokens: z.exactOptional(z.number()),
  contextUsed: z.exactOptional(z.number()),
  contextWindow: z.exactOptional(z.number()),
  llmRetries: z.number(),
  runErrors: z.number(),
}) satisfies Codec<T.SessionTelemetry>;
export const ToolConnectionStatus = z.enum(T.ToolConnectionStatusValues) satisfies Codec<T.ToolConnectionStatus>;
export const ToolConnection = z.object({
  server: z.string(),
  status: ToolConnectionStatus,
  reason: z.exactOptional(z.string()),
}) satisfies Codec<T.ToolConnection>;
export const Session = z.object({
  id: SessionId,
  controller: SessionController,
  role: z.exactOptional(AgentRole),
  subject: z.exactOptional(SessionSubject),
  mode: z.exactOptional(SessionMode),
  name: z.string(),
  profile: z.exactOptional(z.string()),
  runtime: z.string(),
  brief: z.string(),
  cwd: z.exactOptional(z.string()),
  policy: ExecutionPolicy,
  bindings: z.array(ContextRef),
  hiredAt: z.number(),
  runs: z.number(),
  lastRun: z.exactOptional(LastRun),
  spent: z.exactOptional(Spent),
  subagents: z.exactOptional(SessionSubagents),
  toolConnections: z.exactOptional(z.array(ToolConnection)),
  telemetry: z.exactOptional(SessionTelemetry),
  machine: z.exactOptional(z.string()),
  phase: Phase,
}) satisfies Codec<T.Session>;
export const PlayAction = z.object({
  at: z.number(),
  action: SessionAction,
  label: z.string(),
}) satisfies Codec<T.PlayAction>;
export const SessionPlay = z.object({
  station: z.number(),
  toolsThisRun: z.number(),
  counts: z.record(z.string(), z.number()),
  files: z.array(z.string()),
  commands: z.array(z.string()),
  runStartedAt: z.exactOptional(z.number()),
  history: z.array(PlayAction),
}) satisfies Codec<T.SessionPlay>;
export const SpaceState = z.object({
  call: CallState,
  callReason: z.string(),
  media: z.exactOptional(z.array(MediaJob)),
  chat: z.exactOptional(Chat),
  commits: z.exactOptional(CommitCount),
  progress: z.exactOptional(Progress),
  issues: z.array(Issue),
  connectors: z.array(ConnectorStatus),
  machines: z.array(Machine),
  sessions: z.array(Session),
  crons: z.array(Cron),
  plays: z.exactOptional(z.record(z.string(), SessionPlay)),
  runtimeInboxItems: z.exactOptional(z.array(InboxItem)),
}) satisfies Codec<T.SpaceState>;
export const SliceKind = z.enum(T.SliceKindValues) satisfies Codec<T.SliceKind>;
export const NoticeLevel = z.enum(T.NoticeLevelValues) satisfies Codec<T.NoticeLevel>;
export const BoardCardPreview = z.object({
  attachmentId: z.exactOptional(z.string()),
  url: z.exactOptional(z.string()),
  isCompare: z.boolean(),
}) satisfies Codec<T.BoardCardPreview>;
export const IssueCardKind = z.enum(T.IssueCardKindValues) satisfies Codec<T.IssueCardKind>;
export const IssueLane = z.enum(T.IssueLaneValues) satisfies Codec<T.IssueLane>;
export const IssueScheduleSpan = z.object({
  startMs: z.number(),
  endMs: z.number(),
  durationDays: z.number(),
  hasExplicitStart: z.boolean(),
  hasExplicitDue: z.boolean(),
  rolledUp: z.boolean(),
  overdue: z.boolean(),
}) satisfies Codec<T.IssueScheduleSpan>;
export const BoardIssueSummary = z.object({
  lane: IssueLane,
  cardKind: IssueCardKind,
  familyDone: z.number(),
  familyTotal: z.number(),
  preview: z.exactOptional(BoardCardPreview),
  schedule: z.exactOptional(IssueScheduleSpan),
}) satisfies Codec<T.BoardIssueSummary>;
export const BoardLaneCounts = z.object({
  backlog: z.number(),
  todo: z.number(),
  inProgress: z.number(),
  inReview: z.number(),
  done: z.number(),
  canceled: z.number(),
}) satisfies Codec<T.BoardLaneCounts>;
export const BoardScheduleEntry = z.object({
  issueId: IssueId,
  span: IssueScheduleSpan,
  depth: z.number(),
  isParent: z.boolean(),
  childCount: z.number(),
}) satisfies Codec<T.BoardScheduleEntry>;
export const BoardSchedule = z.object({
  todayDayMs: z.number(),
  scheduled: z.array(BoardScheduleEntry),
  unscheduledIds: z.array(IssueId),
}) satisfies Codec<T.BoardSchedule>;
export const BoardSummary = z.object({
  laneCounts: BoardLaneCounts,
  runningSlots: z.number(),
  maxRunning: z.number(),
  byIssue: z.record(z.string(), BoardIssueSummary),
  schedule: BoardSchedule,
  tags: z.array(z.string()),
}) satisfies Codec<T.BoardSummary>;
export const RepoHealthReason = z.enum(T.RepoHealthReasonValues) satisfies Codec<T.RepoHealthReason>;
export const RepoHealthStatus = z.enum(T.RepoHealthStatusValues) satisfies Codec<T.RepoHealthStatus>;
export const RepoHealth = z.object({
  repo: z.string(),
  status: RepoHealthStatus,
  reasons: z.array(RepoHealthReason),
  openIssues: z.number(),
  inProgressIssues: z.number(),
  inReviewIssues: z.number(),
  blockedIssues: z.number(),
  stuckIssues: z.number(),
  askingIssues: z.number(),
  failedChecks: z.number(),
  overdueIssues: z.number(),
  lastCommitAt: z.exactOptional(z.number()),
  evaluatedAt: z.number(),
}) satisfies Codec<T.RepoHealth>;
export const BoardSlice = z.object({
  seq: z.number(),
  issues: z.array(Issue),
  boardSummary: BoardSummary,
  commits: z.exactOptional(CommitCount),
  repoHealth: z.exactOptional(z.array(RepoHealth)),
}) satisfies Codec<T.BoardSlice>;
export const DoingView = z.object({
  action: SessionAction,
  label: z.string(),
  actionText: z.string(),
}) satisfies Codec<T.DoingView>;
export const PhaseWorkingView = z.object({
  _tag: z.literal("working"),
  since: z.number(),
  quietSince: z.exactOptional(z.number()),
  retry: z.exactOptional(Retry),
  doing: DoingView,
}) satisfies Codec<T.PhaseWorkingView>;
export const PhaseView = z.discriminatedUnion("_tag", [PhaseWorkingView, PhaseDone, PhaseFailed, PhaseResting, PhaseClosed]) satisfies Codec<T.PhaseView>;
export const SessionView = z.object({
  id: SessionId,
  controller: SessionController,
  role: z.exactOptional(AgentRole),
  subject: z.exactOptional(SessionSubject),
  mode: z.exactOptional(SessionMode),
  name: z.string(),
  profile: z.exactOptional(z.string()),
  runtime: z.string(),
  brief: z.string(),
  cwd: z.exactOptional(z.string()),
  policy: ExecutionPolicy,
  bindings: z.array(ContextRef),
  hiredAt: z.number(),
  runs: z.number(),
  lastRun: z.exactOptional(LastRun),
  spent: z.exactOptional(Spent),
  subagents: z.exactOptional(SessionSubagents),
  toolConnections: z.exactOptional(z.array(ToolConnection)),
  telemetry: z.exactOptional(SessionTelemetry),
  machine: z.exactOptional(z.string()),
  phase: PhaseView,
  phaseText: z.string(),
  issue: z.exactOptional(IssueId),
  channel: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  orchestrator: z.exactOptional(z.boolean()),
  freeUser: z.exactOptional(z.boolean()),
}) satisfies Codec<T.SessionView>;
export const SessionsSlice = z.object({
  seq: z.number(),
  sessions: z.array(SessionView),
  machines: z.array(Machine),
}) satisfies Codec<T.SessionsSlice>;
export const CollabSlice = z.object({
  seq: z.number(),
  chat: z.exactOptional(Chat),
  channelSummary: ChannelSummary,
  connectors: z.array(ConnectorStatus),
}) satisfies Codec<T.CollabSlice>;
export const InboxSlice = z.object({
  seq: z.number(),
  items: z.array(InboxItem),
  call: CallState,
  callReason: z.string(),
}) satisfies Codec<T.InboxSlice>;
export const CronView = z.object({
  id: z.string(),
  name: z.string(),
  text: z.string(),
  channel: z.string(),
  agent: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  when: CronWhen,
  tz: z.string(),
  enabled: z.boolean(),
  created: z.number(),
  lastRun: z.exactOptional(z.number()),
  by: ActorKind,
  pending: z.boolean(),
  whenText: z.string(),
  nextText: z.string(),
}) satisfies Codec<T.CronView>;
export const MediaSummary = z.object({
  activeCount: z.number(),
  activeIds: z.array(z.string()),
}) satisfies Codec<T.MediaSummary>;
export const OpsSlice = z.object({
  seq: z.number(),
  crons: z.array(CronView),
  media: z.exactOptional(z.array(MediaJob)),
  mediaSummary: MediaSummary,
}) satisfies Codec<T.OpsSlice>;
export const FarmLevel = z.object({
  level: z.number(),
  xp: z.number(),
  need: z.number(),
}) satisfies Codec<T.FarmLevel>;
export const BadgeTone = z.enum(T.BadgeToneValues) satisfies Codec<T.BadgeTone>;
export const Badge = z.object({
  text: z.string(),
  tone: BadgeTone,
}) satisfies Codec<T.Badge>;
export const Crop = z.enum(T.CropValues) satisfies Codec<T.Crop>;
export const PlotView = z.object({
  crop: Crop,
  badge: z.exactOptional(Badge),
}) satisfies Codec<T.PlotView>;
export const PlayActionView = z.object({
  at: z.number(),
  action: SessionAction,
  label: z.string(),
  actionText: z.string(),
}) satisfies Codec<T.PlayActionView>;
export const SessionPlayView = z.object({
  station: z.number(),
  toolsThisRun: z.number(),
  counts: z.record(z.string(), z.number()),
  files: z.array(z.string()),
  commands: z.array(z.string()),
  runStartedAt: z.exactOptional(z.number()),
  history: z.array(PlayActionView),
}) satisfies Codec<T.SessionPlayView>;
export const YardDecoration = z.object({
  id: z.string(),
  asset: z.string(),
  title: z.string(),
  x: z.number(),
  z: z.number(),
  yawDeg: z.number(),
  scale: z.number(),
}) satisfies Codec<T.YardDecoration>;
export const FarmView = z.object({
  level: FarmLevel,
  plots: z.record(z.string(), PlotView),
  plays: z.record(z.string(), SessionPlayView),
  decorations: z.exactOptional(z.array(YardDecoration)),
}) satisfies Codec<T.FarmView>;
export const GameEffectAchievement = z.object({
  kind: z.literal("achievement"),
  achievement: z.string(),
  tier: z.number(),
  title: z.string(),
  reached: z.string(),
  detail: z.string(),
  coins: z.number(),
  oneOff: z.boolean(),
}) satisfies Codec<T.GameEffectAchievement>;
export const GameEffectLevelUp = z.object({
  kind: z.literal("levelUp"),
  level: z.number(),
}) satisfies Codec<T.GameEffectLevelUp>;
export const GameEffectPenalty = z.object({
  kind: z.literal("penalty"),
  sessionId: SessionId,
}) satisfies Codec<T.GameEffectPenalty>;
export const GameEffectReward = z.object({
  kind: z.literal("reward"),
  sessionId: z.exactOptional(SessionId),
  coins: z.number(),
  streak: z.number(),
}) satisfies Codec<T.GameEffectReward>;
export const GameEffect = z.discriminatedUnion("kind", [GameEffectReward, GameEffectPenalty, GameEffectLevelUp, GameEffectAchievement]) satisfies Codec<T.GameEffect>;
export const FarmFrame = z.object({
  seq: z.number(),
  view: FarmView,
  progress: z.exactOptional(Progress),
  effects: z.array(GameEffect),
}) satisfies Codec<T.FarmFrame>;
export const SliceBundle = z.object({
  seq: z.number(),
  board: BoardSlice,
  sessions: SessionsSlice,
  collab: CollabSlice,
  inbox: InboxSlice,
  ops: OpsSlice,
  farm: FarmFrame,
}) satisfies Codec<T.SliceBundle>;
export const Health = z.object({
  ok: z.boolean(),
  version: z.string(),
}) satisfies Codec<T.Health>;
export const FactCallChanged = z.object({
  type: z.literal("callChanged"),
  at: z.number(),
  state: CallState,
  reason: z.string(),
}) satisfies Codec<T.FactCallChanged>;
export const FactCronChanged = z.object({
  type: z.literal("cronChanged"),
  at: z.number(),
  cron: Cron,
}) satisfies Codec<T.FactCronChanged>;
export const FactCronRemoved = z.object({
  type: z.literal("cronRemoved"),
  at: z.number(),
  id: z.string(),
}) satisfies Codec<T.FactCronRemoved>;
export const FactIssueChanged = z.object({
  type: z.literal("issueChanged"),
  at: z.number(),
  issue: Issue,
}) satisfies Codec<T.FactIssueChanged>;
export const FactIssueRemoved = z.object({
  type: z.literal("issueRemoved"),
  at: z.number(),
  id: IssueId,
}) satisfies Codec<T.FactIssueRemoved>;
export const FactMachineChanged = z.object({
  type: z.literal("machineChanged"),
  at: z.number(),
  machine: Machine,
}) satisfies Codec<T.FactMachineChanged>;
export const FactMachineRemoved = z.object({
  type: z.literal("machineRemoved"),
  at: z.number(),
  id: z.string(),
}) satisfies Codec<T.FactMachineRemoved>;
export const FactMediaChanged = z.object({
  type: z.literal("mediaChanged"),
  at: z.number(),
  jobs: z.array(MediaJob),
}) satisfies Codec<T.FactMediaChanged>;
export const FactProgressChangedStation = z.object({
  id: SessionId,
  station: z.number(),
}) satisfies Codec<T.FactProgressChangedStation>;
export const ProgressNews = z.object({
  coins: z.exactOptional(z.number()),
  session: z.exactOptional(SessionId),
  unlocked: z.array(Unlock),
}) satisfies Codec<T.ProgressNews>;
export const FactProgressChanged = z.object({
  type: z.literal("progressChanged"),
  at: z.number(),
  progress: z.exactOptional(Progress),
  news: z.exactOptional(ProgressNews),
  commits: z.exactOptional(CommitCount),
  station: z.exactOptional(FactProgressChangedStation),
}) satisfies Codec<T.FactProgressChanged>;
export const FactRuntimeInboxChanged = z.object({
  type: z.literal("runtimeInboxChanged"),
  at: z.number(),
  items: z.array(InboxItem),
}) satisfies Codec<T.FactRuntimeInboxChanged>;
export const FactSessionChanged = z.object({
  type: z.literal("sessionChanged"),
  at: z.number(),
  session: Session,
}) satisfies Codec<T.FactSessionChanged>;
export const FactSessionLeft = z.object({
  type: z.literal("sessionLeft"),
  at: z.number(),
  id: SessionId,
  closed: z.exactOptional(SessionClose),
  merged: z.exactOptional(z.number()),
}) satisfies Codec<T.FactSessionLeft>;
export const FactSessionPhaseChanged = z.object({
  type: z.literal("sessionPhaseChanged"),
  at: z.number(),
  id: SessionId,
  phase: Phase,
  channel: z.exactOptional(z.string()),
  spent: z.exactOptional(Spent),
  brief: z.exactOptional(z.string()),
}) satisfies Codec<T.FactSessionPhaseChanged>;
export const PhaseRestingOnly = PhaseResting satisfies Codec<T.PhaseRestingOnly>;
export const FactSessionReported = z.object({
  type: z.literal("sessionReported"),
  at: z.number(),
  id: SessionId,
  run: z.exactOptional(z.string()),
  outcome: Outcome,
  phase: z.exactOptional(PhaseRestingOnly),
  summary: z.string(),
  runs: z.number(),
  spent: z.exactOptional(Spent),
  questions: z.array(Question),
  answer: z.exactOptional(IssueAnswer),
}) satisfies Codec<T.FactSessionReported>;
export const FactSessionSubagentsChanged = z.object({
  type: z.literal("sessionSubagentsChanged"),
  at: z.number(),
  id: SessionId,
  subagents: z.exactOptional(SessionSubagents),
}) satisfies Codec<T.FactSessionSubagentsChanged>;
export const FactSessionToolChanged = z.object({
  type: z.literal("sessionToolChanged"),
  at: z.number(),
  id: SessionId,
  connection: ToolConnection,
}) satisfies Codec<T.FactSessionToolChanged>;
export const FactSessionToolsReset = z.object({
  type: z.literal("sessionToolsReset"),
  at: z.number(),
  id: SessionId,
}) satisfies Codec<T.FactSessionToolsReset>;
export const Fact = z.discriminatedUnion("type", [FactCallChanged, FactSessionToolChanged, FactSessionToolsReset, FactSessionSubagentsChanged, FactSessionPhaseChanged, FactMessageChanged, FactChannelChanged, FactUserMentionsChanged, FactSessionChanged, FactSessionReported, FactSessionLeft, FactProgressChanged, FactIssueChanged, FactIssueRemoved, FactChannelRemoved, FactCronChanged, FactCronRemoved, FactConnectorChanged, FactMachineChanged, FactMachineRemoved, FactMediaChanged, FactRuntimeInboxChanged]) satisfies Codec<T.Fact>;
export const EventTokens = z.object({
  input: z.number(),
  cacheRead: z.number(),
  output: z.number(),
  cacheWrite: z.exactOptional(z.number()),
  reasoning: z.exactOptional(z.number()),
  contextUsed: z.exactOptional(z.number()),
  contextWindow: z.exactOptional(z.number()),
  costMicros: z.exactOptional(z.number()),
}) satisfies Codec<T.EventTokens>;
export const SessionInteractionOption = z.object({
  id: z.string(),
  label: z.string(),
  description: z.exactOptional(z.string()),
  warning: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionInteractionOption>;
export const SessionInteractionRequest = z.object({
  requestId: z.string(),
  question: z.string(),
  options: z.array(SessionInteractionOption),
  allowCustom: z.boolean(),
  header: z.exactOptional(z.string()),
  multiSelect: z.exactOptional(z.boolean()),
}) satisfies Codec<T.SessionInteractionRequest>;
export const SessionInteractionResolution = z.object({
  requestId: z.string(),
  accepted: z.boolean(),
  choice: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionInteractionResolution>;
export const SessionPermissionRequest = z.object({
  requestId: z.string(),
  tool: z.string(),
  summary: z.string(),
  input: z.exactOptional(z.string()),
  plan: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionPermissionRequest>;
export const SessionEvent = z.intersection(z.object({
  seq: z.number(),
  revision: z.number(),
  time: z.number(),
  run: z.exactOptional(z.string()),
  under: z.exactOptional(z.number()),
  threadId: z.exactOptional(z.string()),
}), z.discriminatedUnion("type", [z.object({
  type: z.literal("run/start"),
  text: z.string(),
}), z.object({
  type: z.literal("user/message"),
  text: z.string(),
  attachments: z.exactOptional(z.array(z.string())),
  sendKey: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("memory/recalled"),
  text: z.string(),
}), z.object({
  type: z.literal("assistant/thinking"),
  text: z.string(),
}), z.object({
  type: z.literal("assistant/message"),
  text: z.string(),
}), z.object({
  type: z.literal("tool/call"),
  text: z.string(),
  action: z.exactOptional(ToolAction),
  actionText: z.exactOptional(z.string()),
  tool: z.exactOptional(z.string()),
  input: z.exactOptional(z.string()),
  output: z.exactOptional(z.string()),
  ok: z.exactOptional(z.boolean()),
  attachments: z.exactOptional(z.array(z.string())),
  connection: z.exactOptional(ToolConnection),
}), z.object({
  type: z.literal("tool/result"),
  call: z.exactOptional(z.number()),
  text: z.string(),
  output: z.exactOptional(z.string()),
  ok: z.exactOptional(z.boolean()),
  attachments: z.exactOptional(z.array(z.string())),
}), z.object({
  type: z.literal("permission/request"),
  text: z.string(),
  tool: z.exactOptional(z.string()),
  input: z.exactOptional(z.string()),
  permission: z.exactOptional(SessionPermissionRequest),
}), z.object({
  type: z.literal("permission/resolved"),
  text: z.string(),
  ok: z.exactOptional(z.boolean()),
  permission: z.exactOptional(SessionPermissionRequest),
}), z.object({
  type: z.literal("interaction/request"),
  text: z.string(),
  interaction: z.exactOptional(SessionInteractionRequest),
}), z.object({
  type: z.literal("interaction/resolved"),
  text: z.string(),
  ok: z.exactOptional(z.boolean()),
  interactionResolution: z.exactOptional(SessionInteractionResolution),
}), z.object({
  type: z.literal("llm/retry"),
  text: z.string(),
}), z.object({
  type: z.literal("llm/usage"),
  text: z.string(),
  tokens: z.exactOptional(EventTokens),
}), z.object({
  type: z.literal("run/error"),
  text: z.string(),
  connection: z.exactOptional(ToolConnection),
  fix: z.exactOptional(Missing),
}), z.object({
  type: z.literal("run/end"),
  outcome: z.exactOptional(Outcome),
  text: z.string(),
}), z.object({
  type: z.literal("context/compacted"),
  text: z.string(),
  tokens: z.exactOptional(EventTokens),
}), z.object({
  type: z.literal("hook/notice"),
  text: z.string(),
  tool: z.exactOptional(z.string()),
  ok: z.exactOptional(z.boolean()),
})])) satisfies Codec<T.SessionEvent>;
export const LiveEventSession = z.object({
  type: z.literal("event"),
  at: z.number(),
  id: SessionId,
  activity: SessionEvent,
}) satisfies Codec<T.LiveEventSession>;
export const LiveEventNotice = z.object({
  type: z.literal("notice"),
  at: z.number(),
  level: NoticeLevel,
  text: z.string(),
}) satisfies Codec<T.LiveEventNotice>;
export const Balance = z.object({
  currency: z.string(),
  amount: z.number(),
}) satisfies Codec<T.Balance>;
export const AccountUsageBalance = z.object({
  status: z.literal("balance"),
  provider: z.string(),
  available: z.boolean(),
  balances: z.array(Balance),
}) satisfies Codec<T.AccountUsageBalance>;
export const AccountUsageLoginRequired = z.object({
  status: z.literal("login_required"),
}) satisfies Codec<T.AccountUsageLoginRequired>;
export const UsageWindow = z.object({
  label: z.string(),
  usedPercent: z.number(),
  resetsAt: z.number().nullable(),
}) satisfies Codec<T.UsageWindow>;
export const AccountUsageOk = z.object({
  status: z.literal("ok"),
  subscription: z.string().nullable(),
  windows: z.array(UsageWindow),
}) satisfies Codec<T.AccountUsageOk>;
export const AccountUsageUnavailable = z.object({
  status: z.literal("unavailable"),
  reason: z.string(),
}) satisfies Codec<T.AccountUsageUnavailable>;
export const AccountUsage = z.discriminatedUnion("status", [AccountUsageOk, AccountUsageBalance, AccountUsageLoginRequired, AccountUsageUnavailable]) satisfies Codec<T.AccountUsage>;
export const Via = z.enum(T.ViaValues) satisfies Codec<T.Via>;
export const InstallationAvailable = z.object({
  status: z.literal("available"),
  via: Via,
  command: z.string(),
  version: z.string().nullable(),
}) satisfies Codec<T.InstallationAvailable>;
export const InstallationChecking = z.object({
  status: z.literal("checking"),
}) satisfies Codec<T.InstallationChecking>;
export const InstallationNotFound = z.object({
  status: z.literal("not_found"),
}) satisfies Codec<T.InstallationNotFound>;
export const InstallationUnsupported = z.object({
  status: z.literal("unsupported"),
  reason: z.string(),
  signInCommand: z.exactOptional(z.string()),
  fix: z.exactOptional(Missing),
}) satisfies Codec<T.InstallationUnsupported>;
export const Installation = z.discriminatedUnion("status", [InstallationAvailable, InstallationNotFound, InstallationChecking, InstallationUnsupported]) satisfies Codec<T.Installation>;
export const InventoryEntry = z.object({
  name: z.string(),
  description: z.string(),
  source: z.string(),
  enabled: z.boolean(),
}) satisfies Codec<T.InventoryEntry>;
export const ModelEntry = z.object({
  id: z.string(),
  name: z.string(),
  effortLevels: z.array(z.string()),
  defaultEffort: z.exactOptional(z.string()),
  isDefault: z.boolean(),
}) satisfies Codec<T.ModelEntry>;
export const RuntimePreset = z.object({
  id: z.string(),
  label: z.string(),
  blurb: z.string(),
  look: Look,
}) satisfies Codec<T.RuntimePreset>;
export const RuntimeQuota = z.object({
  left: z.exactOptional(z.number()),
  text: z.string(),
}) satisfies Codec<T.RuntimeQuota>;
export const RuntimeSettings = z.object({
  enabled: z.boolean(),
  binPath: z.string(),
  defaultModel: z.string(),
  defaultEffort: z.string(),
  env: z.record(z.string(), z.string()),
  dailyBudget: z.exactOptional(z.number()),
  maxWorking: z.exactOptional(z.number()),
}) satisfies Codec<T.RuntimeSettings>;
export const RuntimeCapability = z.enum(T.RuntimeCapabilityValues) satisfies Codec<T.RuntimeCapability>;
export const SessionOption = z.enum(T.SessionOptionValues) satisfies Codec<T.SessionOption>;
export const RuntimeSupport = z.object({
  steer: z.boolean(),
  refused: z.partialRecord(SessionOption, z.string()),
  capabilities: z.array(RuntimeCapability),
  inProcess: z.boolean(),
  inSessionConfig: z.exactOptional(z.boolean()),
}) satisfies Codec<T.RuntimeSupport>;
export const RuntimeInfo = z.object({
  id: z.string(),
  machineId: z.exactOptional(z.string()),
  preset: RuntimePreset,
  support: RuntimeSupport,
  installation: Installation,
  models: z.array(ModelEntry).nullable(),
  usage: AccountUsage.nullable(),
  skills: z.array(InventoryEntry).nullable(),
  mcpServers: z.array(InventoryEntry).nullable(),
  tools: z.array(InventoryEntry).nullable(),
  settings: RuntimeSettings,
  spentToday: z.exactOptional(z.number()),
  quota: z.exactOptional(RuntimeQuota),
  stop: z.string(),
  checkedAt: z.number(),
}) satisfies Codec<T.RuntimeInfo>;
export const LiveEventRuntime = z.object({
  type: z.literal("runtime"),
  at: z.number(),
  info: RuntimeInfo,
}) satisfies Codec<T.LiveEventRuntime>;
export const LiveEvent = z.discriminatedUnion("type", [LiveEventSession, LiveEventNotice, LiveEventRuntime]) satisfies Codec<T.LiveEvent>;
export const ChannelFollowPayload = z.object({
  id: z.string(),
  after: z.number(),
}) satisfies Codec<T.ChannelFollowPayload>;
export const ChannelReportsPayload = z.object({
  after: z.exactOptional(z.string()),
}) satisfies Codec<T.ChannelReportsPayload>;
export const RetroWindow = z.enum(T.RetroWindowValues) satisfies Codec<T.RetroWindow>;
export const IssueRetroGetInput = z.object({
  window: z.exactOptional(RetroWindow),
}) satisfies Codec<T.IssueRetroGetInput>;
export const RetroDurationStats = z.object({
  sampleCount: z.number(),
  medianMs: z.exactOptional(z.number()),
  p90Ms: z.exactOptional(z.number()),
}) satisfies Codec<T.RetroDurationStats>;
export const RetroOverdueItem = z.object({
  id: IssueId,
  number: z.number(),
  title: z.string(),
  status: IssueStatus,
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  dueAt: z.number(),
  closedAt: z.exactOptional(z.number()),
  overdueMs: z.number(),
}) satisfies Codec<T.RetroOverdueItem>;
export const RetroReworkItem = z.object({
  id: IssueId,
  number: z.number(),
  title: z.string(),
  status: IssueStatus,
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  findingsCount: z.number(),
  unresolvedCount: z.number(),
}) satisfies Codec<T.RetroReworkItem>;
export const RetroBreakdownBucket = z.object({
  key: z.string(),
  totalCount: z.number(),
  completedCount: z.number(),
  canceledCount: z.number(),
  overdueCount: z.number(),
  reworkCount: z.number(),
  medianCycleMs: z.exactOptional(z.number()),
}) satisfies Codec<T.RetroBreakdownBucket>;
export const IssueRetroReport = z.object({
  window: RetroWindow,
  generatedAt: z.number(),
  windowStartAt: z.exactOptional(z.number()),
  totalIssues: z.number(),
  openCount: z.number(),
  completedCount: z.number(),
  canceledCount: z.number(),
  completionRatePct: z.exactOptional(z.number()),
  cycleTime: RetroDurationStats,
  reviewWait: RetroDurationStats,
  withDueCount: z.number(),
  withoutDueCount: z.number(),
  onTimeCount: z.number(),
  overdueCount: z.number(),
  upcomingDueCount: z.number(),
  onTimeRatePct: z.exactOptional(z.number()),
  overdueRatePct: z.exactOptional(z.number()),
  reworkIssueCount: z.number(),
  totalFindingsCount: z.number(),
  unresolvedFindingsCount: z.number(),
  reworkRatePct: z.exactOptional(z.number()),
  overdueItems: z.array(RetroOverdueItem),
  reworkItems: z.array(RetroReworkItem),
  byRepo: z.array(RetroBreakdownBucket),
  byTag: z.array(RetroBreakdownBucket),
  byAgent: z.array(RetroBreakdownBucket),
}) satisfies Codec<T.IssueRetroReport>;
export const CronRequest = z.object({
  name: z.string(),
  text: z.string(),
  channel: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  when: CronWhen,
  tz: z.exactOptional(z.string()),
}) satisfies Codec<T.CronRequest>;
export const CronUpdate = z.object({
  enabled: z.exactOptional(z.boolean()),
}) satisfies Codec<T.CronUpdate>;
export const CronUpdateInput = z.object({
  id: z.string(),
  enabled: z.exactOptional(z.boolean()),
}) satisfies Codec<T.CronUpdateInput>;
export const CronDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<T.CronDeleteInput>;
export const DebugTimelineLane = z.enum(T.DebugTimelineLaneValues) satisfies Codec<T.DebugTimelineLane>;
export const DebugTimelineEvent = z.object({
  id: z.number(),
  time: z.number(),
  lane: DebugTimelineLane,
  kind: z.string(),
  traceId: z.exactOptional(z.string()),
  durationUs: z.exactOptional(z.number()),
  summary: z.string(),
  detail: z.exactOptional(z.unknown()),
  slow: z.exactOptional(z.boolean()),
}) satisfies Codec<T.DebugTimelineEvent>;
export const DebugTimelineQuery = z.object({
  lane: z.exactOptional(DebugTimelineLane),
  afterId: z.exactOptional(z.number()),
  limit: z.exactOptional(z.number()),
  search: z.exactOptional(z.string()),
}) satisfies Codec<T.DebugTimelineQuery>;
export const DebugTimelinePage = z.object({
  events: z.array(DebugTimelineEvent),
  latestId: z.number(),
  dropped: z.number(),
}) satisfies Codec<T.DebugTimelinePage>;
export const DebugTrajectoryKind = z.enum(T.DebugTrajectoryKindValues) satisfies Codec<T.DebugTrajectoryKind>;
export const DebugTrajectorySummary = z.object({
  id: z.string(),
  kind: DebugTrajectoryKind,
  title: z.string(),
  runtime: z.string(),
  status: z.string(),
  updatedAt: z.number(),
  eventCount: z.number(),
  hasVoyageRecord: z.boolean(),
  hasSilentError: z.boolean(),
  tokens: z.exactOptional(EventTokens),
}) satisfies Codec<T.DebugTrajectorySummary>;
export const DebugTrajectoryRawEntry = z.object({
  seq: z.number(),
  time: z.number(),
  kind: z.string(),
  frameType: z.exactOptional(z.string()),
  agentPath: z.array(z.string()),
  traceId: z.exactOptional(z.string()),
  summary: z.string(),
  payload: z.exactOptional(z.string()),
  originalBytes: z.number(),
  truncated: z.boolean(),
}) satisfies Codec<T.DebugTrajectoryRawEntry>;
export const DebugTrajectoryTurn = z.object({
  index: z.number(),
  prompt: z.exactOptional(z.string()),
  startedAt: z.number(),
  endedAt: z.exactOptional(z.number()),
  durationMs: z.exactOptional(z.number()),
  events: z.array(SessionEvent),
  rawEntries: z.array(DebugTrajectoryRawEntry),
  tokens: z.exactOptional(EventTokens),
  silentErrors: z.array(z.string()),
  traceIds: z.array(z.string()),
}) satisfies Codec<T.DebugTrajectoryTurn>;
export const DebugTrajectorySubagentNode = z.object({
  id: z.string(),
  parentId: z.exactOptional(z.string()),
  path: z.string(),
  label: z.string(),
  agentName: z.exactOptional(z.string()),
  status: z.exactOptional(z.string()),
  turnCount: z.number(),
  eventCount: z.number(),
  rawCount: z.number(),
  startedAt: z.exactOptional(z.number()),
  endedAt: z.exactOptional(z.number()),
  traceIds: z.array(z.string()),
}) satisfies Codec<T.DebugTrajectorySubagentNode>;
export const DebugTrajectoryDetail = z.object({
  summary: DebugTrajectorySummary,
  systemPrompt: z.exactOptional(z.string()),
  turns: z.array(DebugTrajectoryTurn),
  subagentPaths: z.array(z.string()),
  subagentNodes: z.array(DebugTrajectorySubagentNode),
  voyageRecordCount: z.number(),
}) satisfies Codec<T.DebugTrajectoryDetail>;
export const DebugTrajectoryGetRequest = z.object({
  id: z.string(),
  kind: z.exactOptional(DebugTrajectoryKind),
}) satisfies Codec<T.DebugTrajectoryGetRequest>;
export const DebugTrajectoryExportRequest = z.object({
  id: z.string(),
  kind: z.exactOptional(DebugTrajectoryKind),
  outDir: z.exactOptional(z.string()),
}) satisfies Codec<T.DebugTrajectoryExportRequest>;
export const DebugTrajectoryExportResult = z.object({
  dir: z.string(),
  replaySpecPath: z.string(),
  conversationId: z.string(),
  sourceKind: z.string(),
  entriesExported: z.number(),
  tasksExported: z.number(),
  conversationsExported: z.number(),
  inspectCmd: z.string(),
  replayCmd: z.string(),
}) satisfies Codec<T.DebugTrajectoryExportResult>;
export const DebugRuntimeSummary = z.object({
  id: z.string(),
  name: z.string(),
  installed: z.boolean(),
  ready: z.boolean(),
  version: z.exactOptional(z.string()),
}) satisfies Codec<T.DebugRuntimeSummary>;
export const DebugOverview = z.object({
  channel: z.string(),
  version: z.string(),
  loopbackUrl: z.exactOptional(z.string()),
  homePath: z.string(),
  workRoot: z.string(),
  dbPath: z.string(),
  bundleMode: z.exactOptional(z.string()),
  bootMs: z.exactOptional(z.number()),
  activeSessions: z.number(),
  activeClients: z.number(),
  activeSubscriptions: z.number(),
  latestSeq: z.number(),
  lastFrameMs: z.exactOptional(z.number()),
  runtimes: z.array(DebugRuntimeSummary),
}) satisfies Codec<T.DebugOverview>;
export const DebugGraphClient = z.object({
  id: z.string(),
  kind: z.string(),
  label: z.string(),
  watches: z.array(z.string()),
  subscriptions: z.array(z.string()),
}) satisfies Codec<T.DebugGraphClient>;
export const DebugGraphSession = z.object({
  sessionId: z.string(),
  issueId: z.exactOptional(z.number()),
  title: z.string(),
  runtime: z.string(),
  status: z.string(),
  cwd: z.exactOptional(z.string()),
  kind: DebugTrajectoryKind,
}) satisfies Codec<T.DebugGraphSession>;
export const DebugGraph = z.object({
  clients: z.array(DebugGraphClient),
  sessions: z.array(DebugGraphSession),
}) satisfies Codec<T.DebugGraph>;
export const DebugCacheStat = z.object({
  name: z.string(),
  entries: z.number(),
  detail: z.exactOptional(z.string()),
}) satisfies Codec<T.DebugCacheStat>;
export const DebugCollabClock = z.object({
  peerId: z.string(),
  counter: z.number(),
}) satisfies Codec<T.DebugCollabClock>;
export const DebugCollabPresence = z.object({
  id: z.string(),
  name: z.string(),
  color: z.exactOptional(z.string()),
  kind: z.string(),
  status: z.exactOptional(z.string()),
  nodeId: z.exactOptional(z.string()),
  path: z.exactOptional(z.string()),
  offset: z.exactOptional(z.number()),
  endOffset: z.exactOptional(z.number()),
  sessionId: z.exactOptional(z.string()),
  updatedAt: z.number(),
}) satisfies Codec<T.DebugCollabPresence>;
export const DebugCollabNoteState = z.object({
  noteId: z.string(),
  title: z.string(),
  noteType: z.string(),
  seq: z.number(),
  snapshotBytes: z.number(),
  frontiers: z.string(),
  frontierIds: z.array(DebugCollabClock),
  versionVector: z.string(),
  vvEntries: z.array(DebugCollabClock),
  ephemeralTtlMs: z.number(),
  presenceCount: z.number(),
  presence: z.array(DebugCollabPresence),
  updatedAt: z.number(),
}) satisfies Codec<T.DebugCollabNoteState>;
export const DebugStateCounts = z.object({
  issues: z.number(),
  sessions: z.number(),
  channels: z.number(),
  agents: z.number(),
  repos: z.number(),
  notes: z.number(),
  inbox: z.number(),
  mediaJobs: z.number(),
}) satisfies Codec<T.DebugStateCounts>;
export const DebugStateCache = z.object({
  seq: z.number(),
  sliceSeqs: z.record(z.string(), z.number()),
  sliceWatchers: z.record(z.string(), z.number()),
  counts: DebugStateCounts,
  caches: z.array(DebugCacheStat),
  collab: z.array(DebugCollabNoteState),
}) satisfies Codec<T.DebugStateCache>;
export const DebugOverrideConfig = z.object({
  rpcDelayMs: z.number(),
  sliceDelayMs: z.number(),
  targetFilter: z.exactOptional(z.string()),
  disconnectTopic: z.exactOptional(z.string()),
}) satisfies Codec<T.DebugOverrideConfig>;
export const DebugBundleResult = z.object({
  path: z.string(),
  sizeBytes: z.number(),
  files: z.array(z.string()),
  redactedCount: z.number(),
}) satisfies Codec<T.DebugBundleResult>;
export const DebugRouteTab = z.object({
  id: z.exactOptional(z.number()),
  title: z.exactOptional(z.string()),
  kind: z.exactOptional(z.string()),
  active: z.exactOptional(z.boolean()),
  running: z.exactOptional(z.boolean()),
  runningState: z.exactOptional(z.string()),
}) satisfies Codec<T.DebugRouteTab>;
export const DebugRouteProject = z.object({
  id: z.exactOptional(z.number()),
  name: z.exactOptional(z.string()),
  path: z.exactOptional(z.string()),
  root: z.exactOptional(z.string()),
  active: z.exactOptional(z.boolean()),
  branch: z.exactOptional(z.string()),
  tabs: z.exactOptional(z.array(DebugRouteTab)),
}) satisfies Codec<T.DebugRouteProject>;
export const DebugRouteDiorama = z.object({
  kind: z.string(),
  framesSeen: z.number(),
}) satisfies Codec<T.DebugRouteDiorama>;
export const DebugRouteState = z.object({
  current: z.exactOptional(z.string()),
  loaded: z.exactOptional(z.boolean()),
  nativeWorkspace: z.exactOptional(z.boolean()),
  panel: z.exactOptional(z.string()),
  sidebarVisible: z.exactOptional(z.boolean()),
  inspectorOpen: z.exactOptional(z.boolean()),
  activeProjectId: z.exactOptional(z.number()),
  projects: z.exactOptional(z.array(DebugRouteProject)),
  activeDiorama: z.exactOptional(DebugRouteDiorama),
}) satisfies Codec<T.DebugRouteState>;
export const DebugResponsivenessStatus = z.enum(T.DebugResponsivenessStatusValues) satisfies Codec<T.DebugResponsivenessStatus>;
export const DebugPerfStatSummary = z.object({
  count: z.number(),
  meanMs: z.number(),
  p50Ms: z.number(),
  p95Ms: z.number(),
  p99Ms: z.number(),
  maxMs: z.number(),
  onePctLowFps: z.exactOptional(z.number()),
  hitchPct: z.exactOptional(z.number()),
}) satisfies Codec<T.DebugPerfStatSummary>;
export const DebugHitchOffender = z.object({
  seq: z.number(),
  kind: z.string(),
  label: z.string(),
  ms: z.number(),
  route: z.string(),
  atMs: z.number(),
  severe: z.boolean(),
}) satisfies Codec<T.DebugHitchOffender>;
export const DebugResponsiveness = z.object({
  status: DebugResponsivenessStatus,
  activeRoute: z.string(),
  hitchCount50ms: z.number(),
  severeFreezeCount200ms: z.number(),
  inputToPaint: DebugPerfStatSummary,
  heartbeatStalls: DebugPerfStatSummary,
  slowHostOps: DebugPerfStatSummary,
  recentOffenders: z.array(DebugHitchOffender),
}) satisfies Codec<T.DebugResponsiveness>;
export const DebugSnapshot = z.object({
  overview: DebugOverview,
  routes: DebugRouteState,
  overrides: DebugOverrideConfig,
  graph: DebugGraph,
  stateCache: DebugStateCache,
  recentTimeline: z.array(DebugTimelineEvent),
  responsiveness: z.exactOptional(DebugResponsiveness),
}) satisfies Codec<T.DebugSnapshot>;
export const Caller = z.enum(T.CallerValues) satisfies Codec<T.Caller>;
export const ApiErrorKind = z.enum(T.ApiErrorKindValues) satisfies Codec<T.ApiErrorKind>;
export const VoiceFix = z.enum(T.VoiceFixValues) satisfies Codec<T.VoiceFix>;
export const Next = z.object({
  say: z.string(),
  run: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.Next>;
export const ApiErrorDetail = z.object({
  next: z.exactOptional(z.array(Next)),
  settings: z.exactOptional(VoiceFix),
  fix: z.exactOptional(Missing),
}) satisfies Codec<T.ApiErrorDetail>;
export const BizErrorCode = z.union([z.literal(100001), z.literal(100002), z.literal(100003), z.literal(100004), z.literal(100005), z.literal(100006), z.literal(100007), z.literal(100008), z.literal(100009), z.literal(100010), z.literal(100011), z.literal(200001), z.literal(200002), z.literal(200003), z.literal(200004), z.literal(200005), z.literal(200006), z.literal(300001), z.literal(300002), z.literal(300003), z.literal(300004), z.literal(400001), z.literal(400002), z.literal(400003), z.literal(400004), z.literal(400005), z.literal(400006), z.literal(400007), z.literal(400008), z.literal(500001), z.literal(500002), z.literal(500003), z.literal(500004), z.literal(500005), z.literal(500006), z.literal(600001), z.literal(600002), z.literal(600005), z.literal(600006), z.literal(600007), z.literal(600008), z.literal(600009), z.literal(700001), z.literal(700002), z.literal(700004), z.literal(700005), z.literal(700006), z.literal(700007)]) satisfies Codec<T.BizErrorCode>;
export const AchievementCategory = z.enum(T.AchievementCategoryValues) satisfies Codec<T.AchievementCategory>;
export const AchievementTier = z.object({
  need: z.number(),
  title: z.string(),
  coins: z.number(),
  reached: z.string(),
}) satisfies Codec<T.AchievementTier>;
export const Achievement = z.object({
  id: z.string(),
  category: AchievementCategory,
  title: z.string(),
  detail: z.string(),
  unit: z.exactOptional(z.string()),
  wearable: z.boolean(),
  tiers: z.array(AchievementTier),
}) satisfies Codec<T.Achievement>;
export const AchievementStanding = z.object({
  id: z.string(),
  tier: z.number(),
  count: z.number(),
  next: z.exactOptional(z.number()),
}) satisfies Codec<T.AchievementStanding>;
export const AchievementList = z.object({
  items: z.array(Achievement),
  standings: z.array(AchievementStanding),
}) satisfies Codec<T.AchievementList>;
export const ShopItemKind = z.enum(T.ShopItemKindValues) satisfies Codec<T.ShopItemKind>;
export const YardDecorationPlacement = z.object({
  asset: z.string(),
  x: z.number(),
  z: z.number(),
  yawDeg: z.number(),
  scale: z.number(),
}) satisfies Codec<T.YardDecorationPlacement>;
export const TemplateBlank = z.object({
  start: z.number(),
  end: z.number(),
}) satisfies Codec<T.TemplateBlank>;
export const IssueTemplate = z.object({
  id: z.string(),
  title: z.string(),
  done: z.string(),
  text: z.string(),
  blank: z.exactOptional(TemplateBlank),
}) satisfies Codec<T.IssueTemplate>;
export const ShopItem = z.object({
  id: z.string(),
  kind: ShopItemKind,
  title: z.string(),
  detail: z.string(),
  price: z.number(),
  owned: z.boolean(),
  decoration: z.exactOptional(YardDecorationPlacement),
  template: z.exactOptional(IssueTemplate),
}) satisfies Codec<T.ShopItem>;
export const FarmShopView = z.object({
  coins: z.number(),
  items: z.array(ShopItem),
  daily: DailyTaskBoard,
}) satisfies Codec<T.FarmShopView>;
export const ShopPurchaseRequest = z.object({
  id: z.string(),
}) satisfies Codec<T.ShopPurchaseRequest>;
export const LedgerEntryHarvested = z.object({
  kind: z.literal("harvested"),
  at: z.number(),
  session: SessionId,
  agent: z.exactOptional(z.string()),
  repo: z.string(),
  runtime: z.string(),
  commits: z.number(),
  cny: z.exactOptional(z.number()),
  runs: z.number(),
}) satisfies Codec<T.LedgerEntryHarvested>;
export const LedgerEntryFailed = z.object({
  kind: z.literal("failed"),
  at: z.number(),
  session: SessionId,
  agent: z.exactOptional(z.string()),
}) satisfies Codec<T.LedgerEntryFailed>;
export const LedgerEntryConflicted = z.object({
  kind: z.literal("conflicted"),
  at: z.number(),
  session: SessionId,
}) satisfies Codec<T.LedgerEntryConflicted>;
export const LedgerEntryTold = z.object({
  kind: z.literal("told"),
  at: z.number(),
  session: SessionId,
}) satisfies Codec<T.LedgerEntryTold>;
export const LedgerEntryReviewed = z.object({
  kind: z.literal("reviewed"),
  at: z.number(),
  session: SessionId,
}) satisfies Codec<T.LedgerEntryReviewed>;
export const LedgerEntryFamily = z.object({
  kind: z.literal("family"),
  at: z.number(),
  issue: IssueId,
  merged: z.number(),
  parallel: z.boolean(),
}) satisfies Codec<T.LedgerEntryFamily>;
export const LedgerEntryHandoff = z.object({
  kind: z.literal("handoff"),
  at: z.number(),
  session: SessionId,
  to: z.string(),
}) satisfies Codec<T.LedgerEntryHandoff>;
export const LedgerEntryCalled = z.object({
  kind: z.literal("called"),
  at: z.number(),
  session: SessionId,
}) satisfies Codec<T.LedgerEntryCalled>;
export const LedgerEntryHired = z.object({
  kind: z.literal("hired"),
  at: z.number(),
  session: SessionId,
  agent: z.exactOptional(z.string()),
}) satisfies Codec<T.LedgerEntryHired>;
export const LedgerEntryMomentKind = z.enum(T.LedgerEntryMomentKindValues) satisfies Codec<T.LedgerEntryMomentKind>;
export const LedgerEntryMoment = z.object({
  kind: z.union([z.literal("opened"), z.literal("split"), z.literal("voice"), z.literal("busy6")]),
  at: z.number(),
}) satisfies Codec<T.LedgerEntryMoment>;
export const LedgerEntryLevel = z.object({
  kind: z.literal("level"),
  at: z.number(),
  level: z.number(),
}) satisfies Codec<T.LedgerEntryLevel>;
export const LedgerEntryTitled = z.object({
  kind: z.literal("titled"),
  at: z.number(),
  achievement: z.exactOptional(z.string()),
  tier: z.exactOptional(z.number()),
}) satisfies Codec<T.LedgerEntryTitled>;
export const LedgerEntryPurchased = z.object({
  kind: z.literal("purchased"),
  at: z.number(),
  itemId: z.string(),
  itemKind: ShopItemKind,
  price: z.number(),
}) satisfies Codec<T.LedgerEntryPurchased>;
export const LedgerEntryDailySettled = z.object({
  kind: z.literal("dailySettled"),
  at: z.number(),
  day: z.string(),
  taskId: z.string(),
  taskKind: DailyTaskKind,
  coins: z.number(),
}) satisfies Codec<T.LedgerEntryDailySettled>;
export const LedgerEntryCheckPassed = z.object({
  kind: z.literal("checkPassed"),
  at: z.number(),
  key: z.string(),
}) satisfies Codec<T.LedgerEntryCheckPassed>;
export const LedgerEntryReviewCompleted = z.object({
  kind: z.literal("reviewCompleted"),
  at: z.number(),
  key: z.string(),
  passed: z.boolean(),
}) satisfies Codec<T.LedgerEntryReviewCompleted>;
export const LedgerEntryDelivered = z.object({
  kind: z.literal("delivered"),
  at: z.number(),
  issue: IssueId,
  clean: z.boolean(),
}) satisfies Codec<T.LedgerEntryDelivered>;
export const LedgerEntry = z.union([LedgerEntryHarvested, LedgerEntryFailed, LedgerEntryConflicted, LedgerEntryTold, LedgerEntryReviewed, LedgerEntryFamily, LedgerEntryHandoff, LedgerEntryCalled, LedgerEntryHired, LedgerEntryMoment, LedgerEntryLevel, LedgerEntryTitled, LedgerEntryPurchased, LedgerEntryDailySettled, LedgerEntryCheckPassed, LedgerEntryReviewCompleted, LedgerEntryDelivered]) satisfies Codec<T.LedgerEntry>;
export const ChooseTitleRequest = z.object({
  achievement: z.exactOptional(z.string()),
  tier: z.exactOptional(z.number()),
}) satisfies Codec<T.ChooseTitleRequest>;
export const HostPanel = z.enum(T.HostPanelValues) satisfies Codec<T.HostPanel>;
export const HostRailRunningState = z.enum(T.HostRailRunningStateValues) satisfies Codec<T.HostRailRunningState>;
export const HostRailWorktree = z.object({
  path: z.string(),
  branch: z.exactOptional(z.string()),
  main: z.boolean(),
}) satisfies Codec<T.HostRailWorktree>;
export const HostRailTab = z.object({
  id: z.number(),
  title: z.string(),
  active: z.boolean(),
  kind: z.string(),
  running: z.exactOptional(z.boolean()),
  runningState: z.exactOptional(HostRailRunningState),
  runningAgent: z.exactOptional(z.string()),
  runningLabel: z.exactOptional(z.string()),
  attention: z.exactOptional(z.boolean()),
  sessionId: z.exactOptional(z.string()),
}) satisfies Codec<T.HostRailTab>;
export const HostRailProject = z.object({
  id: z.number(),
  name: z.string(),
  path: z.string(),
  initials: z.string(),
  active: z.boolean(),
  attention: z.boolean(),
  terminals: z.number(),
  shortcut: z.exactOptional(z.string()),
  branch: z.exactOptional(z.string()),
  mainRoot: z.exactOptional(z.string()),
  worktrees: z.exactOptional(z.array(HostRailWorktree)),
  tabs: z.exactOptional(z.array(HostRailTab)),
}) satisfies Codec<T.HostRailProject>;
export const HostRailFrame = z.object({
  projects: z.array(HostRailProject),
  panel: HostPanel,
  inspectorOpen: z.exactOptional(z.boolean()),
}) satisfies Codec<T.HostRailFrame>;
export const HostTreeItem: Codec<T.HostTreeItem> = z.lazy((): Codec<T.HostTreeItem> => z.object({
  id: z.string(),
  label: z.string(),
  tone: z.string(),
  hidden: z.exactOptional(z.boolean()),
  loading: z.exactOptional(z.boolean()),
  disabled: z.exactOptional(z.boolean()),
  children: z.exactOptional(z.array(HostTreeItem)),
}));
export const HostFileTreeFrame = z.object({
  root: z.exactOptional(z.string()),
  name: z.exactOptional(z.string()),
  items: z.array(HostTreeItem),
  expanded: z.exactOptional(z.array(z.string())),
  selected: z.exactOptional(z.string()),
  loading: z.exactOptional(z.boolean()),
}) satisfies Codec<T.HostFileTreeFrame>;
export const HostGitFileRow = z.object({
  path: z.string(),
  code: z.string(),
  tone: z.string(),
}) satisfies Codec<T.HostGitFileRow>;
export const HostGitBranch = z.object({
  name: z.string(),
  head: z.boolean(),
  upstream: z.exactOptional(z.string()),
}) satisfies Codec<T.HostGitBranch>;
export const HostGitWorktree = z.object({
  path: z.string(),
  branch: z.exactOptional(z.string()),
  main: z.boolean(),
  locked: z.boolean(),
  current: z.boolean(),
  changed: z.number(),
  conflicts: z.number(),
  ahead: z.number(),
  behind: z.number(),
  summary: z.exactOptional(z.string()),
  sessionBadge: z.exactOptional(z.string()),
  sessionRunning: z.exactOptional(z.boolean()),
}) satisfies Codec<T.HostGitWorktree>;
export const HostGitCommit = z.object({
  id: z.string(),
  short: z.string(),
  summary: z.string(),
  author: z.string(),
  time: z.number(),
}) satisfies Codec<T.HostGitCommit>;
export const HostGitPanelFrame = z.object({
  repo: z.boolean(),
  branch: z.exactOptional(z.string()),
  head: z.exactOptional(z.string()),
  upstream: z.exactOptional(z.string()),
  ahead: z.exactOptional(z.number()),
  behind: z.exactOptional(z.number()),
  staged: z.exactOptional(z.array(HostGitFileRow)),
  changes: z.exactOptional(z.array(HostGitFileRow)),
  conflicts: z.exactOptional(z.array(HostGitFileRow)),
  branches: z.exactOptional(z.array(HostGitBranch)),
  worktrees: z.exactOptional(z.array(HostGitWorktree)),
  log: z.exactOptional(z.array(HostGitCommit)),
  added: z.exactOptional(z.number()),
  removed: z.exactOptional(z.number()),
  lastFetchedAt: z.exactOptional(z.number()),
  error: z.exactOptional(z.string()),
  busy: z.boolean(),
}) satisfies Codec<T.HostGitPanelFrame>;
export const HostCodeCommitFilesPayload = z.object({
  commitId: z.string(),
}) satisfies Codec<T.HostCodeCommitFilesPayload>;
export const HostCodeSearchFilesPayload = z.object({
  query: z.string(),
}) satisfies Codec<T.HostCodeSearchFilesPayload>;
export const HostPaletteMode = z.enum(T.HostPaletteModeValues) satisfies Codec<T.HostPaletteMode>;
export const HostPaletteCommand = z.object({
  id: z.string(),
  label: z.string(),
  detail: z.exactOptional(z.string()),
  group: z.string(),
  shortcut: z.exactOptional(z.string()),
}) satisfies Codec<T.HostPaletteCommand>;
export const HostPaletteFileMatch = z.object({
  id: z.string(),
  label: z.string(),
  detail: z.string(),
  indices: z.array(z.number()),
}) satisfies Codec<T.HostPaletteFileMatch>;
export const HostPaletteSearchHit = z.object({
  id: z.string(),
  label: z.string(),
  detail: z.string(),
  ranges: z.array(z.tuple([z.number(), z.number()])),
}) satisfies Codec<T.HostPaletteSearchHit>;
export const HostPaletteItem = z.union([HostPaletteCommand, HostPaletteFileMatch, HostPaletteSearchHit]) satisfies Codec<T.HostPaletteItem>;
export const HostPaletteFrame = z.object({
  mode: HostPaletteMode,
  query: z.string(),
  items: z.array(HostPaletteItem),
  loading: z.boolean(),
  note: z.exactOptional(z.string()),
}) satisfies Codec<T.HostPaletteFrame>;
export const HostAction = z.discriminatedUnion("type", [z.object({
  type: z.literal("dismiss_farm_form"),
}), z.object({
  type: z.literal("farm_handset"),
  unfolded: z.boolean(),
  large: z.boolean(),
  game: z.boolean(),
  active_call: z.boolean(),
}), z.object({
  type: z.literal("farm_call"),
  id: z.string(),
  answered: z.boolean(),
}), z.object({
  type: z.literal("silence_farm_phone"),
}), z.object({
  type: z.literal("global_route"),
  path: z.string(),
}), z.object({
  type: z.literal("open_route"),
  path: z.string(),
}), z.object({
  type: z.literal("global_modal"),
  active: z.boolean(),
}), z.object({
  type: z.literal("applied"),
  topic: z.string(),
  rev: z.number(),
}), z.object({
  type: z.literal("ready"),
}), z.object({
  type: z.literal("call"),
  id: z.string(),
  op: z.string(),
  payload: z.exactOptional(z.unknown()),
}), z.object({
  type: z.literal("probe"),
  results: z.unknown(),
}), z.object({
  type: z.literal("openFarm"),
  repo: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("openRepoMap"),
}), z.object({
  type: z.literal("openTree"),
}), z.object({
  type: z.literal("open_terminal"),
  cwd: z.string(),
  title: z.exactOptional(z.string()),
  command: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("activate_project"),
  id: z.number(),
}), z.object({
  type: z.literal("activate_path"),
  path: z.string(),
}), z.object({
  type: z.literal("activate_tab"),
  path: z.string(),
  tab_id: z.number(),
}), z.object({
  type: z.literal("close_tab_at"),
  path: z.string(),
  tab_id: z.number(),
}), z.object({
  type: z.literal("new_terminal_at"),
  path: z.string(),
}), z.object({
  type: z.literal("new_chat_at"),
  path: z.string(),
  runtime: z.exactOptional(z.string()),
  session_id: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("open_file_adjacent"),
  path: z.string(),
  line: z.exactOptional(z.number()),
}), z.object({
  type: z.literal("open_diff_adjacent"),
  path: z.exactOptional(z.string()),
  staged: z.exactOptional(z.boolean()),
}), z.object({
  type: z.literal("bind_chat_session"),
  tab_id: z.number(),
  session_id: z.string(),
  runtime: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("add_project"),
}), z.object({
  type: z.literal("close_project"),
  id: z.number(),
}), z.object({
  type: z.literal("show_panel"),
  panel: HostPanel,
}), z.object({
  type: z.literal("expand_dir"),
  path: z.string(),
}), z.object({
  type: z.literal("collapse_dir"),
  path: z.string(),
}), z.object({
  type: z.literal("open_file"),
  path: z.string(),
}), z.object({
  type: z.literal("reveal_in_terminal"),
  path: z.string(),
}), z.object({
  type: z.literal("open_diff"),
  path: z.exactOptional(z.string()),
  staged: z.boolean(),
}), z.object({
  type: z.literal("stage"),
  paths: z.array(z.string()),
}), z.object({
  type: z.literal("unstage"),
  paths: z.array(z.string()),
}), z.object({
  type: z.literal("discard"),
  paths: z.array(z.string()),
}), z.object({
  type: z.literal("commit"),
  message: z.string(),
}), z.object({
  type: z.literal("checkout"),
  branch: z.string(),
}), z.object({
  type: z.literal("add_worktree"),
  branch: z.string(),
}), z.object({
  type: z.literal("remove_worktree"),
  path: z.string(),
  force: z.exactOptional(z.boolean()),
}), z.object({
  type: z.literal("open_commit"),
  id: z.string(),
}), z.object({
  type: z.literal("refresh_git"),
}), z.object({
  type: z.literal("fetch_git"),
}), z.object({
  type: z.literal("pull_git"),
}), z.object({
  type: z.literal("code_select_path"),
  path: z.string(),
}), z.object({
  type: z.literal("palette_query"),
  query: z.string(),
}), z.object({
  type: z.literal("palette_select"),
  id: z.string(),
}), z.object({
  type: z.literal("palette_close"),
}), z.object({
  type: z.literal("search"),
  query: z.string(),
  regex: z.exactOptional(z.boolean()),
  case_sensitive: z.exactOptional(z.boolean()),
}), z.object({
  type: z.literal("open_hit"),
  path: z.string(),
  line: z.number(),
}), z.object({
  type: z.literal("toggle_devtools"),
}), z.object({
  type: z.literal("detach_devtools"),
}), z.object({
  type: z.literal("close_devtools"),
}), z.object({
  type: z.literal("devtools_inspector_mode"),
  enabled: z.boolean(),
}), z.object({
  type: z.literal("devtools_highlight"),
  test_id: z.exactOptional(z.string()),
  x: z.exactOptional(z.number()),
  y: z.exactOptional(z.number()),
  width: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
  label: z.exactOptional(z.string()),
  source: z.exactOptional(z.string()),
  surface: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("devtools_jump_source"),
  path: z.string(),
  line: z.exactOptional(z.number()),
})]) satisfies Codec<T.HostAction>;
export const HostThemeChoice = z.enum(T.HostThemeChoiceValues) satisfies Codec<T.HostThemeChoice>;
export const HostMotionChoice = z.enum(T.HostMotionChoiceValues) satisfies Codec<T.HostMotionChoice>;
export const DesktopConnectionMode = z.enum(T.DesktopConnectionModeValues) satisfies Codec<T.DesktopConnectionMode>;
export const DesktopConnectionSource = z.enum(T.DesktopConnectionSourceValues) satisfies Codec<T.DesktopConnectionSource>;
export const DesktopConnectionSnapshot = z.object({
  activeMode: DesktopConnectionMode,
  activeUrl: z.exactOptional(z.string()),
  activeLabel: z.exactOptional(z.string()),
  configuredMode: DesktopConnectionMode,
  configuredUrl: z.exactOptional(z.string()),
  configuredLabel: z.exactOptional(z.string()),
  tokenHint: z.exactOptional(z.string()),
  source: DesktopConnectionSource,
  restartRequired: z.boolean(),
}) satisfies Codec<T.DesktopConnectionSnapshot>;
export const ConnectionSaveRequest = z.object({
  url: z.string(),
  token: z.exactOptional(z.string()),
  pairCode: z.exactOptional(z.string()),
  deviceName: z.exactOptional(z.string()),
  label: z.exactOptional(z.string()),
}) satisfies Codec<T.ConnectionSaveRequest>;
export const HostSoundName = z.enum(T.HostSoundNameValues) satisfies Codec<T.HostSoundName>;
export const HostFontPayload = z.object({
  monoFont: z.exactOptional(z.string()),
  terminalFontSize: z.exactOptional(z.number()),
  uiFontSize: z.exactOptional(z.number()),
}) satisfies Codec<T.HostFontPayload>;
export const HostIslandTriggerMode = z.enum(T.HostIslandTriggerModeValues) satisfies Codec<T.HostIslandTriggerMode>;
export const HostIslandCompactStyle = z.enum(T.HostIslandCompactStyleValues) satisfies Codec<T.HostIslandCompactStyle>;
export const HostIslandAgentVisibility = z.enum(T.HostIslandAgentVisibilityValues) satisfies Codec<T.HostIslandAgentVisibility>;
export const HostIslandAgentPolicy = z.object({
  visibility: z.exactOptional(HostIslandAgentVisibility),
  ringTone: z.exactOptional(z.string()),
  showRuntimeBadge: z.exactOptional(z.boolean()),
}) satisfies Codec<T.HostIslandAgentPolicy>;
export const HostIslandPayload = z.object({
  enabled: z.exactOptional(z.boolean()),
  triggerMode: z.exactOptional(HostIslandTriggerMode),
  compactStyle: z.exactOptional(HostIslandCompactStyle),
  redactDetails: z.exactOptional(z.boolean()),
  agentPolicies: z.exactOptional(z.record(z.string(), HostIslandAgentPolicy)),
}) satisfies Codec<T.HostIslandPayload>;
export const HostNotifyPayload = z.object({
  title: z.string(),
  body: z.string(),
}) satisfies Codec<T.HostNotifyPayload>;
export const HostTrayPayload = z.object({
  title: z.string(),
  lines: z.array(z.string()),
}) satisfies Codec<T.HostTrayPayload>;
export const HostOpenTerminalPayload = z.object({
  cwd: z.string(),
  title: z.exactOptional(z.string()),
  command: z.exactOptional(z.string()),
}) satisfies Codec<T.HostOpenTerminalPayload>;
export const HostOpenUrlPayload = z.object({
  url: z.string(),
}) satisfies Codec<T.HostOpenUrlPayload>;
export const HostOpenFilePayload = z.object({
  path: z.string(),
  worktree: z.exactOptional(z.string()),
}) satisfies Codec<T.HostOpenFilePayload>;
export const HostSaveFilePayload = z.object({
  path: z.string(),
  name: z.exactOptional(z.string()),
}) satisfies Codec<T.HostSaveFilePayload>;
export const HostIdPayload = z.object({
  id: z.exactOptional(z.string()),
}) satisfies Codec<T.HostIdPayload>;
export const HostVoiceMutePayload = z.object({
  id: z.exactOptional(z.string()),
  muted: z.boolean(),
}) satisfies Codec<T.HostVoiceMutePayload>;
export const HostVoiceSayPayload = z.object({
  id: z.exactOptional(z.string()),
  text: z.string(),
}) satisfies Codec<T.HostVoiceSayPayload>;
export const HostPlayAudioPayload = z.object({
  path: z.string(),
  position: z.exactOptional(z.number()),
}) satisfies Codec<T.HostPlayAudioPayload>;
export const HostPlaySoundPayload = z.object({
  name: HostSoundName,
}) satisfies Codec<T.HostPlaySoundPayload>;
export const HostReadFilePayload = z.object({
  path: z.string(),
}) satisfies Codec<T.HostReadFilePayload>;
export const HostSha256Payload = z.object({
  text: z.string(),
}) satisfies Codec<T.HostSha256Payload>;
export const HostRandomBytesPayload = z.object({
  length: z.number(),
}) satisfies Codec<T.HostRandomBytesPayload>;
export const HostQrPayload = z.object({
  text: z.string(),
  border: z.exactOptional(z.number()),
}) satisfies Codec<T.HostQrPayload>;
export const NoteAppletInfo = z.object({
  noteId: z.string(),
  noteType: z.string(),
  appName: z.string(),
  bundleId: z.string(),
  bundlePath: z.string(),
  alwaysOnTop: z.boolean(),
  installed: z.boolean(),
}) satisfies Codec<T.NoteAppletInfo>;
export const HostAppletInstallPayload = z.object({
  noteId: z.string(),
  noteType: z.string(),
  appName: z.string(),
  alwaysOnTop: z.boolean(),
}) satisfies Codec<T.HostAppletInstallPayload>;
export const HostAppletIdPayload = z.object({
  noteId: z.string(),
}) satisfies Codec<T.HostAppletIdPayload>;
export const AppletRemoveResult = z.object({
  removed: z.boolean(),
  bundlePath: z.exactOptional(z.string()),
}) satisfies Codec<T.AppletRemoveResult>;
export const AppletOpenResult = z.object({
  opened: z.boolean(),
  bundlePath: z.string(),
}) satisfies Codec<T.AppletOpenResult>;
export const HostCaptureWebViewPayload = z.object({
  width: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
}) satisfies Codec<T.HostCaptureWebViewPayload>;
export const HostVdpDiscoverPayload = z.object({
  extraHomes: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.HostVdpDiscoverPayload>;
export const HostVdpCallPayload = z.object({
  wsUrl: z.exactOptional(z.string()),
  port: z.exactOptional(z.number()),
  token: z.exactOptional(z.string()),
  method: z.string(),
  params: z.exactOptional(z.unknown()),
  sessionId: z.exactOptional(z.string()),
  timeoutMs: z.exactOptional(z.number()),
}) satisfies Codec<T.HostVdpCallPayload>;
export const HostCapturedImage = z.object({
  mime: z.string(),
  data: z.string(),
  width: z.number(),
  height: z.number(),
}) satisfies Codec<T.HostCapturedImage>;
export const HostCommandLineState = z.object({
  command: z.string(),
  link: z.string(),
  installed: z.boolean(),
  onPath: z.boolean(),
  taken: z.boolean(),
}) satisfies Codec<T.HostCommandLineState>;
export const QrMatrix = z.object({
  size: z.number(),
  rows: z.array(z.string()),
}) satisfies Codec<T.QrMatrix>;
export const HostLocalFile = z.object({
  path: z.string(),
  name: z.string(),
  type: z.string(),
  size: z.number(),
}) satisfies Codec<T.HostLocalFile>;
export const HostLocalFolder = z.object({
  path: z.string(),
  name: z.string(),
  git: z.boolean(),
}) satisfies Codec<T.HostLocalFolder>;
export const HostVideoEngineKind = z.enum(T.HostVideoEngineKindValues) satisfies Codec<T.HostVideoEngineKind>;
export const HostVideoFileKind = z.enum(T.HostVideoFileKindValues) satisfies Codec<T.HostVideoFileKind>;
export const HostVideoSceneEntry = z.object({
  id: z.string(),
  label: z.string(),
  file: z.string(),
  startSecs: z.number(),
  durationSecs: z.number(),
}) satisfies Codec<T.HostVideoSceneEntry>;
export const HostVideoAudioTrack = z.object({
  id: z.string(),
  label: z.string(),
  file: z.string(),
  startSecs: z.number(),
  gain: z.number(),
}) satisfies Codec<T.HostVideoAudioTrack>;
export const HostVideoProjectFile = z.object({
  path: z.string(),
  name: z.string(),
  kind: HostVideoFileKind,
  bytes: z.number(),
  modifiedMs: z.number(),
}) satisfies Codec<T.HostVideoProjectFile>;
export const HostVideoProject = z.object({
  root: z.string(),
  name: z.string(),
  hasManifest: z.boolean(),
  engineKind: HostVideoEngineKind,
  width: z.number(),
  height: z.number(),
  fps: z.number(),
  durationSecs: z.number(),
  entry: z.string(),
  activeEntry: z.exactOptional(z.string()),
  audioWav: z.exactOptional(z.string()),
  scenes: z.array(HostVideoSceneEntry),
  audioTracks: z.array(HostVideoAudioTrack),
  files: z.array(HostVideoProjectFile),
}) satisfies Codec<T.HostVideoProject>;
export const HostVideoProjectSummary = z.object({
  root: z.string(),
  name: z.string(),
  hasManifest: z.boolean(),
  modifiedMs: z.number(),
}) satisfies Codec<T.HostVideoProjectSummary>;
export const HostVideoDefaultRoot = z.object({
  root: z.string(),
  projects: z.array(HostVideoProjectSummary),
}) satisfies Codec<T.HostVideoDefaultRoot>;
export const HostVideoScanPayload = z.object({
  root: z.string(),
}) satisfies Codec<T.HostVideoScanPayload>;
export const HostVideoInitPayload = z.object({
  root: z.exactOptional(z.string()),
  name: z.exactOptional(z.string()),
}) satisfies Codec<T.HostVideoInitPayload>;
export const HostVideoReadFilePayload = z.object({
  root: z.string(),
  path: z.string(),
}) satisfies Codec<T.HostVideoReadFilePayload>;
export const HostVideoFileContent = z.object({
  path: z.string(),
  content: z.string(),
  bytes: z.number(),
}) satisfies Codec<T.HostVideoFileContent>;
export const HostVideoWriteFilePayload = z.object({
  root: z.string(),
  path: z.string(),
  content: z.string(),
}) satisfies Codec<T.HostVideoWriteFilePayload>;
export const HostVideoWriteResult = z.object({
  path: z.string(),
  bytes: z.number(),
  sha256: z.string(),
}) satisfies Codec<T.HostVideoWriteResult>;
export const HostVideoExportFramePayload = z.object({
  root: z.string(),
  entry: z.string(),
  timeSecs: z.number(),
  dark: z.boolean(),
  outPath: z.exactOptional(z.string()),
}) satisfies Codec<T.HostVideoExportFramePayload>;
export const HostVideoExportMp4Payload = z.object({
  root: z.string(),
  entry: z.exactOptional(z.string()),
  fps: z.exactOptional(z.number()),
  width: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
  dark: z.boolean(),
  outPath: z.exactOptional(z.string()),
}) satisfies Codec<T.HostVideoExportMp4Payload>;
export const HostVideoExportResult = z.object({
  saved: z.boolean(),
  outPath: z.exactOptional(z.string()),
  bytes: z.number(),
  sha256: z.exactOptional(z.string()),
  frames: z.exactOptional(z.number()),
  durationSecs: z.exactOptional(z.number()),
}) satisfies Codec<T.HostVideoExportResult>;
export const HostLiveVoicePhase = z.enum(T.HostLiveVoicePhaseValues) satisfies Codec<T.HostLiveVoicePhase>;
export const HostLiveVoiceTurnPhase = z.enum(T.HostLiveVoiceTurnPhaseValues) satisfies Codec<T.HostLiveVoiceTurnPhase>;
export const TrajectorySummary = z.object({
  runs: z.number(),
  steps: z.number(),
  modelMs: z.number(),
  toolMs: z.number(),
  input: z.number(),
  cacheRead: z.number(),
  output: z.number(),
}) satisfies Codec<T.TrajectorySummary>;
export const TrajectoryRunView = z.object({
  run: z.exactOptional(z.string()),
  asked: z.exactOptional(SessionEvent),
  steps: z.array(SessionEvent),
  summary: TrajectorySummary,
}) satisfies Codec<T.TrajectoryRunView>;
export const TrajectoryStepDuration = z.object({
  seq: z.number(),
  durationMs: z.number(),
}) satisfies Codec<T.TrajectoryStepDuration>;
export const ToolTarget = z.object({
  path: z.string(),
  line: z.exactOptional(z.number()),
  canDiff: z.boolean(),
}) satisfies Codec<T.ToolTarget>;
export const TrajectoryStepMeta = z.object({
  seq: z.number(),
  durationMs: z.number(),
  readableInput: z.exactOptional(z.string()),
  collapsedSummary: z.exactOptional(z.string()),
  toolName: z.exactOptional(z.string()),
  argSummary: z.exactOptional(z.string()),
  resultSummary: z.exactOptional(z.string()),
  target: z.exactOptional(ToolTarget),
}) satisfies Codec<T.TrajectoryStepMeta>;
export const TrajectoryWaterfallLane = z.enum(T.TrajectoryWaterfallLaneValues) satisfies Codec<T.TrajectoryWaterfallLane>;
export const TrajectoryLaneSpan = z.object({
  lane: TrajectoryWaterfallLane,
  start: z.number(),
  end: z.number(),
  seq: z.number(),
}) satisfies Codec<T.TrajectoryLaneSpan>;
export const TrajectoryWaterfallRun = z.object({
  start: z.number(),
  end: z.number(),
  share: z.number(),
}) satisfies Codec<T.TrajectoryWaterfallRun>;
export const TrajectoryWaterfall = z.object({
  runs: z.array(TrajectoryWaterfallRun),
  spans: z.array(TrajectoryLaneSpan),
}) satisfies Codec<T.TrajectoryWaterfall>;
export const SessionTrajectoryProjection = z.object({
  shown: z.array(SessionEvent),
  runs: z.array(TrajectoryRunView),
  waterfall: TrajectoryWaterfall,
  summary: TrajectorySummary,
  stepDurations: z.array(TrajectoryStepDuration),
  stepMeta: z.array(TrajectoryStepMeta),
  telemetry: SessionTelemetry,
}) satisfies Codec<T.SessionTrajectoryProjection>;
export const HostLiveVoiceState = z.object({
  phase: HostLiveVoicePhase,
  muted: z.boolean(),
  micLevel: z.number(),
  problem: z.string().nullable(),
  heard: z.string(),
  said: z.string(),
  turnPhase: HostLiveVoiceTurnPhase,
  reconnectAttempt: z.number(),
  micSilentWarning: z.boolean(),
  trajectory: z.exactOptional(SessionTrajectoryProjection),
}) satisfies Codec<T.HostLiveVoiceState>;
export const HostAsrPhase = z.enum(T.HostAsrPhaseValues) satisfies Codec<T.HostAsrPhase>;
export const HostAsrState = z.object({
  phase: HostAsrPhase,
  micLevel: z.number(),
  text: z.string(),
  partial: z.string(),
  rawText: z.exactOptional(z.string()),
  problem: z.string().nullable(),
}) satisfies Codec<T.HostAsrState>;
export const HostSpeechAudioPhase = z.enum(T.HostSpeechAudioPhaseValues) satisfies Codec<T.HostSpeechAudioPhase>;
export const HostSpeechAudioState = z.object({
  phase: HostSpeechAudioPhase,
  problem: z.string().nullable(),
}) satisfies Codec<T.HostSpeechAudioState>;
export const HostPhoneCallLog = z.object({
  call: InboxItem,
  answered: z.boolean(),
}) satisfies Codec<T.HostPhoneCallLog>;
export const HostViewParams = z.object({
  view: z.exactOptional(z.string()),
  locale: z.exactOptional(Locale),
  motion: z.exactOptional(HostMotionChoice),
  route: z.exactOptional(z.string()),
  role: z.exactOptional(z.string()),
  assetsDir: z.exactOptional(z.string()),
  globalShell: z.exactOptional(z.boolean()),
  connectionMode: z.exactOptional(DesktopConnectionMode),
}) satisfies Codec<T.HostViewParams>;
export const HostChatPaneParams = z.object({
  tabId: z.number(),
  cwd: z.string(),
  repo: z.exactOptional(z.string()),
  sessionId: z.string(),
  runtime: z.string(),
  title: z.exactOptional(z.string()),
}) satisfies Codec<T.HostChatPaneParams>;
export const HostFarmFormParams = z.object({
  repo: z.string(),
  station: z.exactOptional(z.number()),
  session: z.exactOptional(z.string()),
  issue: z.exactOptional(z.string()),
  kind: z.string(),
  helperId: z.exactOptional(z.string()),
  helperName: z.exactOptional(z.string()),
  helperRole: z.exactOptional(z.string()),
  agentId: z.exactOptional(z.string()),
}) satisfies Codec<T.HostFarmFormParams>;
export const HostFarmCalls = z.object({
  open: z.boolean(),
  narrow: z.boolean(),
  ringing: InboxItem.nullable(),
  missed: z.array(InboxItem),
  log: z.array(HostPhoneCallLog),
}) satisfies Codec<T.HostFarmCalls>;
export const HostFarmPhoneParams = z.object({
  unfolded: z.boolean(),
  calls: HostFarmCalls,
}) satisfies Codec<T.HostFarmPhoneParams>;
export const HostDevToolsParams = z.object({
  detached: z.boolean(),
}) satisfies Codec<T.HostDevToolsParams>;
export const HostTitleBar = z.object({
  top: z.number(),
  left: z.number(),
}) satisfies Codec<T.HostTitleBar>;
export const HostCapability = z.enum(T.HostCapabilityValues) satisfies Codec<T.HostCapability>;
export const HostIslandSettings = z.object({
  islandEnabled: z.boolean(),
  islandTriggerMode: HostIslandTriggerMode,
  islandCompactStyle: HostIslandCompactStyle,
  islandRedactDetails: z.boolean(),
  islandAgentPolicies: z.record(z.string(), HostIslandAgentPolicy),
}) satisfies Codec<T.HostIslandSettings>;
export const HostInfo = z.object({
  version: z.string(),
  titleBar: HostTitleBar,
  monoFont: z.string(),
  monoFonts: z.array(z.string()),
  terminalFontSize: z.number(),
  uiFontSize: z.number(),
  theme: HostThemeChoice,
  motion: HostMotionChoice,
  capabilities: z.array(HostCapability),
  islandEnabled: z.boolean(),
  islandTriggerMode: HostIslandTriggerMode,
  islandCompactStyle: HostIslandCompactStyle,
  islandRedactDetails: z.boolean(),
  islandAgentPolicies: z.record(z.string(), HostIslandAgentPolicy),
}) satisfies Codec<T.HostInfo>;
export const HostFontSettings = z.object({
  monoFont: z.string(),
  terminalFontSize: z.number(),
  uiFontSize: z.number(),
}) satisfies Codec<T.HostFontSettings>;
export const HostOpenedTerminal = z.object({
  terminalId: z.string(),
}) satisfies Codec<T.HostOpenedTerminal>;
export const HostSavedFile = z.object({
  saved: z.boolean(),
}) satisfies Codec<T.HostSavedFile>;
export const HostFileBytes = z.object({
  data: z.string(),
  type: z.string(),
  name: z.string(),
}) satisfies Codec<T.HostFileBytes>;
export const HostAssetsDir = z.object({
  path: z.string(),
}) satisfies Codec<T.HostAssetsDir>;
export const HostHex = z.object({
  hex: z.string(),
}) satisfies Codec<T.HostHex>;
export const UpdateManual = z.enum(T.UpdateManualValues) satisfies Codec<T.UpdateManual>;
export const UpdateFailureKind = z.enum(T.UpdateFailureKindValues) satisfies Codec<T.UpdateFailureKind>;
export const UpdateState = z.discriminatedUnion("_tag", [z.object({
  _tag: z.literal("disabled"),
  version: z.string(),
}), z.object({
  _tag: z.literal("idle"),
  version: z.string(),
  checkedAt: z.exactOptional(z.number()),
}), z.object({
  _tag: z.literal("checking"),
  version: z.string(),
}), z.object({
  _tag: z.literal("downloading"),
  version: z.string(),
  next: z.string(),
  percent: z.number(),
  downloadedBytes: z.number(),
  totalBytes: z.number(),
  speedBps: z.exactOptional(z.number()),
}), z.object({
  _tag: z.literal("verifying"),
  version: z.string(),
  next: z.string(),
}), z.object({
  _tag: z.literal("ready"),
  version: z.string(),
  next: z.string(),
  notes: z.array(z.string()),
  newFarm: z.boolean(),
  page: z.string(),
}), z.object({
  _tag: z.literal("installing"),
  version: z.string(),
  next: z.string(),
}), z.object({
  _tag: z.literal("manual"),
  version: z.string(),
  next: z.string(),
  why: UpdateManual,
  page: z.string(),
}), z.object({
  _tag: z.literal("failed"),
  version: z.string(),
  why: z.string(),
  kind: z.exactOptional(UpdateFailureKind),
  page: z.exactOptional(z.string()),
})]) satisfies Codec<T.UpdateState>;
export const HostDevToolsVisibility = z.object({
  visible: z.boolean(),
}) satisfies Codec<T.HostDevToolsVisibility>;
export const VdpUiBounds = z.object({
  x: z.number(),
  y: z.number(),
  width: z.number(),
  height: z.number(),
}) satisfies Codec<T.VdpUiBounds>;
export const VdpUiInspectAtResult = z.object({
  hit: z.boolean(),
  surface: z.exactOptional(z.string()),
  testId: z.exactOptional(z.string()),
  role: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
  route: z.exactOptional(z.string()),
  source: z.exactOptional(z.string()),
  bounds: z.exactOptional(VdpUiBounds),
}) satisfies Codec<T.VdpUiInspectAtResult>;
export const HostInspectorFrame = z.object({
  inspecting: z.boolean(),
  selection: VdpUiInspectAtResult.nullable(),
}) satisfies Codec<T.HostInspectorFrame>;
export const HostFarmKey = z.enum(T.HostFarmKeyValues) satisfies Codec<T.HostFarmKey>;
export const HostOp = z.discriminatedUnion("op", [z.object({
  op: z.literal("host.info"),
}), z.object({
  op: z.literal("host.updateState"),
}), z.object({
  op: z.literal("host.updateCheck"),
}), z.object({
  op: z.literal("host.updateInstall"),
}), z.object({
  op: z.literal("host.cliState"),
}), z.object({
  op: z.literal("host.cliInstall"),
}), z.object({
  op: z.literal("host.cliRemove"),
}), z.object({
  op: z.literal("host.cliReplace"),
}), z.object({
  op: z.literal("host.font"),
  payload: HostFontPayload,
}), z.object({
  op: z.literal("host.notify"),
  payload: HostNotifyPayload,
}), z.object({
  op: z.literal("host.tray"),
  payload: HostTrayPayload,
}), z.object({
  op: z.literal("host.locale"),
  payload: Locale,
}), z.object({
  op: z.literal("host.reveal"),
  payload: z.string(),
}), z.object({
  op: z.literal("host.theme"),
  payload: HostThemeChoice,
}), z.object({
  op: z.literal("host.motion"),
  payload: HostMotionChoice,
}), z.object({
  op: z.literal("host.island"),
  payload: HostIslandPayload,
}), z.object({
  op: z.literal("host.openTerminal"),
  payload: HostOpenTerminalPayload,
}), z.object({
  op: z.literal("host.openUrl"),
  payload: HostOpenUrlPayload,
}), z.object({
  op: z.literal("host.openFile"),
  payload: HostOpenFilePayload,
}), z.object({
  op: z.literal("host.pickFile"),
}), z.object({
  op: z.literal("host.pickFolder"),
}), z.object({
  op: z.literal("host.saveFile"),
  payload: HostSaveFilePayload,
}), z.object({
  op: z.literal("host.speechState"),
  payload: HostIdPayload,
}), z.object({
  op: z.literal("host.speechStart"),
  payload: HostIdPayload,
}), z.object({
  op: z.literal("host.speechStop"),
  payload: HostIdPayload,
}), z.object({
  op: z.literal("host.asrState"),
  payload: HostIdPayload,
}), z.object({
  op: z.literal("host.asrStart"),
  payload: HostIdPayload,
}), z.object({
  op: z.literal("host.asrStop"),
  payload: HostIdPayload,
}), z.object({
  op: z.literal("host.voiceState"),
  payload: HostIdPayload,
}), z.object({
  op: z.literal("host.voiceStart"),
  payload: HostIdPayload,
}), z.object({
  op: z.literal("host.voiceStop"),
  payload: HostIdPayload,
}), z.object({
  op: z.literal("host.voiceMute"),
  payload: HostVoiceMutePayload,
}), z.object({
  op: z.literal("host.voiceSay"),
  payload: HostVoiceSayPayload,
}), z.object({
  op: z.literal("host.playAudio"),
  payload: HostPlayAudioPayload,
}), z.object({
  op: z.literal("host.playSound"),
  payload: HostPlaySoundPayload,
}), z.object({
  op: z.literal("host.stopAudio"),
}), z.object({
  op: z.literal("host.readFile"),
  payload: HostReadFilePayload,
}), z.object({
  op: z.literal("host.assetsDir"),
}), z.object({
  op: z.literal("host.sha256"),
  payload: HostSha256Payload,
}), z.object({
  op: z.literal("host.randomBytes"),
  payload: HostRandomBytesPayload,
}), z.object({
  op: z.literal("host.qr"),
  payload: HostQrPayload,
}), z.object({
  op: z.literal("host.appletList"),
}), z.object({
  op: z.literal("host.appletInstall"),
  payload: HostAppletInstallPayload,
}), z.object({
  op: z.literal("host.appletUninstall"),
  payload: HostAppletIdPayload,
}), z.object({
  op: z.literal("host.appletOpen"),
  payload: HostAppletIdPayload,
}), z.object({
  op: z.literal("host.captureWebView"),
  payload: HostCaptureWebViewPayload,
}), z.object({
  op: z.literal("host.vdpDiscover"),
  payload: HostVdpDiscoverPayload,
}), z.object({
  op: z.literal("host.vdpCall"),
  payload: HostVdpCallPayload,
}), z.object({
  op: z.literal("host.codeCommitFiles"),
  payload: HostCodeCommitFilesPayload,
}), z.object({
  op: z.literal("host.codeSearchFiles"),
  payload: HostCodeSearchFilesPayload,
}), z.object({
  op: z.literal("host.videoDefaultRoot"),
}), z.object({
  op: z.literal("host.videoScan"),
  payload: HostVideoScanPayload,
}), z.object({
  op: z.literal("host.videoInit"),
  payload: HostVideoInitPayload,
}), z.object({
  op: z.literal("host.videoReadFile"),
  payload: HostVideoReadFilePayload,
}), z.object({
  op: z.literal("host.videoWriteFile"),
  payload: HostVideoWriteFilePayload,
}), z.object({
  op: z.literal("host.videoExportFrame"),
  payload: HostVideoExportFramePayload,
}), z.object({
  op: z.literal("host.videoExportMp4"),
  payload: HostVideoExportMp4Payload,
})]) satisfies Codec<T.HostOp>;
export const IssueStatusTone = z.enum(T.IssueStatusToneValues) satisfies Codec<T.IssueStatusTone>;
export const IssueStatusSpec = z.object({
  status: IssueStatus,
  closed: z.boolean(),
  order: z.number(),
  tone: IssueStatusTone,
}) satisfies Codec<T.IssueStatusSpec>;
export const IssueScope = z.enum(T.IssueScopeValues) satisfies Codec<T.IssueScope>;
export const IssueRef = z.object({
  id: z.string(),
  number: z.exactOptional(z.number()),
}) satisfies Codec<T.IssueRef>;
export const GitHubRefKind = z.enum(T.GitHubRefKindValues) satisfies Codec<T.GitHubRefKind>;
export const GitHubRefState = z.enum(T.GitHubRefStateValues) satisfies Codec<T.GitHubRefState>;
export const GitHubRefOrigin = z.enum(T.GitHubRefOriginValues) satisfies Codec<T.GitHubRefOrigin>;
export const GitHubChecks = z.object({
  passed: z.number(),
  failed: z.number(),
  pending: z.number(),
}) satisfies Codec<T.GitHubChecks>;
export const GitHubRef = z.object({
  kind: GitHubRefKind,
  origin: GitHubRefOrigin,
  url: z.string(),
  repo: z.string(),
  number: z.number(),
  title: z.exactOptional(z.string()),
  state: z.exactOptional(GitHubRefState),
  author: z.exactOptional(z.string()),
  head: z.exactOptional(z.string()),
  base: z.exactOptional(z.string()),
  additions: z.exactOptional(z.number()),
  deletions: z.exactOptional(z.number()),
  checks: z.exactOptional(GitHubChecks),
  labels: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.GitHubRef>;
export const AcceptanceResult = z.enum(T.AcceptanceResultValues) satisfies Codec<T.AcceptanceResult>;
export const MediaAnnotationKind = z.enum(T.MediaAnnotationKindValues) satisfies Codec<T.MediaAnnotationKind>;
export const MediaAnnotationPoint = z.object({
  x: z.number(),
  y: z.number(),
}) satisfies Codec<T.MediaAnnotationPoint>;
export const MediaAnnotationRect = z.object({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
}) satisfies Codec<T.MediaAnnotationRect>;
export const MediaAnnotationSeverity = z.enum(T.MediaAnnotationSeverityValues) satisfies Codec<T.MediaAnnotationSeverity>;
export const MediaAnnotationSide = z.enum(T.MediaAnnotationSideValues) satisfies Codec<T.MediaAnnotationSide>;
export const MediaAnnotationStatus = z.enum(T.MediaAnnotationStatusValues) satisfies Codec<T.MediaAnnotationStatus>;
export const MediaAnnotation = z.object({
  id: z.string(),
  number: z.number(),
  kind: z.exactOptional(MediaAnnotationKind),
  rect: MediaAnnotationRect,
  to: z.exactOptional(MediaAnnotationPoint),
  side: z.exactOptional(MediaAnnotationSide),
  severity: MediaAnnotationSeverity,
  title: z.string(),
  body: z.exactOptional(z.string()),
  status: MediaAnnotationStatus,
  issueId: z.exactOptional(IssueId),
  baseRowId: z.exactOptional(z.string()),
  author: z.exactOptional(z.string()),
  createdAt: z.exactOptional(z.number()),
  updatedAt: z.exactOptional(z.number()),
}) satisfies Codec<T.MediaAnnotation>;
export const ComparePair = z.object({
  label: z.string(),
  before: z.exactOptional(z.string()),
  after: z.string(),
  annotations: z.exactOptional(z.array(MediaAnnotation)),
}) satisfies Codec<T.ComparePair>;
export const AcceptanceCheck = z.object({
  row: z.string(),
  result: AcceptanceResult,
  proof: z.string(),
  compare: z.exactOptional(z.array(ComparePair)),
}) satisfies Codec<T.AcceptanceCheck>;
export const AcceptancePreset = z.enum(T.AcceptancePresetValues) satisfies Codec<T.AcceptancePreset>;
export const EvidenceSide = z.enum(T.EvidenceSideValues) satisfies Codec<T.EvidenceSide>;
export const IssueEvidenceInput = z.object({
  id: z.string(),
  row: z.string(),
  side: EvidenceSide,
  label: z.exactOptional(z.string()),
  sourcePath: z.exactOptional(z.string()),
  attachmentId: z.exactOptional(z.string()),
}) satisfies Codec<T.IssueEvidenceInput>;
export const MilestoneKind = z.enum(T.MilestoneKindValues) satisfies Codec<T.MilestoneKind>;
export const Milestone = z.object({
  at: z.number(),
  kind: MilestoneKind,
  who: z.exactOptional(z.string()),
  text: z.string(),
  said: z.exactOptional(z.string()),
  run: z.exactOptional(z.string()),
  fix: z.exactOptional(Missing),
}) satisfies Codec<T.Milestone>;
export const IssueTimeline = z.object({
  milestones: z.array(Milestone),
  spent: z.exactOptional(Spent),
}) satisfies Codec<T.IssueTimeline>;
export const ActivityFoldEntry = z.object({
  key: z.string(),
  at: z.number(),
  dayKey: z.string(),
  isMessage: z.boolean(),
  milestoneKind: z.exactOptional(MilestoneKind),
  hasSaid: z.boolean(),
  attachRunSteps: z.boolean(),
}) satisfies Codec<T.ActivityFoldEntry>;
export const ActivityFoldRow = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("day"),
  key: z.string(),
  at: z.number(),
}), z.object({
  kind: z.literal("item"),
  key: z.string(),
  index: z.number(),
  quiet: z.boolean(),
}), z.object({
  kind: z.literal("fold"),
  key: z.string(),
  indices: z.array(z.number()),
})]) satisfies Codec<T.ActivityFoldRow>;
export const IssueReportMemoryScope = z.enum(T.IssueReportMemoryScopeValues) satisfies Codec<T.IssueReportMemoryScope>;
export const IssueReportMemory = z.object({
  text: z.string(),
  scope: IssueReportMemoryScope,
}) satisfies Codec<T.IssueReportMemory>;
export const IssueReport = z.object({
  summary: z.string(),
  questions: z.array(Question),
  checks: z.array(AcceptanceCheck),
  remember: z.array(IssueReportMemory),
  prSubmit: z.boolean(),
  answer: z.exactOptional(IssueAnswer),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
}) satisfies Codec<T.IssueReport>;
export const AppliedIssue = z.object({
  constraints: z.exactOptional(IssueConstraints),
  id: IssueId,
  number: z.number(),
  title: z.string(),
  description: z.string(),
  mandate: IssueMandate,
  conflict: z.exactOptional(Conflict),
  repo: z.exactOptional(z.string()),
  machineId: z.exactOptional(z.string()),
  assignments: z.array(Assignment),
  assignedAgent: z.exactOptional(z.string()),
  sessions: z.exactOptional(z.array(SessionId)),
  priority: Priority,
  rank: z.exactOptional(z.number()),
  createdAt: z.number(),
  queuedAt: z.exactOptional(z.number()),
  closedAt: z.exactOptional(z.number()),
  delivered: z.exactOptional(Landing),
  canceled: z.exactOptional(IssueCanceled),
  parent: z.exactOptional(IssueId),
  blockedBy: z.array(IssueId),
  cron: z.exactOptional(z.string()),
  status: IssueStatus,
  moves: z.array(IssueMoveOption),
  pullRequest: z.exactOptional(PullRequest),
  deliver: Deliverable,
  reviewedAt: z.exactOptional(z.number()),
  deliveryEvidence: z.exactOptional(DeliveryEvidence),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
  findings: z.array(Finding),
  questions: z.array(Question),
  refining: z.exactOptional(IssueRefining),
  lastRun: z.exactOptional(IssueLastRun),
  answer: z.exactOptional(IssueAnswer),
  stage: IssueStage,
  attachments: z.exactOptional(z.array(Attachment)),
  tags: z.exactOptional(z.array(z.string())),
  startAt: z.exactOptional(z.number()),
  dueAt: z.exactOptional(z.number()),
  owner: z.exactOptional(ActorRef),
  relations: z.exactOptional(z.array(IssueRelation)),
  projects: z.exactOptional(z.array(z.string())),
  bodyNoteId: NoteId,
  acceptanceNoteId: z.exactOptional(NoteId),
  acceptance: z.exactOptional(AcceptanceProgress),
  seq: z.number(),
}) satisfies Codec<T.AppliedIssue>;
export const IssueUpdate = z.object({
  title: z.exactOptional(z.string()),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  machineId: z.exactOptional(z.string()),
  priority: z.exactOptional(Priority),
  acceptance: z.exactOptional(z.array(z.string())),
  deliver: z.exactOptional(Deliverable),
  before: z.exactOptional(z.string()),
  attachments: z.exactOptional(z.array(z.string())),
  parent: z.exactOptional(z.string()),
  blockedBy: z.exactOptional(z.array(z.string())),
  tags: z.exactOptional(z.array(z.string())),
  startAt: z.exactOptional(z.number()),
  dueAt: z.exactOptional(z.number()),
  owner: z.exactOptional(ActorRef),
  relations: z.exactOptional(z.array(IssueRelation)),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
}) satisfies Codec<T.IssueUpdate>;
export const IssueHistory = z.object({
  issue: Issue,
  summary: BoardIssueSummary,
  sessions: z.array(Session),
  missingSessions: z.array(SessionId),
}) satisfies Codec<T.IssueHistory>;
export const IssueRefineRequest = z.object({
  text: z.exactOptional(z.string()),
  edit: z.exactOptional(IssueUpdate),
}) satisfies Codec<T.IssueRefineRequest>;
export const IssueRequest = z.object({
  constraints: z.exactOptional(IssueConstraints),
  title: z.string(),
  parent: z.exactOptional(IssueId),
  blockedBy: z.exactOptional(z.array(IssueId)),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  machineId: z.exactOptional(z.string()),
  priority: z.exactOptional(Priority),
  deliver: z.exactOptional(Deliverable),
  autoSubmitPr: z.exactOptional(z.boolean()),
  acceptance: z.exactOptional(z.array(z.string())),
  acceptancePreset: z.exactOptional(AcceptancePreset),
  attachments: z.exactOptional(z.array(z.string())),
  tags: z.exactOptional(z.array(z.string())),
  startAt: z.exactOptional(z.number()),
  dueAt: z.exactOptional(z.number()),
  owner: z.exactOptional(ActorRef),
  relations: z.exactOptional(z.array(IssueRelation)),
  bodyNoteId: z.exactOptional(NoteId),
  requestKey: z.exactOptional(z.string()),
}) satisfies Codec<T.IssueRequest>;
export const CommentRequest = z.object({
  text: z.string(),
  sendKey: z.exactOptional(z.string()),
}) satisfies Codec<T.CommentRequest>;
export const IssueReviewRequest = z.object({
  revision: z.exactOptional(ReviewRevision),
  pass: z.boolean(),
  findings: z.exactOptional(z.array(z.string())),
  text: z.exactOptional(z.string()),
}) satisfies Codec<T.IssueReviewRequest>;
export const IssueFilter = z.object({
  status: z.exactOptional(IssueStatus),
  text: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  tag: z.exactOptional(z.string()),
  limit: z.exactOptional(z.number()),
  closed: z.exactOptional(z.boolean()),
  wantsUser: z.exactOptional(z.boolean()),
}) satisfies Codec<T.IssueFilter>;
export const IssueChildDraft = z.object({
  id: z.string(),
  title: z.exactOptional(z.string()),
  brief: z.string(),
  needs: z.exactOptional(z.array(z.string())),
  agent: z.exactOptional(z.string()),
  check: z.exactOptional(z.string()),
  scope: z.exactOptional(z.array(z.string())),
  acceptance: z.exactOptional(z.boolean()),
}) satisfies Codec<T.IssueChildDraft>;
export const IssueSplitRequest = z.object({
  title: z.exactOptional(z.string()),
  tasks: z.array(IssueChildDraft),
}) satisfies Codec<T.IssueSplitRequest>;
export const IssueStatusRequest = z.object({
  revision: z.exactOptional(ReviewRevision),
  status: IssueStatus,
  text: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  edit: z.exactOptional(IssueUpdate),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
  requestKey: z.exactOptional(z.string()),
}) satisfies Codec<T.IssueStatusRequest>;
export const IssueWatch = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("history"),
  session: SessionId,
  events: z.array(SessionEvent),
}), z.object({
  kind: z.literal("state"),
  issue: Issue,
  sessions: z.array(Session),
  sessionIds: z.array(SessionId),
  settled: z.boolean(),
  omittedSessions: z.number(),
}), z.object({
  kind: z.literal("event"),
  session: SessionId,
  event: SessionEvent,
}), z.object({
  kind: z.literal("gap"),
  session: SessionId,
  before: z.exactOptional(z.number()),
}), z.object({
  kind: z.literal("missing"),
  issue: IssueId,
})]) satisfies Codec<T.IssueWatch>;
export const IssueConversationGetInput = z.object({
  id: z.string(),
}) satisfies Codec<T.IssueConversationGetInput>;
export const IssueGithubListInput = z.object({
  id: z.string(),
}) satisfies Codec<T.IssueGithubListInput>;
export const IssueComment = z.object({
  id: z.string(),
  issueId: IssueId,
  author: ActorRef,
  body: z.string(),
  mentions: z.array(ActorRef),
  attachments: z.array(Attachment),
  sendKey: z.exactOptional(z.string()),
  createdAt: z.number(),
  updatedAt: z.exactOptional(z.number()),
}) satisfies Codec<T.IssueComment>;
export const IssueCommentListInput = z.object({
  id: z.string(),
  limit: z.exactOptional(z.number()),
  before: z.exactOptional(z.number()),
}) satisfies Codec<T.IssueCommentListInput>;
export const IssueCommentCreateInput = z.object({
  id: z.string(),
  text: z.string(),
  sendKey: z.exactOptional(z.string()),
  attachments: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.IssueCommentCreateInput>;
export const IssueCommentDeleteInput = z.object({
  id: z.string(),
  commentId: z.string(),
}) satisfies Codec<T.IssueCommentDeleteInput>;
export const IssueDiffGetInput = z.object({
  id: z.string(),
  sinceTree: z.exactOptional(z.string()),
}) satisfies Codec<T.IssueDiffGetInput>;
export const IssueReviewInput = z.object({
  revision: z.exactOptional(ReviewRevision),
  id: z.string(),
  pass: z.boolean(),
  findings: z.exactOptional(z.array(z.string())),
  text: z.exactOptional(z.string()),
}) satisfies Codec<T.IssueReviewInput>;
export const IssueSplitInput = z.object({
  id: z.string(),
  title: z.exactOptional(z.string()),
  tasks: z.array(IssueChildDraft),
}) satisfies Codec<T.IssueSplitInput>;
export const IssueGetInput = z.object({
  id: z.string(),
}) satisfies Codec<T.IssueGetInput>;
export const IssueRunListInput = z.object({
  id: z.string(),
}) satisfies Codec<T.IssueRunListInput>;
export const IssueTimelineGetInput = z.object({
  id: z.string(),
}) satisfies Codec<T.IssueTimelineGetInput>;
export const IssueUpdateInput = z.object({
  id: z.string(),
  title: z.exactOptional(z.string()),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  machineId: z.exactOptional(z.string()),
  priority: z.exactOptional(Priority),
  acceptance: z.exactOptional(z.array(z.string())),
  deliver: z.exactOptional(Deliverable),
  before: z.exactOptional(z.string()),
  attachments: z.exactOptional(z.array(z.string())),
  parent: z.exactOptional(z.string()),
  blockedBy: z.exactOptional(z.array(z.string())),
  tags: z.exactOptional(z.array(z.string())),
  startAt: z.exactOptional(z.number()),
  dueAt: z.exactOptional(z.number()),
  owner: z.exactOptional(ActorRef),
  relations: z.exactOptional(z.array(IssueRelation)),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
}) satisfies Codec<T.IssueUpdateInput>;
export const IssueDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<T.IssueDeleteInput>;
export const IssueStatusUpdateInput = z.object({
  revision: z.exactOptional(ReviewRevision),
  id: z.string(),
  status: IssueStatus,
  text: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  edit: z.exactOptional(IssueUpdate),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
  requestKey: z.exactOptional(z.string()),
}) satisfies Codec<T.IssueStatusUpdateInput>;
export const IssueRefineInput = z.object({
  id: z.string(),
  text: z.exactOptional(z.string()),
  edit: z.exactOptional(IssueUpdate),
}) satisfies Codec<T.IssueRefineInput>;
export const TriagePatch = z.object({
  priority: z.exactOptional(Priority),
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  tags: z.exactOptional(z.array(z.string())),
  status: z.exactOptional(IssueStatus),
  relations: z.exactOptional(z.array(IssueRelation)),
  dueAt: z.exactOptional(z.number()),
}) satisfies Codec<T.TriagePatch>;
export const BacklogTriageSuggestion = z.object({
  id: z.string(),
  issueId: IssueId,
  issueNumber: z.number(),
  issueTitle: z.string(),
  reason: z.string(),
  summary: z.string(),
  source: ActorKind,
  patch: TriagePatch,
  createdAt: z.number(),
}) satisfies Codec<T.BacklogTriageSuggestion>;
export const DigestIssueRef = z.object({
  id: IssueId,
  number: z.number(),
  title: z.string(),
  detail: z.string(),
  stuck: z.exactOptional(StuckReason),
}) satisfies Codec<T.DigestIssueRef>;
export const DigestProgressSummary = z.object({
  asking: z.array(DigestIssueRef),
  reviewing: z.array(DigestIssueRef),
  stuck: z.array(DigestIssueRef),
  working: z.array(DigestIssueRef),
  completedRecent: z.array(DigestIssueRef),
  runsTotal: z.number(),
  runsCompleted: z.number(),
  runsFailed: z.number(),
  runsInterrupted: z.number(),
  tokensSpent: z.number(),
}) satisfies Codec<T.DigestProgressSummary>;
export const MorningDigest = z.object({
  generatedAt: z.number(),
  windowStart: z.number(),
  windowEnd: z.number(),
  progress: DigestProgressSummary,
  repoHealth: z.array(RepoHealth),
  triage: z.array(BacklogTriageSuggestion),
}) satisfies Codec<T.MorningDigest>;
export const IssueDigestGetInput = z.object({
  windowHours: z.exactOptional(z.number()),
}) satisfies Codec<T.IssueDigestGetInput>;
export const BacklogTriageSuggestInput = z.object({
  issueId: z.string(),
  reason: z.string(),
  summary: z.exactOptional(z.string()),
  patch: TriagePatch,
}) satisfies Codec<T.BacklogTriageSuggestInput>;
export const BacklogTriageConfirmInput = z.object({
  id: z.string(),
}) satisfies Codec<T.BacklogTriageConfirmInput>;
export const BacklogTriageDismissInput = z.object({
  id: z.string(),
}) satisfies Codec<T.BacklogTriageDismissInput>;
export const RuntimeRef = z.object({
  machineId: z.string(),
  runtimeId: z.string(),
}) satisfies Codec<T.RuntimeRef>;
export const MachineRuntimeSummary = z.object({
  id: z.string(),
  label: z.string(),
  models: z.array(ModelEntry),
  capabilities: z.array(RuntimeCapability),
  available: z.boolean(),
}) satisfies Codec<T.MachineRuntimeSummary>;
export const MachineInfo = z.object({
  id: z.string(),
  name: z.string(),
  platform: MachinePlatform,
  status: MachineStatus,
  here: z.boolean(),
  ephemeral: z.boolean(),
  joinedAt: z.number(),
  lastSeenAt: z.exactOptional(z.number()),
  runtimes: z.array(MachineRuntimeSummary),
}) satisfies Codec<T.MachineInfo>;
export const MachineInputKind = z.enum(T.MachineInputKindValues) satisfies Codec<T.MachineInputKind>;
export const MachineHello = z.object({
  type: z.literal("machine.hello"),
  machineId: z.string(),
  name: z.string(),
  platform: MachinePlatform,
  ephemeral: z.boolean(),
  runtimes: z.array(MachineRuntimeSummary),
}) satisfies Codec<T.MachineHello>;
export const MachineHelloAck = z.object({
  type: z.literal("machine.helloAck"),
  machineId: z.string(),
  serverVersion: z.string(),
  heartbeatMs: z.number(),
}) satisfies Codec<T.MachineHelloAck>;
export const MachineInventory = z.object({
  type: z.literal("machine.inventory"),
  machineId: z.string(),
  runtimes: z.array(MachineRuntimeSummary),
}) satisfies Codec<T.MachineInventory>;
export const MachinePing = z.object({
  type: z.literal("machine.ping"),
  ts: z.number(),
}) satisfies Codec<T.MachinePing>;
export const MachinePong = z.object({
  type: z.literal("machine.pong"),
  ts: z.number(),
}) satisfies Codec<T.MachinePong>;
export const MachineSessionOpen = z.object({
  type: z.literal("session.open"),
  requestId: z.string(),
  sessionId: z.string(),
  runtimeId: z.string(),
  repoRef: z.exactOptional(z.string()),
  workdir: z.exactOptional(z.string()),
  systemPrompt: z.exactOptional(z.string()),
  model: z.exactOptional(z.string()),
  effort: z.exactOptional(z.string()),
  mcpSessionToken: z.exactOptional(z.string()),
  env: z.record(z.string(), z.string()),
}) satisfies Codec<T.MachineSessionOpen>;
export const MachineSessionOpened = z.object({
  type: z.literal("session.opened"),
  requestId: z.string(),
  sessionId: z.string(),
  ok: z.boolean(),
  workdir: z.exactOptional(z.string()),
  error: z.exactOptional(z.string()),
}) satisfies Codec<T.MachineSessionOpened>;
export const MachineSessionInput = z.object({
  type: z.literal("session.input"),
  requestId: z.string(),
  sessionId: z.string(),
  inputId: z.string(),
  kind: MachineInputKind,
  text: z.exactOptional(z.string()),
  model: z.exactOptional(z.string()),
  effort: z.exactOptional(z.string()),
}) satisfies Codec<T.MachineSessionInput>;
export const MachineSessionAck = z.object({
  type: z.literal("session.ack"),
  requestId: z.string(),
  sessionId: z.string(),
  inputId: z.string(),
  ok: z.boolean(),
  error: z.exactOptional(z.string()),
}) satisfies Codec<T.MachineSessionAck>;
export const MachineRespondPayload = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("permission_allow_once"),
}), z.object({
  kind: z.literal("permission_allow_always"),
}), z.object({
  kind: z.literal("permission_deny"),
  message: z.exactOptional(z.string()),
}), z.object({
  kind: z.literal("interaction_select"),
  option_id: z.string(),
}), z.object({
  kind: z.literal("interaction_select_many"),
  option_ids: z.array(z.string()),
}), z.object({
  kind: z.literal("interaction_custom"),
  text: z.string(),
}), z.object({
  kind: z.literal("interaction_cancel"),
})]) satisfies Codec<T.MachineRespondPayload>;
export const MachineSessionRespond = z.object({
  type: z.literal("session.respond"),
  requestId: z.string(),
  sessionId: z.string(),
  targetId: z.string(),
  decision: MachineRespondPayload,
}) satisfies Codec<T.MachineSessionRespond>;
export const MachineSessionAttach = z.object({
  type: z.literal("session.attach"),
  requestId: z.string(),
  sessionId: z.string(),
  afterSeq: z.number(),
}) satisfies Codec<T.MachineSessionAttach>;
export const MachineSessionEvent = z.object({
  type: z.literal("session.event"),
  sessionId: z.string(),
  seq: z.number(),
  at: z.number(),
  eventJson: z.string(),
  terminal: z.boolean(),
}) satisfies Codec<T.MachineSessionEvent>;
export const MachineSessionRecord = z.object({
  type: z.literal("session.record"),
  sessionId: z.string(),
  seq: z.number(),
  recordJson: z.string(),
}) satisfies Codec<T.MachineSessionRecord>;
export const MachineMcpRequest = z.object({
  type: z.literal("mcp.request"),
  requestId: z.string(),
  sessionId: z.string(),
  sessionToken: z.string(),
  method: z.string(),
  path: z.string(),
  body: z.string(),
}) satisfies Codec<T.MachineMcpRequest>;
export const MachineMcpResponse = z.object({
  type: z.literal("mcp.response"),
  requestId: z.string(),
  status: z.number(),
  contentType: z.string(),
  body: z.string(),
}) satisfies Codec<T.MachineMcpResponse>;
export const MachineAttachmentFetch = z.object({
  type: z.literal("attachment.fetch"),
  requestId: z.string(),
  attachmentId: z.string(),
}) satisfies Codec<T.MachineAttachmentFetch>;
export const MachineAttachmentData = z.object({
  type: z.literal("attachment.data"),
  requestId: z.string(),
  ok: z.boolean(),
  mime: z.exactOptional(z.string()),
  bytesB64: z.exactOptional(z.string()),
  error: z.exactOptional(z.string()),
}) satisfies Codec<T.MachineAttachmentData>;
export const MachineWireError = z.object({
  type: z.literal("error"),
  requestId: z.exactOptional(z.string()),
  code: z.string(),
  message: z.string(),
}) satisfies Codec<T.MachineWireError>;
export const MachineWireFrame = z.discriminatedUnion("type", [MachineHello, MachineHelloAck, MachineInventory, MachinePing, MachinePong, MachineSessionOpen, MachineSessionOpened, MachineSessionInput, MachineSessionAck, MachineSessionRespond, MachineSessionAttach, MachineSessionEvent, MachineSessionRecord, MachineMcpRequest, MachineMcpResponse, MachineAttachmentFetch, MachineAttachmentData, MachineWireError]) satisfies Codec<T.MachineWireFrame>;
export const MediaInputFileInput = z.object({
  id: z.string(),
}) satisfies Codec<T.MediaInputFileInput>;
export const MediaInputUploadFileInput = z.object({
  id: z.string(),
  path: z.string(),
}) satisfies Codec<T.MediaInputUploadFileInput>;
export const MediaAudioAccountRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
}) satisfies Codec<T.MediaAudioAccountRequest>;
export const MediaAudioRequest = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("speakers"),
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  speakers: z.array(MediaSpeakersRequestSpeakers),
  segments: z.array(MediaSpeakersRequestSegments),
  format: MediaAudioFormat,
}), z.object({
  kind: z.literal("voiceDesign"),
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  text: z.string(),
  instruction: z.string(),
  format: MediaAudioFormat,
}), z.object({
  kind: z.literal("clone"),
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  input: z.string(),
  name: z.exactOptional(z.string()),
  consent: z.literal(true),
}), z.object({
  kind: z.literal("transcription"),
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  input: z.string(),
  allowUpload: z.literal(true),
  diarize: z.exactOptional(z.boolean()),
  keyterms: z.exactOptional(z.array(z.string())),
  streaming: z.exactOptional(z.boolean()),
})]) satisfies Codec<T.MediaAudioRequest>;
export const MediaInputRequest = z.object({
  kind: MediaInputKind,
  name: z.string(),
  mime: z.string(),
  size: z.number(),
}) satisfies Codec<T.MediaInputRequest>;
export const MediaInputPhase = z.enum(T.MediaInputPhaseValues) satisfies Codec<T.MediaInputPhase>;
export const MediaInput = z.object({
  id: z.string(),
  kind: MediaInputKind,
  name: z.string(),
  mime: z.string(),
  size: z.number(),
  phase: MediaInputPhase,
  hash: z.string().nullable(),
  createdAt: z.number(),
  expiresAt: z.number(),
  canDelete: z.boolean(),
}) satisfies Codec<T.MediaInput>;
export const MediaImageFormat = z.enum(T.MediaImageFormatValues) satisfies Codec<T.MediaImageFormat>;
export const MediaImageRequest = z.object({
  id: z.string(),
  prompt: z.string(),
  format: MediaImageFormat,
  width: z.number(),
  height: z.number(),
  seed: z.exactOptional(z.number()),
  steps: z.exactOptional(z.number()),
  guidance: z.exactOptional(z.number()),
  negativePrompt: z.exactOptional(z.string()),
  enhance: z.boolean(),
  watermark: z.boolean(),
}) satisfies Codec<T.MediaImageRequest>;
export const MediaUnderstandingRequest = z.object({
  id: z.string(),
  prompt: z.string(),
  inputs: z.array(z.string()),
  connection: z.string(),
  revision: z.number(),
  allowUpload: z.literal(true),
  maxOutputTokens: z.number(),
}) satisfies Codec<T.MediaUnderstandingRequest>;
export const MediaUnderstandingAuthorizationRequest = z.object({
  id: z.string(),
  prompt: z.string(),
  inputs: z.array(z.string()),
  connection: z.string(),
  revision: z.number(),
  allowUpload: z.literal(true),
  maxOutputTokens: z.number(),
  channel: z.string(),
}) satisfies Codec<T.MediaUnderstandingAuthorizationRequest>;
export const MediaSpeechEvent = z.discriminatedUnion("type", [z.object({
  type: z.literal("format"),
  sampleRate: z.number(),
  channels: z.number(),
  bitDepth: z.literal(16),
}), z.object({
  type: z.literal("audio"),
  sequence: z.number(),
  audio: z.string(),
}), z.object({
  type: z.literal("done"),
}), z.object({
  type: z.literal("failed"),
})]) satisfies Codec<T.MediaSpeechEvent>;
export const MediaSpeechRequest = z.object({
  id: z.string(),
  text: z.string(),
  voice: z.string(),
  format: MediaAudioFormat,
  asynchronous: z.exactOptional(z.boolean()),
  streaming: z.exactOptional(z.boolean()),
  connection: z.string(),
  revision: z.number(),
}) satisfies Codec<T.MediaSpeechRequest>;
export const MediaJobRequest = z.object({
  id: z.string(),
}) satisfies Codec<T.MediaJobRequest>;
export const JobKind = z.enum(T.JobKindValues) satisfies Codec<T.JobKind>;
export const LibraryOriginFetchedFrom = z.union([z.object({
  url: z.string(),
}), z.object({
  path: z.string(),
})]) satisfies Codec<T.LibraryOriginFetchedFrom>;
export const LibraryOrigin = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("generated"),
  job: z.string(),
  jobKind: JobKind,
}), z.object({
  kind: z.literal("uploaded"),
  channel: z.exactOptional(z.string()),
  message: z.exactOptional(MessageId),
}), z.object({
  kind: z.literal("fetched"),
  agent: z.string(),
  session: z.exactOptional(SessionId),
  from: LibraryOriginFetchedFrom,
})]) satisfies Codec<T.LibraryOrigin>;
export const LibraryItem = z.object({
  attachment: Attachment,
  origin: LibraryOrigin,
  addedAt: z.number(),
  lastAt: z.number(),
}) satisfies Codec<T.LibraryItem>;
export const LibraryOriginKind = z.enum(T.LibraryOriginKindValues) satisfies Codec<T.LibraryOriginKind>;
export const LibraryFileKind = z.enum(T.LibraryFileKindValues) satisfies Codec<T.LibraryFileKind>;
export const LibrarySort = z.enum(T.LibrarySortValues) satisfies Codec<T.LibrarySort>;
export const LibraryListRequest = z.object({
  origin: z.exactOptional(LibraryOriginKind),
  type: z.exactOptional(LibraryFileKind),
  text: z.exactOptional(z.string()),
  sort: z.exactOptional(LibrarySort),
}) satisfies Codec<T.LibraryListRequest>;
export const LibraryAddRequest = z.object({
  attachment: z.exactOptional(z.string()),
  url: z.exactOptional(z.string()),
  path: z.exactOptional(z.string()),
  name: z.exactOptional(z.string()),
}) satisfies Codec<T.LibraryAddRequest>;
export const MediaInputAdoptInput = z.object({
  attachment: z.string(),
}) satisfies Codec<T.MediaInputAdoptInput>;
export const LibraryItemDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<T.LibraryItemDeleteInput>;
export const Id = z.string() satisfies Codec<T.Id>;
export const VoiceId = z.string() satisfies Codec<T.VoiceId>;
export const SpeakerId = z.string() satisfies Codec<T.SpeakerId>;
export const InputName = z.string() satisfies Codec<T.InputName>;
export const Tokens = z.number() satisfies Codec<T.Tokens>;
export const LibraryItems = z.array(z.object({
  attachment: Attachment,
  origin: LibraryOrigin,
  addedAt: z.number(),
  lastAt: z.number(),
})) satisfies Codec<T.LibraryItems>;
export const RecallPreview = z.object({
  lines: z.array(z.string()),
  chars: z.number(),
  limit: z.number(),
}) satisfies Codec<T.RecallPreview>;
export const MemoryKind = z.enum(T.MemoryKindValues) satisfies Codec<T.MemoryKind>;
export const Memory = z.object({
  id: z.string(),
  agent: z.string(),
  kind: MemoryKind,
  text: z.string(),
  author: ActorKind,
  repo: z.exactOptional(z.string()),
  session: z.exactOptional(SessionId),
  at: z.number(),
  recalled: z.number(),
  recalledAt: z.exactOptional(z.number()),
  fading: z.boolean(),
  source: z.exactOptional(z.string()),
  scope: z.exactOptional(z.string()),
  title: z.exactOptional(z.string()),
  importance: z.exactOptional(z.number()),
  replacedBy: z.exactOptional(z.string()),
}) satisfies Codec<T.Memory>;
export const MemoryRequest = z.object({
  text: z.string(),
  repo: z.exactOptional(z.string()),
  requestKey: z.exactOptional(z.string()),
  kind: z.exactOptional(MemoryKind),
  scope: z.exactOptional(z.string()),
  title: z.exactOptional(z.string()),
  importance: z.exactOptional(z.number()),
}) satisfies Codec<T.MemoryRequest>;
export const MemoryScope = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("global"),
}), z.object({
  kind: z.literal("repo"),
  repo: z.string(),
}), z.object({
  kind: z.literal("farm"),
}), z.object({
  kind: z.literal("unknown"),
})]) satisfies Codec<T.MemoryScope>;
export const MemoryFound = z.object({
  id: z.string(),
  agent: z.string(),
  kind: MemoryKind,
  text: z.string(),
  author: ActorKind,
  repo: z.exactOptional(z.string()),
  session: z.exactOptional(SessionId),
  at: z.number(),
  recalled: z.number(),
  recalledAt: z.exactOptional(z.number()),
  fading: z.boolean(),
  source: z.string(),
  score: z.number(),
  scope: MemoryScope,
  title: z.exactOptional(z.string()),
  importance: z.exactOptional(z.number()),
  replacedBy: z.exactOptional(z.string()),
}) satisfies Codec<T.MemoryFound>;
export const MemorySearch = z.object({
  found: z.array(MemoryFound),
  coverage: z.array(z.string()),
}) satisfies Codec<T.MemorySearch>;
export const MemorySourceInfo = z.object({
  name: z.string(),
  label: z.string(),
  on: z.boolean(),
  off: z.string(),
  canList: z.boolean(),
  canForget: z.boolean(),
  transcripts: z.boolean(),
}) satisfies Codec<T.MemorySourceInfo>;
export const MemoryList = z.object({
  memories: z.array(Memory),
  sources: z.array(MemorySourceInfo),
}) satisfies Codec<T.MemoryList>;
export const MemoryListInput = z.object({
  agent: z.string(),
}) satisfies Codec<T.MemoryListInput>;
export const MemoryRecallInput = z.object({
  agent: z.string(),
  repo: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
}) satisfies Codec<T.MemoryRecallInput>;
export const MemoryCreateInput = z.object({
  agent: z.string(),
  text: z.string(),
  repo: z.exactOptional(z.string()),
  requestKey: z.exactOptional(z.string()),
  kind: z.exactOptional(MemoryKind),
  scope: z.exactOptional(z.string()),
  title: z.exactOptional(z.string()),
  importance: z.exactOptional(z.number()),
}) satisfies Codec<T.MemoryCreateInput>;
export const MemorySearchInput = z.object({
  agent: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
}) satisfies Codec<T.MemorySearchInput>;
export const MemoryDeleteInput = z.object({
  agent: z.string(),
  memory: z.string(),
}) satisfies Codec<T.MemoryDeleteInput>;
export const NoteTypeSpec = z.object({
  noteType: NoteType,
  slug: z.string(),
  entryPath: z.string(),
  entryMime: z.string(),
  defaultDirs: z.array(z.string()),
  exportSuffix: z.string(),
}) satisfies Codec<T.NoteTypeSpec>;
export const NoteFileEncoding = z.enum(T.NoteFileEncodingValues) satisfies Codec<T.NoteFileEncoding>;
export const NoteVersion = z.object({
  version: z.number(),
  size: z.number(),
  note: z.string(),
  by: z.string(),
  byName: z.string(),
  at: z.number(),
}) satisfies Codec<T.NoteVersion>;
export const NoteCover = z.object({
  path: z.string(),
  url: z.string(),
  mime: z.string(),
  seq: z.number(),
  width: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
  assetPath: z.exactOptional(z.string()),
  focalY: z.exactOptional(z.number()),
  source: z.exactOptional(z.string()),
  prompt: z.exactOptional(z.string()),
  updatedAt: z.number(),
}) satisfies Codec<T.NoteCover>;
export const NoteCoverSetRequest = z.object({
  id: NoteId,
  seq: z.exactOptional(z.number()),
  mime: z.exactOptional(z.string()),
  data: z.exactOptional(z.string()),
  width: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
  assetPath: z.exactOptional(z.string()),
  focalY: z.exactOptional(z.number()),
  source: z.exactOptional(z.string()),
  prompt: z.exactOptional(z.string()),
  clear: z.exactOptional(z.boolean()),
}) satisfies Codec<T.NoteCoverSetRequest>;
export const NoteAssetImportRequest = z.object({
  id: NoteId,
  sourcePath: z.exactOptional(z.string()),
  attachmentId: z.exactOptional(z.string()),
  mediaJobId: z.exactOptional(z.string()),
  url: z.exactOptional(z.string()),
  targetPath: z.exactOptional(z.string()),
  appendMediaBlock: z.exactOptional(z.boolean()),
  afterBlockId: z.exactOptional(z.string()),
  setAsCover: z.exactOptional(z.boolean()),
  focalY: z.exactOptional(z.number()),
  source: z.exactOptional(z.string()),
  prompt: z.exactOptional(z.string()),
  caption: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteAssetImportRequest>;
export const NotePreviewMinimapShape = z.object({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
  kind: z.string(),
  label: z.exactOptional(z.string()),
}) satisfies Codec<T.NotePreviewMinimapShape>;
export const NotePreviewOutlineItem = z.object({
  depth: z.number(),
  text: z.string(),
  kind: z.string(),
  checked: z.exactOptional(z.boolean()),
}) satisfies Codec<T.NotePreviewOutlineItem>;
export const NotePreview = z.discriminatedUnion("_tag", [z.object({
  _tag: z.literal("doc"),
  heading: z.exactOptional(z.string()),
  excerpt: z.string(),
  blockCount: z.number(),
  slideCount: z.number(),
  outline: z.array(NotePreviewOutlineItem),
}), z.object({
  _tag: z.literal("base"),
  sheetName: z.exactOptional(z.string()),
  columns: z.array(z.string()),
  rows: z.array(z.array(z.string())),
  totalRows: z.number(),
  totalCols: z.number(),
}), z.object({
  _tag: z.literal("canvas"),
  shapes: z.array(NotePreviewMinimapShape),
  nodeCount: z.number(),
  theme: z.exactOptional(z.string()),
}), z.object({
  _tag: z.literal("media"),
  mediaKind: z.string(),
  caption: z.exactOptional(z.string()),
  durationSec: z.exactOptional(z.number()),
  frameAsset: z.exactOptional(z.string()),
  framePath: z.exactOptional(z.string()),
})]) satisfies Codec<T.NotePreview>;
export const Note = z.object({
  id: NoteId,
  title: z.string(),
  noteType: NoteType,
  parentId: z.exactOptional(NoteId),
  sortOrder: z.number(),
  inTree: z.exactOptional(z.boolean()),
  by: z.string(),
  byName: z.string(),
  version: z.number(),
  seq: z.number(),
  versions: z.array(NoteVersion),
  at: z.number(),
  updated: z.number(),
  preview: z.exactOptional(NotePreview),
  cover: z.exactOptional(NoteCover),
}) satisfies Codec<T.Note>;
export const NoteFileMeta = z.object({
  path: z.string(),
  mime: z.string(),
  size: z.number(),
  hash: z.string(),
  updatedAt: z.number(),
}) satisfies Codec<T.NoteFileMeta>;
export const NoteAssetImportResult = z.object({
  note: Note,
  assetPath: z.string(),
  file: NoteFileMeta,
  cover: z.exactOptional(NoteCover),
  appendedBlockId: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteAssetImportResult>;
export const NoteExportPreset = z.enum(T.NoteExportPresetValues) satisfies Codec<T.NoteExportPreset>;
export const NoteExportHtmlRequest = z.object({
  id: NoteId,
  version: z.exactOptional(z.number()),
  preset: z.exactOptional(NoteExportPreset),
  includeSpeakerNotes: z.exactOptional(z.boolean()),
  print: z.exactOptional(z.boolean()),
}) satisfies Codec<T.NoteExportHtmlRequest>;
export const NoteExportHtmlResult = z.object({
  path: z.string(),
  url: z.string(),
  filename: z.string(),
  bytes: z.number(),
}) satisfies Codec<T.NoteExportHtmlResult>;
export const NotePreviewSwatch = z.object({
  name: z.string(),
  light: z.string(),
  dark: z.exactOptional(z.string()),
}) satisfies Codec<T.NotePreviewSwatch>;
export const NotePreviewKpi = z.object({
  label: z.string(),
  value: z.string(),
}) satisfies Codec<T.NotePreviewKpi>;
export const NoteFileListRequest = z.object({
  id: NoteId,
  prefix: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteFileListRequest>;
export const NoteFileListResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  files: z.array(NoteFileMeta),
}) satisfies Codec<T.NoteFileListResult>;
export const NoteFileGetRequest = z.object({
  id: NoteId,
  path: z.string(),
  version: z.exactOptional(z.number()),
}) satisfies Codec<T.NoteFileGetRequest>;
export const NoteFileContent = z.object({
  noteId: NoteId,
  path: z.string(),
  mime: z.string(),
  encoding: NoteFileEncoding,
  content: z.string(),
  size: z.number(),
  hash: z.string(),
  updatedAt: z.number(),
}) satisfies Codec<T.NoteFileContent>;
export const NoteFileWriteItem = z.object({
  path: z.string(),
  content: z.string(),
  encoding: z.exactOptional(NoteFileEncoding),
  mime: z.exactOptional(z.string()),
  expectedHash: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteFileWriteItem>;
export const NoteFileWriteRequest = z.object({
  id: NoteId,
  files: z.array(NoteFileWriteItem),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
  announce: z.exactOptional(z.boolean()),
}) satisfies Codec<T.NoteFileWriteRequest>;
export const SuggestionChange = z.object({
  content: z.exactOptional(z.string()),
  patch: z.exactOptional(z.string()),
  target: z.exactOptional(z.string()),
  delete: z.exactOptional(z.boolean()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.SuggestionChange>;
export const SuggestionStatus = z.enum(T.SuggestionStatusValues) satisfies Codec<T.SuggestionStatus>;
export const Suggestion = z.object({
  id: SuggestionId,
  noteId: NoteId,
  path: z.string(),
  author: z.string(),
  baseRev: z.number(),
  baseHash: z.exactOptional(z.string()),
  change: SuggestionChange,
  status: SuggestionStatus,
  createdAt: z.number(),
  resolvedAt: z.exactOptional(z.number()),
  resolvedBy: z.exactOptional(z.string()),
  cursorStart: z.exactOptional(z.string()),
  cursorEnd: z.exactOptional(z.string()),
  startOffset: z.exactOptional(z.number()),
  endOffset: z.exactOptional(z.number()),
}) satisfies Codec<T.Suggestion>;
export const NoteFileWriteResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  files: z.array(NoteFileMeta),
  frontiers: z.exactOptional(z.string()),
  suggestions: z.exactOptional(z.array(Suggestion)),
}) satisfies Codec<T.NoteFileWriteResult>;
export const NoteFileDeleteRequest = z.object({
  id: NoteId,
  path: z.string(),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteFileDeleteRequest>;
export const NoteFileDeleteResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  path: z.string(),
  frontiers: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteFileDeleteResult>;
export const NoteTypeInfo = z.object({
  type: NoteType,
  title: z.string(),
  summary: z.string(),
  entry: z.string(),
  references: z.array(z.string()),
}) satisfies Codec<T.NoteTypeInfo>;
export const NoteTypeReadRequest = z.object({
  type: NoteType,
  reference: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteTypeReadRequest>;
export const NoteTypeGuide = z.object({
  type: NoteType,
  title: z.string(),
  reference: z.string().nullable(),
  content: z.string(),
  references: z.array(z.string()),
}) satisfies Codec<T.NoteTypeGuide>;
export const NoteRequest = z.object({
  title: z.string(),
  noteType: NoteType,
  parentId: z.exactOptional(NoteId),
  sortOrder: z.exactOptional(z.number()),
  inTree: z.exactOptional(z.boolean()),
  content: z.exactOptional(z.string()),
  markdown: z.exactOptional(z.string()),
  files: z.exactOptional(z.array(NoteFileWriteItem)),
  announce: z.exactOptional(z.boolean()),
  note: z.exactOptional(z.string()),
  channel: z.exactOptional(z.string()),
  issue: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteRequest>;
export const NoteVersionRequest = z.object({
  id: NoteId,
  content: z.exactOptional(z.string()),
  note: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteVersionRequest>;
export const NoteUpdateRequest = z.object({
  id: NoteId,
  title: z.exactOptional(z.string()),
  parentId: z.exactOptional(z.string()),
  sortOrder: z.exactOptional(z.number()),
  inTree: z.exactOptional(z.boolean()),
  issue: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteUpdateRequest>;
export const NoteListRequest = z.object({
  channel: z.exactOptional(z.string()),
  issue: z.exactOptional(z.string()),
  noteType: z.exactOptional(NoteType),
  parentId: z.exactOptional(NoteId),
}) satisfies Codec<T.NoteListRequest>;
export const NoteReadRequest = z.object({
  id: NoteId,
  version: z.exactOptional(z.number()),
}) satisfies Codec<T.NoteReadRequest>;
export const NoteContent = z.object({
  version: z.number(),
  content: z.string(),
}) satisfies Codec<T.NoteContent>;
export const NoteGetInput = z.object({
  id: NoteId,
}) satisfies Codec<T.NoteGetInput>;
export const NoteDeleteInput = z.object({
  id: NoteId,
}) satisfies Codec<T.NoteDeleteInput>;
export const NoteFollowPayload = z.object({
  id: NoteId,
  after: z.number(),
}) satisfies Codec<T.NoteFollowPayload>;
export const NoteEvent = z.discriminatedUnion("_tag", [z.object({
  _tag: z.literal("Files"),
  seq: z.number(),
  files: z.array(NoteFileMeta),
  deleted: z.array(z.string()),
  origin: z.exactOptional(z.string()),
  frontiers: z.exactOptional(z.string()),
}), z.object({
  _tag: z.literal("Reset"),
})]) satisfies Codec<T.NoteEvent>;
export const SuggestionCreate = z.object({
  path: z.string(),
  baseRev: z.number(),
  baseHash: z.exactOptional(z.string()),
  change: SuggestionChange,
  cursorStart: z.exactOptional(z.string()),
  cursorEnd: z.exactOptional(z.string()),
  startOffset: z.exactOptional(z.number()),
  endOffset: z.exactOptional(z.number()),
}) satisfies Codec<T.SuggestionCreate>;
export const SuggestionEventKind = z.enum(T.SuggestionEventKindValues) satisfies Codec<T.SuggestionEventKind>;
export const SuggestionEvent = z.object({
  _tag: SuggestionEventKind,
  suggestions: z.array(Suggestion),
}) satisfies Codec<T.SuggestionEvent>;
export const NoteSuggestionListInput = z.object({
  id: NoteId,
}) satisfies Codec<T.NoteSuggestionListInput>;
export const NoteSuggestionCreateInput = z.object({
  id: NoteId,
  path: z.string(),
  baseRev: z.number(),
  baseHash: z.exactOptional(z.string()),
  change: SuggestionChange,
  cursorStart: z.exactOptional(z.string()),
  cursorEnd: z.exactOptional(z.string()),
  startOffset: z.exactOptional(z.number()),
  endOffset: z.exactOptional(z.number()),
}) satisfies Codec<T.NoteSuggestionCreateInput>;
export const NoteSuggestionAcceptInput = z.object({
  id: NoteId,
  suggestion: SuggestionId,
}) satisfies Codec<T.NoteSuggestionAcceptInput>;
export const NoteSuggestionFollowPayload = z.object({
  id: NoteId,
}) satisfies Codec<T.NoteSuggestionFollowPayload>;
export const NotePresenceKind = z.enum(T.NotePresenceKindValues) satisfies Codec<T.NotePresenceKind>;
export const CanvasGuidanceKind = z.enum(T.CanvasGuidanceKindValues) satisfies Codec<T.CanvasGuidanceKind>;
export const CanvasGuidance = z.object({
  kind: CanvasGuidanceKind,
  elementIds: z.array(z.string()),
  fitAll: z.exactOptional(z.boolean()),
  zoom: z.exactOptional(z.number()),
  dimOthers: z.exactOptional(z.boolean()),
  clear: z.exactOptional(z.boolean()),
}) satisfies Codec<T.CanvasGuidance>;
export const ViewportRect = z.object({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
  zoom: z.exactOptional(z.number()),
}) satisfies Codec<T.ViewportRect>;
export const NotePresence = z.object({
  id: z.string(),
  name: z.string(),
  color: z.exactOptional(z.string()),
  avatar: z.exactOptional(z.string()),
  kind: NotePresenceKind,
  x: z.exactOptional(z.number()),
  y: z.exactOptional(z.number()),
  w: z.exactOptional(z.number()),
  h: z.exactOptional(z.number()),
  status: z.exactOptional(z.string()),
  nodeId: z.exactOptional(z.string()),
  offset: z.exactOptional(z.number()),
  endOffset: z.exactOptional(z.number()),
  selector: z.exactOptional(z.string()),
  selectedIds: z.exactOptional(z.array(z.string())),
  guidance: z.exactOptional(CanvasGuidance),
  path: z.exactOptional(z.string()),
  viewport: z.exactOptional(ViewportRect),
  sessionId: z.exactOptional(SessionId),
  updatedAt: z.number(),
}) satisfies Codec<T.NotePresence>;
export const NotePresenceUpdateRequest = z.object({
  id: NoteId,
  presence: z.exactOptional(NotePresence),
  peerId: z.exactOptional(z.string()),
}) satisfies Codec<T.NotePresenceUpdateRequest>;
export const NotePresenceFollowRequest = z.object({
  id: NoteId,
}) satisfies Codec<T.NotePresenceFollowRequest>;
export const NotePresenceEvent = z.discriminatedUnion("_tag", [z.object({
  _tag: z.literal("Snapshot"),
  peers: z.array(NotePresence),
}), z.object({
  _tag: z.literal("Upsert"),
  peer: NotePresence,
}), z.object({
  _tag: z.literal("Remove"),
  peerId: z.string(),
})]) satisfies Codec<T.NotePresenceEvent>;
export const NoteHistoryEntry = z.object({
  frontiers: z.string(),
  author: z.string(),
  agent: z.exactOptional(z.string()),
  sessionId: z.exactOptional(SessionId),
  turn: z.exactOptional(z.number()),
  origin: z.string(),
  summary: z.exactOptional(z.string()),
  at: z.number(),
}) satisfies Codec<T.NoteHistoryEntry>;
export const NoteHistoryListRequest = z.object({
  id: NoteId,
  limit: z.exactOptional(z.number()),
}) satisfies Codec<T.NoteHistoryListRequest>;
export const NoteHistoryPreviewRequest = z.object({
  id: NoteId,
  frontiers: z.string(),
}) satisfies Codec<T.NoteHistoryPreviewRequest>;
export const NoteHistoryPreviewResult = z.object({
  noteId: NoteId,
  noteType: NoteType,
  frontiers: z.string(),
  entry: z.exactOptional(NoteHistoryEntry),
  files: z.array(NoteFileContent),
}) satisfies Codec<T.NoteHistoryPreviewResult>;
export const NoteHistoryRestoreRequest = z.object({
  id: NoteId,
  frontiers: z.string(),
  note: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteHistoryRestoreRequest>;
export const NoteHistoryForkRequest = z.object({
  id: NoteId,
  frontiers: z.string(),
  title: z.exactOptional(z.string()),
  channel: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteHistoryForkRequest>;
export const NoteHistoryUndoOriginRequest = z.object({
  id: NoteId,
  origin: z.string(),
}) satisfies Codec<T.NoteHistoryUndoOriginRequest>;
export const NoteHistoryCompactRequest = z.object({
  id: NoteId,
}) satisfies Codec<T.NoteHistoryCompactRequest>;
export const NoteCollabExportRequest = z.object({
  id: NoteId,
  versionVector: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteCollabExportRequest>;
export const NoteCollabExportResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  versionVector: z.string(),
  frontiers: z.string(),
  snapshot: z.boolean(),
  update: z.string(),
}) satisfies Codec<T.NoteCollabExportResult>;
export const NoteCollabImportRequest = z.object({
  id: NoteId,
  update: z.string(),
  clientVersionVector: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteCollabImportRequest>;
export const NoteCollabImportResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  versionVector: z.string(),
  frontiers: z.string(),
  files: z.array(NoteFileMeta),
  deleted: z.array(z.string()),
  serverUpdate: z.exactOptional(z.string()),
  serverSnapshot: z.exactOptional(z.boolean()),
}) satisfies Codec<T.NoteCollabImportResult>;
export const EntityKind = z.enum(T.EntityKindValues) satisfies Codec<T.EntityKind>;
export const RelationKind = z.enum(T.RelationKindValues) satisfies Codec<T.RelationKind>;
export const LinkOrigin = z.enum(T.LinkOriginValues) satisfies Codec<T.LinkOrigin>;
export const EntityRef = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("channel"),
  id: z.string(),
}), z.object({
  kind: z.literal("message"),
  id: MessageId,
}), z.object({
  kind: z.literal("issue"),
  id: IssueId,
}), z.object({
  kind: z.literal("project"),
  id: z.string(),
}), z.object({
  kind: z.literal("note"),
  id: NoteId,
}), z.object({
  kind: z.literal("session"),
  id: SessionId,
}), z.object({
  kind: z.literal("pull"),
  id: z.string(),
})]) satisfies Codec<T.EntityRef>;
export const NoteLinkRef = z.object({
  kind: EntityKind,
  id: z.string(),
  relation: RelationKind,
  title: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteLinkRef>;
export const WikiSegment = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("text"),
  text: z.string(),
}), z.object({
  kind: z.literal("wiki"),
  raw: z.string(),
  target: z.string(),
  alias: z.exactOptional(z.string()),
  embed: z.boolean(),
  link: z.exactOptional(NoteLinkRef),
})]) satisfies Codec<T.WikiSegment>;
export const NoteTreeMoveRequest = z.object({
  id: NoteId,
  parentId: z.exactOptional(NoteId),
  sortOrder: z.number(),
}) satisfies Codec<T.NoteTreeMoveRequest>;
export const EntityLink = z.object({
  id: z.string(),
  sourceKind: EntityKind,
  sourceId: z.string(),
  kind: RelationKind,
  targetKind: EntityKind,
  targetId: z.string(),
  origin: LinkOrigin,
  reason: z.exactOptional(z.string()),
  createdBy: z.string(),
  title: z.exactOptional(z.string()),
  noteType: z.exactOptional(NoteType),
  createdAt: z.number(),
}) satisfies Codec<T.EntityLink>;
export const EntityLinkListRequest = z.object({
  entityKind: EntityKind,
  entityId: z.string(),
  kind: z.exactOptional(RelationKind),
  origin: z.exactOptional(LinkOrigin),
}) satisfies Codec<T.EntityLinkListRequest>;
export const EntityLinkListResult = z.object({
  outgoing: z.array(EntityLink),
  backlinks: z.array(EntityLink),
}) satisfies Codec<T.EntityLinkListResult>;
export const EntityLinkUpsertRequest = z.object({
  source: EntityRef,
  kind: RelationKind,
  target: EntityRef,
  origin: z.exactOptional(LinkOrigin),
  reason: z.exactOptional(z.string()),
}) satisfies Codec<T.EntityLinkUpsertRequest>;
export const EntityLinkDeleteRequest = z.object({
  source: EntityRef,
  kind: RelationKind,
  target: EntityRef,
}) satisfies Codec<T.EntityLinkDeleteRequest>;
export const MediaAnnotationSummary = z.object({
  total: z.number(),
  open: z.number(),
  resolved: z.number(),
  p0: z.number(),
  p1: z.number(),
  p2: z.number(),
  ux: z.number(),
  linkedRows: z.number(),
  linkedIssues: z.number(),
}) satisfies Codec<T.MediaAnnotationSummary>;
export const BaseAnnotationRef = z.object({
  noteId: NoteId,
  blockId: z.string(),
  annotationId: z.string(),
  number: z.exactOptional(z.number()),
}) satisfies Codec<T.BaseAnnotationRef>;
export const ReviewSyncDirection = z.enum(T.ReviewSyncDirectionValues) satisfies Codec<T.ReviewSyncDirection>;
export const NoteAnnotationUpsertRequest = z.object({
  id: NoteId,
  blockId: z.exactOptional(z.string()),
  annotation: MediaAnnotation,
  baseNoteId: z.exactOptional(NoteId),
  baseSheetId: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteAnnotationUpsertRequest>;
export const NoteAnnotationDeleteRequest = z.object({
  id: NoteId,
  blockId: z.exactOptional(z.string()),
  annotationId: z.string(),
  baseNoteId: z.exactOptional(NoteId),
  baseSheetId: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteAnnotationDeleteRequest>;
export const NoteAnnotationMutationResult = z.object({
  noteId: NoteId,
  blockId: z.exactOptional(z.string()),
  annotations: z.array(MediaAnnotation),
  summary: MediaAnnotationSummary,
  syncedBaseNoteId: z.exactOptional(NoteId),
  syncedBaseRowId: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteAnnotationMutationResult>;
export const NoteReviewSyncRequest = z.object({
  id: NoteId,
  baseNoteId: z.exactOptional(NoteId),
  sheetId: z.exactOptional(z.string()),
  spawnIssueRepo: z.exactOptional(z.string()),
  direction: z.exactOptional(ReviewSyncDirection),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteReviewSyncRequest>;
export const BaseAgentColumnConfig = z.object({
  agentId: z.exactOptional(z.string()),
  promptTemplate: z.string(),
  targetColumnId: z.exactOptional(z.string()),
  spawnIssueRepo: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseAgentColumnConfig>;
export const BaseCellValue = z.discriminatedUnion("_tag", [z.object({
  _tag: z.literal("text"),
  value: z.string(),
}), z.object({
  _tag: z.literal("number"),
  value: z.number(),
}), z.object({
  _tag: z.literal("bool"),
  value: z.boolean(),
}), z.object({
  _tag: z.literal("strings"),
  items: z.array(z.string()),
}), z.object({
  _tag: z.literal("progress"),
  current: z.number(),
  total: z.exactOptional(z.number()),
}), z.object({
  _tag: z.literal("dateRange"),
  start: z.string(),
  end: z.exactOptional(z.string()),
}), z.object({
  _tag: z.literal("issueRef"),
  issueId: IssueId,
}), z.object({
  _tag: z.literal("noteRef"),
  noteId: NoteId,
}), z.object({
  _tag: z.literal("agentRef"),
  agentId: z.string(),
}), z.object({
  _tag: z.literal("agentRun"),
  status: z.string(),
  summary: z.exactOptional(z.string()),
  sessionId: z.exactOptional(SessionId),
  spawnedIssueId: z.exactOptional(IssueId),
  updatedAt: z.number(),
}), z.object({
  _tag: z.literal("compare"),
  shots: z.array(ComparePair),
})]) satisfies Codec<T.BaseCellValue>;
export const BaseColumnConstraints = z.object({
  required: z.exactOptional(z.boolean()),
  unique: z.exactOptional(z.boolean()),
  strictOptions: z.exactOptional(z.boolean()),
  allowCreateOption: z.exactOptional(z.boolean()),
  maxSelected: z.exactOptional(z.number()),
  min: z.exactOptional(z.number()),
  max: z.exactOptional(z.number()),
  precision: z.exactOptional(z.number()),
  minLen: z.exactOptional(z.number()),
  maxLen: z.exactOptional(z.number()),
  pattern: z.exactOptional(z.string()),
  includeTime: z.exactOptional(z.boolean()),
  isRange: z.exactOptional(z.boolean()),
  minDate: z.exactOptional(z.string()),
  maxDate: z.exactOptional(z.string()),
  allowedRepo: z.exactOptional(z.string()),
  allowedNoteTypes: z.exactOptional(z.array(NoteType)),
  ratingMax: z.exactOptional(z.number()),
}) satisfies Codec<T.BaseColumnConstraints>;
export const BaseColumnKind = z.enum(T.BaseColumnKindValues) satisfies Codec<T.BaseColumnKind>;
export const BaseSelectOption = z.object({
  value: z.string(),
  label: z.exactOptional(z.string()),
  color: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseSelectOption>;
export const BaseColumn = z.object({
  id: z.string(),
  name: z.string(),
  kind: BaseColumnKind,
  options: z.exactOptional(z.array(BaseSelectOption)),
  agentConfig: z.exactOptional(BaseAgentColumnConfig),
  formula: z.exactOptional(z.string()),
  width: z.exactOptional(z.number()),
  isPrimary: z.exactOptional(z.boolean()),
  description: z.exactOptional(z.string()),
  defaultValue: z.exactOptional(BaseCellValue),
  constraints: z.exactOptional(BaseColumnConstraints),
  frozen: z.exactOptional(z.boolean()),
}) satisfies Codec<T.BaseColumn>;
export const BaseDecoration = z.object({
  coverAsset: z.exactOptional(z.string()),
  coverFocalY: z.exactOptional(z.number()),
  icon: z.exactOptional(z.string()),
  accent: z.exactOptional(z.string()),
  subtitle: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseDecoration>;
export const BaseGroupSnapshot = z.object({
  key: z.string(),
  label: z.string(),
  rowIds: z.array(z.string()),
  count: z.number(),
  cell: z.exactOptional(BaseCellValue),
  uncategorized: z.exactOptional(z.boolean()),
}) satisfies Codec<T.BaseGroupSnapshot>;
export const BaseRow = z.object({
  id: z.string(),
  cells: z.record(z.string(), BaseCellValue),
  noteId: NoteId,
  annotationRef: z.exactOptional(BaseAnnotationRef),
  createdAt: z.number(),
  updatedAt: z.number(),
}) satisfies Codec<T.BaseRow>;
export const BaseSheetMeta = z.object({
  id: z.string(),
  name: z.string(),
  rowCount: z.number(),
}) satisfies Codec<T.BaseSheetMeta>;
export const BaseSummaryOp = z.enum(T.BaseSummaryOpValues) satisfies Codec<T.BaseSummaryOp>;
export const BaseSummaryResult = z.object({
  columnId: z.string(),
  op: BaseSummaryOp,
  value: z.string(),
}) satisfies Codec<T.BaseSummaryResult>;
export const BaseTimelineBar = z.object({
  rowId: z.string(),
  startMs: z.number(),
  endMs: z.number(),
  leftPct: z.number(),
  widthPct: z.number(),
}) satisfies Codec<T.BaseTimelineBar>;
export const BaseTimelineTick = z.object({
  key: z.string(),
  label: z.string(),
  leftPct: z.number(),
}) satisfies Codec<T.BaseTimelineTick>;
export const BaseTimelineSpan = z.object({
  dateColumnId: z.exactOptional(z.string()),
  minMs: z.number(),
  maxMs: z.number(),
  ticks: z.array(BaseTimelineTick),
  bars: z.array(BaseTimelineBar),
}) satisfies Codec<T.BaseTimelineSpan>;
export const BaseTimeline = z.object({
  week: BaseTimelineSpan,
  month: BaseTimelineSpan,
}) satisfies Codec<T.BaseTimeline>;
export const BaseFilterConjunction = z.enum(T.BaseFilterConjunctionValues) satisfies Codec<T.BaseFilterConjunction>;
export const BaseFilterOp = z.enum(T.BaseFilterOpValues) satisfies Codec<T.BaseFilterOp>;
export const BaseFilterRule = z.object({
  columnId: z.string(),
  op: BaseFilterOp,
  value: z.exactOptional(z.string()),
  values: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.BaseFilterRule>;
export const BaseFilterGroup: Codec<T.BaseFilterGroup> = z.lazy((): Codec<T.BaseFilterGroup> => z.object({
  conjunction: BaseFilterConjunction,
  rules: z.array(BaseFilterRule),
  groups: z.exactOptional(z.array(BaseFilterGroup)),
}));
export const BaseGalleryAspectRatio = z.enum(T.BaseGalleryAspectRatioValues) satisfies Codec<T.BaseGalleryAspectRatio>;
export const BaseGalleryCardSize = z.enum(T.BaseGalleryCardSizeValues) satisfies Codec<T.BaseGalleryCardSize>;
export const BaseGalleryFit = z.enum(T.BaseGalleryFitValues) satisfies Codec<T.BaseGalleryFit>;
export const BaseGalleryConfig = z.object({
  coverColumnId: z.exactOptional(z.string()),
  aspectRatio: z.exactOptional(BaseGalleryAspectRatio),
  fit: z.exactOptional(BaseGalleryFit),
  cardSize: z.exactOptional(BaseGalleryCardSize),
  visibleColumns: z.exactOptional(z.array(z.string())),
  showSubtitle: z.exactOptional(z.boolean()),
}) satisfies Codec<T.BaseGalleryConfig>;
export const BaseRowDensity = z.enum(T.BaseRowDensityValues) satisfies Codec<T.BaseRowDensity>;
export const BaseSortRule = z.object({
  columnId: z.string(),
  desc: z.boolean(),
}) satisfies Codec<T.BaseSortRule>;
export const BaseSummaryConfig = z.object({
  columnId: z.string(),
  op: BaseSummaryOp,
}) satisfies Codec<T.BaseSummaryConfig>;
export const BaseViewKind = z.enum(T.BaseViewKindValues) satisfies Codec<T.BaseViewKind>;
export const BaseViewConfig = z.object({
  id: z.string(),
  name: z.string(),
  kind: BaseViewKind,
  groupBy: z.exactOptional(z.string()),
  hiddenColumns: z.exactOptional(z.array(z.string())),
  columnOrder: z.exactOptional(z.array(z.string())),
  hideEmptyGroups: z.exactOptional(z.boolean()),
  filters: z.exactOptional(z.array(BaseFilterRule)),
  filterGroup: z.exactOptional(BaseFilterGroup),
  sorts: z.exactOptional(z.array(BaseSortRule)),
  summaries: z.exactOptional(z.array(BaseSummaryConfig)),
  gallery: z.exactOptional(BaseGalleryConfig),
  decoration: z.exactOptional(BaseDecoration),
  rowDensity: z.exactOptional(BaseRowDensity),
  showEmptyFields: z.exactOptional(z.boolean()),
}) satisfies Codec<T.BaseViewConfig>;
export const BaseViewSnapshot = z.object({
  noteId: NoteId,
  sheets: z.array(BaseSheetMeta),
  activeSheetId: z.string(),
  activeViewId: z.string(),
  activeViewKind: BaseViewKind,
  activeView: BaseViewConfig,
  views: z.array(BaseViewConfig),
  decoration: z.exactOptional(BaseDecoration),
  columns: z.array(BaseColumn),
  primaryColumnId: z.exactOptional(z.string()),
  rows: z.array(BaseRow),
  groupColumnId: z.exactOptional(z.string()),
  groups: z.array(BaseGroupSnapshot),
  summaries: z.array(BaseSummaryResult),
  totalRows: z.number(),
  timeline: z.exactOptional(BaseTimeline),
}) satisfies Codec<T.BaseViewSnapshot>;
export const NoteReviewSyncResult = z.object({
  docNoteId: NoteId,
  baseNoteId: NoteId,
  sheetId: z.string(),
  createdBase: z.boolean(),
  linkedCount: z.number(),
  updatedAnnotations: z.number(),
  updatedRows: z.number(),
  summary: MediaAnnotationSummary,
  baseSnapshot: BaseViewSnapshot,
}) satisfies Codec<T.NoteReviewSyncResult>;
export const CalloutTone = z.enum(T.CalloutToneValues) satisfies Codec<T.CalloutTone>;
export const KpiTone = z.enum(T.KpiToneValues) satisfies Codec<T.KpiTone>;
export const ChartKind = z.enum(T.ChartKindValues) satisfies Codec<T.ChartKind>;
export const ColumnAlign = z.enum(T.ColumnAlignValues) satisfies Codec<T.ColumnAlign>;
export const MediaKind = z.enum(T.MediaKindValues) satisfies Codec<T.MediaKind>;
export const DocKpiItem = z.object({
  label: z.string(),
  value: z.string(),
  delta: z.exactOptional(z.string()),
  tone: z.exactOptional(KpiTone),
}) satisfies Codec<T.DocKpiItem>;
export const DocChartSeries = z.object({
  name: z.string(),
  data: z.array(z.number()),
}) satisfies Codec<T.DocChartSeries>;
export const SvgArtifactStep = z.object({
  step: z.number(),
  title: z.string(),
  summary: z.exactOptional(z.string()),
  focusNodes: z.exactOptional(z.array(z.string())),
}) satisfies Codec<T.SvgArtifactStep>;
export const SvgNodeAnnotation = z.object({
  nodeId: z.string(),
  title: z.string(),
  detail: z.string(),
  badge: z.exactOptional(z.string()),
  link: z.exactOptional(z.string()),
  statePatchJson: z.exactOptional(z.string()),
}) satisfies Codec<T.SvgNodeAnnotation>;
export const EmbedKind = z.enum(T.EmbedKindValues) satisfies Codec<T.EmbedKind>;
export const EmbedDisplayMode = z.enum(T.EmbedDisplayModeValues) satisfies Codec<T.EmbedDisplayMode>;
export const EmbedMeta = z.object({
  provider: EmbedKind,
  canonicalUrl: z.string(),
  embedUrl: z.exactOptional(z.string()),
  title: z.exactOptional(z.string()),
  description: z.exactOptional(z.string()),
  authorName: z.exactOptional(z.string()),
  authorHandle: z.exactOptional(z.string()),
  avatarUrl: z.exactOptional(z.string()),
  siteName: z.exactOptional(z.string()),
  thumbnailUrl: z.exactOptional(z.string()),
  faviconUrl: z.exactOptional(z.string()),
  publishedAt: z.exactOptional(z.string()),
  durationSecs: z.exactOptional(z.number()),
  startSecs: z.exactOptional(z.number()),
  pageNum: z.exactOptional(z.number()),
  bvid: z.exactOptional(z.string()),
  statsLabel: z.exactOptional(z.string()),
}) satisfies Codec<T.EmbedMeta>;
export const NoteEmbedUnfurlRequest = z.object({
  url: z.string(),
}) satisfies Codec<T.NoteEmbedUnfurlRequest>;
export const BlockKind = z.discriminatedUnion("type", [z.object({
  type: z.literal("prose"),
  text: z.string(),
}), z.object({
  type: z.literal("heading"),
  level: z.number(),
  text: z.string(),
}), z.object({
  type: z.literal("bulleted"),
  text: z.string(),
}), z.object({
  type: z.literal("numbered"),
  text: z.string(),
}), z.object({
  type: z.literal("todo"),
  checked: z.boolean(),
  text: z.string(),
}), z.object({
  type: z.literal("callout"),
  tone: CalloutTone,
  title: z.exactOptional(z.string()),
  text: z.string(),
}), z.object({
  type: z.literal("code"),
  language: z.exactOptional(z.string()),
  code: z.string(),
}), z.object({
  type: z.literal("kpi"),
  items: z.array(DocKpiItem),
}), z.object({
  type: z.literal("chart"),
  title: z.exactOptional(z.string()),
  kind: ChartKind,
  labels: z.array(z.string()),
  series: z.array(DocChartSeries),
}), z.object({
  type: z.literal("diagram"),
  title: z.exactOptional(z.string()),
  source: z.string(),
}), z.object({
  type: z.literal("compare"),
  title: z.exactOptional(z.string()),
  beforeLabel: z.string(),
  afterLabel: z.string(),
  beforeAsset: z.string(),
  afterAsset: z.string(),
  annotations: z.exactOptional(z.array(MediaAnnotation)),
}), z.object({
  type: z.literal("media"),
  mediaKind: MediaKind,
  src: z.string(),
  caption: z.exactOptional(z.string()),
  annotations: z.exactOptional(z.array(MediaAnnotation)),
}), z.object({
  type: z.literal("preview"),
  entry: z.string(),
  height: z.exactOptional(z.number()),
  title: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("baseEmbed"),
  noteId: NoteId,
  sheetId: z.exactOptional(z.string()),
  viewId: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("issueCard"),
  issueId: IssueId,
}), z.object({
  type: z.literal("issueList"),
  repo: z.exactOptional(z.string()),
  status: z.exactOptional(IssueStatus),
  tag: z.exactOptional(z.string()),
  limit: z.exactOptional(z.number()),
}), z.object({
  type: z.literal("columns"),
}), z.object({
  type: z.literal("column"),
  widthRatio: z.exactOptional(z.number()),
}), z.object({
  type: z.literal("pageBreak"),
  title: z.exactOptional(z.string()),
  speakerNotes: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("divider"),
}), z.object({
  type: z.literal("quote"),
  text: z.string(),
  attribution: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("toggle"),
  title: z.string(),
}), z.object({
  type: z.literal("table"),
  headers: z.array(z.string()),
  rows: z.array(z.array(z.string())),
  alignments: z.exactOptional(z.array(ColumnAlign)),
  columnWidths: z.exactOptional(z.array(z.number())),
  rowHeights: z.exactOptional(z.array(z.number())),
}), z.object({
  type: z.literal("bookmark"),
  url: z.string(),
  title: z.exactOptional(z.string()),
  description: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("toc"),
  maxLevel: z.exactOptional(z.number()),
}), z.object({
  type: z.literal("math"),
  expression: z.string(),
  display: z.exactOptional(z.boolean()),
}), z.object({
  type: z.literal("svgArtifact"),
  title: z.exactOptional(z.string()),
  svgMarkup: z.string(),
  steps: z.exactOptional(z.array(SvgArtifactStep)),
  annotations: z.exactOptional(z.array(SvgNodeAnnotation)),
  widgetSpec: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("embed"),
  url: z.string(),
  mode: z.exactOptional(EmbedDisplayMode),
  meta: z.exactOptional(EmbedMeta),
  caption: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("motionScene"),
  title: z.exactOptional(z.string()),
  source: z.string(),
  durationSecs: z.exactOptional(z.number()),
  posterTimeSecs: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
  autoplay: z.exactOptional(z.boolean()),
  loopPlayback: z.exactOptional(z.boolean()),
}), z.object({
  type: z.literal("widget"),
  widgetId: z.string(),
  title: z.exactOptional(z.string()),
  source: z.exactOptional(z.string()),
  props: z.exactOptional(z.record(z.string(), z.unknown())),
  stateKey: z.exactOptional(z.string()),
  height: z.exactOptional(z.number()),
})]) satisfies Codec<T.BlockKind>;
export const DocBlock: Codec<T.DocBlock> = z.lazy((): Codec<T.DocBlock> => z.intersection(z.object({
  id: z.string(),
  collapsed: z.exactOptional(z.boolean()),
  children: z.exactOptional(z.array(DocBlock)),
}), z.discriminatedUnion("type", [z.object({
  type: z.literal("prose"),
  text: z.string(),
}), z.object({
  type: z.literal("heading"),
  level: z.number(),
  text: z.string(),
}), z.object({
  type: z.literal("bulleted"),
  text: z.string(),
}), z.object({
  type: z.literal("numbered"),
  text: z.string(),
}), z.object({
  type: z.literal("todo"),
  checked: z.boolean(),
  text: z.string(),
}), z.object({
  type: z.literal("callout"),
  tone: CalloutTone,
  title: z.exactOptional(z.string()),
  text: z.string(),
}), z.object({
  type: z.literal("code"),
  language: z.exactOptional(z.string()),
  code: z.string(),
}), z.object({
  type: z.literal("kpi"),
  items: z.array(DocKpiItem),
}), z.object({
  type: z.literal("chart"),
  title: z.exactOptional(z.string()),
  kind: ChartKind,
  labels: z.array(z.string()),
  series: z.array(DocChartSeries),
}), z.object({
  type: z.literal("diagram"),
  title: z.exactOptional(z.string()),
  source: z.string(),
}), z.object({
  type: z.literal("compare"),
  title: z.exactOptional(z.string()),
  beforeLabel: z.string(),
  afterLabel: z.string(),
  beforeAsset: z.string(),
  afterAsset: z.string(),
  annotations: z.exactOptional(z.array(MediaAnnotation)),
}), z.object({
  type: z.literal("media"),
  mediaKind: MediaKind,
  src: z.string(),
  caption: z.exactOptional(z.string()),
  annotations: z.exactOptional(z.array(MediaAnnotation)),
}), z.object({
  type: z.literal("preview"),
  entry: z.string(),
  height: z.exactOptional(z.number()),
  title: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("baseEmbed"),
  noteId: NoteId,
  sheetId: z.exactOptional(z.string()),
  viewId: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("issueCard"),
  issueId: IssueId,
}), z.object({
  type: z.literal("issueList"),
  repo: z.exactOptional(z.string()),
  status: z.exactOptional(IssueStatus),
  tag: z.exactOptional(z.string()),
  limit: z.exactOptional(z.number()),
}), z.object({
  type: z.literal("columns"),
}), z.object({
  type: z.literal("column"),
  widthRatio: z.exactOptional(z.number()),
}), z.object({
  type: z.literal("pageBreak"),
  title: z.exactOptional(z.string()),
  speakerNotes: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("divider"),
}), z.object({
  type: z.literal("quote"),
  text: z.string(),
  attribution: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("toggle"),
  title: z.string(),
}), z.object({
  type: z.literal("table"),
  headers: z.array(z.string()),
  rows: z.array(z.array(z.string())),
  alignments: z.exactOptional(z.array(ColumnAlign)),
  columnWidths: z.exactOptional(z.array(z.number())),
  rowHeights: z.exactOptional(z.array(z.number())),
}), z.object({
  type: z.literal("bookmark"),
  url: z.string(),
  title: z.exactOptional(z.string()),
  description: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("toc"),
  maxLevel: z.exactOptional(z.number()),
}), z.object({
  type: z.literal("math"),
  expression: z.string(),
  display: z.exactOptional(z.boolean()),
}), z.object({
  type: z.literal("svgArtifact"),
  title: z.exactOptional(z.string()),
  svgMarkup: z.string(),
  steps: z.exactOptional(z.array(SvgArtifactStep)),
  annotations: z.exactOptional(z.array(SvgNodeAnnotation)),
  widgetSpec: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("embed"),
  url: z.string(),
  mode: z.exactOptional(EmbedDisplayMode),
  meta: z.exactOptional(EmbedMeta),
  caption: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("motionScene"),
  title: z.exactOptional(z.string()),
  source: z.string(),
  durationSecs: z.exactOptional(z.number()),
  posterTimeSecs: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
  autoplay: z.exactOptional(z.boolean()),
  loopPlayback: z.exactOptional(z.boolean()),
}), z.object({
  type: z.literal("widget"),
  widgetId: z.string(),
  title: z.exactOptional(z.string()),
  source: z.exactOptional(z.string()),
  props: z.exactOptional(z.record(z.string(), z.unknown())),
  stateKey: z.exactOptional(z.string()),
  height: z.exactOptional(z.number()),
})])));
export const DocView = z.object({
  noteId: NoteId,
  title: z.string(),
  blocks: z.array(DocBlock),
  slideCount: z.number(),
  wordCount: z.number(),
  extractedLinks: z.array(NoteLinkRef),
  annotationSummary: z.exactOptional(MediaAnnotationSummary),
  titleEchoBlockId: z.exactOptional(z.string()),
}) satisfies Codec<T.DocView>;
export const DocMutationOp = z.discriminatedUnion("op", [z.object({
  op: z.literal("insertBlock"),
  block: DocBlock,
  parentId: z.exactOptional(z.string()),
  afterBlockId: z.exactOptional(z.string()),
}), z.object({
  op: z.literal("updateBlock"),
  block: DocBlock,
}), z.object({
  op: z.literal("moveBlock"),
  blockId: z.string(),
  parentId: z.exactOptional(z.string()),
  afterBlockId: z.exactOptional(z.string()),
}), z.object({
  op: z.literal("deleteBlock"),
  blockId: z.string(),
}), z.object({
  op: z.literal("textDiff"),
  blockId: z.string(),
  offset: z.number(),
  deleteCount: z.number(),
  insert: z.string(),
})]) satisfies Codec<T.DocMutationOp>;
export const NoteDocViewRequest = z.object({
  id: NoteId,
}) satisfies Codec<T.NoteDocViewRequest>;
export const NoteDocAppendBlockRequest = z.object({
  id: NoteId,
  block: DocBlock,
  afterBlockId: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteDocAppendBlockRequest>;
export const NoteDocApplyOpsRequest = z.object({
  id: NoteId,
  ops: z.array(DocMutationOp),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteDocApplyOpsRequest>;
export const CanvasFramePlacement = z.enum(T.CanvasFramePlacementValues) satisfies Codec<T.CanvasFramePlacement>;
export const CanvasFlowDirection = z.enum(T.CanvasFlowDirectionValues) satisfies Codec<T.CanvasFlowDirection>;
export const CanvasStickyCategory = z.enum(T.CanvasStickyCategoryValues) satisfies Codec<T.CanvasStickyCategory>;
export const WhiteboardMeetingTemplateId = z.enum(T.WhiteboardMeetingTemplateIdValues) satisfies Codec<T.WhiteboardMeetingTemplateId>;
export const WhiteboardTemplateMode = z.enum(T.WhiteboardTemplateModeValues) satisfies Codec<T.WhiteboardTemplateMode>;
export const CanvasRect = z.object({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
}) satisfies Codec<T.CanvasRect>;
export const CanvasAgentPresence = z.object({
  id: z.exactOptional(z.string()),
  name: z.exactOptional(z.string()),
  avatar: z.exactOptional(z.string()),
  color: z.exactOptional(z.string()),
  status: z.exactOptional(z.string()),
}) satisfies Codec<T.CanvasAgentPresence>;
export const NoteCanvasAllocateFrameRequest = z.object({
  id: NoteId,
  title: z.string(),
  frameId: z.exactOptional(z.string()),
  width: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
  fill: z.exactOptional(z.string()),
  placement: z.exactOptional(CanvasFramePlacement),
  nearElementId: z.exactOptional(z.string()),
  agent: z.exactOptional(CanvasAgentPresence),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteCanvasAllocateFrameRequest>;
export const NoteCanvasFrameResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  frameId: z.string(),
  title: z.string(),
  bounds: CanvasRect,
}) satisfies Codec<T.NoteCanvasFrameResult>;
export const CanvasFlowNodeInput = z.object({
  id: z.string(),
  title: z.string(),
  body: z.exactOptional(z.string()),
  badge: z.exactOptional(z.string()),
  shape: z.exactOptional(z.string()),
  fill: z.exactOptional(z.string()),
  w: z.exactOptional(z.number()),
  h: z.exactOptional(z.number()),
}) satisfies Codec<T.CanvasFlowNodeInput>;
export const CanvasFlowEdgeInput = z.object({
  id: z.exactOptional(z.string()),
  from: z.string(),
  to: z.string(),
  label: z.exactOptional(z.string()),
  style: z.exactOptional(z.string()),
  curve: z.exactOptional(z.string()),
}) satisfies Codec<T.CanvasFlowEdgeInput>;
export const NoteCanvasDrawFlowchartRequest = z.object({
  id: NoteId,
  frameId: z.exactOptional(z.string()),
  frameTitle: z.exactOptional(z.string()),
  frameFill: z.exactOptional(z.string()),
  direction: z.exactOptional(CanvasFlowDirection),
  nodes: z.array(CanvasFlowNodeInput),
  edges: z.array(CanvasFlowEdgeInput),
  agent: z.exactOptional(CanvasAgentPresence),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteCanvasDrawFlowchartRequest>;
export const NoteCanvasAddStickyRequest = z.object({
  id: NoteId,
  category: CanvasStickyCategory,
  title: z.string(),
  body: z.exactOptional(z.string()),
  stickyId: z.exactOptional(z.string()),
  frameId: z.exactOptional(z.string()),
  nearElementId: z.exactOptional(z.string()),
  x: z.exactOptional(z.number()),
  y: z.exactOptional(z.number()),
  w: z.exactOptional(z.number()),
  h: z.exactOptional(z.number()),
  agent: z.exactOptional(CanvasAgentPresence),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteCanvasAddStickyRequest>;
export const NoteCanvasPinImageRequest = z.object({
  id: NoteId,
  uri: z.string(),
  attachmentId: z.exactOptional(z.string()),
  alt: z.exactOptional(z.string()),
  elementId: z.exactOptional(z.string()),
  frameId: z.exactOptional(z.string()),
  nearElementId: z.exactOptional(z.string()),
  x: z.exactOptional(z.number()),
  y: z.exactOptional(z.number()),
  w: z.exactOptional(z.number()),
  h: z.exactOptional(z.number()),
  agent: z.exactOptional(CanvasAgentPresence),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteCanvasPinImageRequest>;
export const NoteCanvasMutationResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  frameId: z.exactOptional(z.string()),
  createdIds: z.array(z.string()),
  bounds: CanvasRect,
}) satisfies Codec<T.NoteCanvasMutationResult>;
export const NoteCanvasMeetingWrapUpRequest = z.object({
  id: NoteId,
  docTitle: z.exactOptional(z.string()),
  createIssues: z.exactOptional(z.boolean()),
  repo: z.exactOptional(z.string()),
  channel: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteCanvasMeetingWrapUpRequest>;
export const NoteCanvasWrapUpIssue = z.object({
  id: IssueId,
  number: z.number(),
  title: z.string(),
}) satisfies Codec<T.NoteCanvasWrapUpIssue>;
export const NoteCanvasMeetingWrapUpResult = z.object({
  docId: NoteId,
  docTitle: z.string(),
  createdIssues: z.array(NoteCanvasWrapUpIssue),
}) satisfies Codec<T.NoteCanvasMeetingWrapUpResult>;
export const NoteCanvasApplyTemplateRequest = z.object({
  id: NoteId,
  template: WhiteboardMeetingTemplateId,
  mode: z.exactOptional(WhiteboardTemplateMode),
  agent: z.exactOptional(CanvasAgentPresence),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteCanvasApplyTemplateRequest>;
export const NoteCanvasApplyTemplateResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  template: WhiteboardMeetingTemplateId,
  mode: WhiteboardTemplateMode,
  frameIds: z.array(z.string()),
  createdIds: z.array(z.string()),
  movedIds: z.array(z.string()),
  bounds: CanvasRect,
}) satisfies Codec<T.NoteCanvasApplyTemplateResult>;
export const CanvasPatchOpKind = z.enum(T.CanvasPatchOpKindValues) satisfies Codec<T.CanvasPatchOpKind>;
export const CanvasPatchEntry = z.object({
  op: CanvasPatchOpKind,
  elementId: z.exactOptional(z.string()),
  valueJson: z.exactOptional(z.string()),
}) satisfies Codec<T.CanvasPatchEntry>;
export const NoteCanvasPatchRequest = z.object({
  id: NoteId,
  ops: z.array(CanvasPatchEntry),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<T.NoteCanvasPatchRequest>;
export const BaseSheet = z.object({
  id: z.string(),
  name: z.string(),
  columns: z.array(BaseColumn),
  rows: z.array(BaseRow),
  views: z.array(BaseViewConfig),
  decoration: z.exactOptional(BaseDecoration),
}) satisfies Codec<T.BaseSheet>;
export const BaseDateBounds = z.object({
  isRange: z.boolean(),
  start: z.exactOptional(z.string()),
  end: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseDateBounds>;
export const BaseRatingRange = z.object({
  min: z.number(),
  max: z.number(),
}) satisfies Codec<T.BaseRatingRange>;
export const BaseViewRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  viewId: z.exactOptional(z.string()),
  query: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseViewRequest>;
export const BaseUpsertRowRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  rowId: z.exactOptional(z.string()),
  cells: z.record(z.string(), BaseCellValue),
  clearCells: z.exactOptional(z.array(z.string())),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseUpsertRowRequest>;
export const BaseTemplateKind = z.enum(T.BaseTemplateKindValues) satisfies Codec<T.BaseTemplateKind>;
export const BaseMutateOp = z.enum(T.BaseMutateOpValues) satisfies Codec<T.BaseMutateOp>;
export const BaseCreateRequest = z.object({
  title: z.string(),
  template: z.exactOptional(BaseTemplateKind),
  decoration: z.exactOptional(BaseDecoration),
  sheets: z.exactOptional(z.array(BaseSheet)),
  parentId: z.exactOptional(NoteId),
  inTree: z.exactOptional(z.boolean()),
  channel: z.exactOptional(z.string()),
  issue: z.exactOptional(z.string()),
  announce: z.exactOptional(z.boolean()),
}) satisfies Codec<T.BaseCreateRequest>;
export const BaseCreateResult = z.object({
  note: Note,
  snapshot: BaseViewSnapshot,
}) satisfies Codec<T.BaseCreateResult>;
export const BaseColumnMutateRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  op: BaseMutateOp,
  column: z.exactOptional(BaseColumn),
  columnId: z.exactOptional(z.string()),
  columnIds: z.exactOptional(z.array(z.string())),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseColumnMutateRequest>;
export const BaseViewMutateRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  op: BaseMutateOp,
  view: z.exactOptional(BaseViewConfig),
  viewId: z.exactOptional(z.string()),
  sheetDecoration: z.exactOptional(BaseDecoration),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseViewMutateRequest>;
export const BaseRowMutateItem = z.object({
  rowId: z.exactOptional(z.string()),
  cells: z.record(z.string(), BaseCellValue),
  docBlocks: z.exactOptional(z.array(DocBlock)),
  coverAssetPath: z.exactOptional(z.string()),
  coverColumnId: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseRowMutateItem>;
export const BaseRowMutateRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  op: BaseMutateOp,
  rows: z.exactOptional(z.array(BaseRowMutateItem)),
  rowIds: z.exactOptional(z.array(z.string())),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseRowMutateRequest>;
export const BaseRunAgentColumnRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  columnId: z.string(),
  rowIds: z.exactOptional(z.array(z.string())),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<T.BaseRunAgentColumnRequest>;
export const BaseRunAgentColumnResult = z.object({
  noteId: NoteId,
  sheetId: z.string(),
  columnId: z.string(),
  executed: z.number(),
  updatedRowIds: z.array(z.string()),
  spawnedIssueIds: z.array(z.string()),
}) satisfies Codec<T.BaseRunAgentColumnResult>;
export const ModelCapability = z.enum(T.ModelCapabilityValues) satisfies Codec<T.ModelCapability>;
export const ProviderModel = z.object({
  id: z.string(),
  owner: z.string(),
  capabilities: z.array(ModelCapability),
  contextWindow: z.exactOptional(z.number()),
  inputPriceUsd: z.exactOptional(z.number()),
  outputPriceUsd: z.exactOptional(z.number()),
}) satisfies Codec<T.ProviderModel>;
export const ProviderConnectionAdapter = z.enum(T.ProviderConnectionAdapterValues) satisfies Codec<T.ProviderConnectionAdapter>;
export const WebSearchEngine = z.enum(T.WebSearchEngineValues) satisfies Codec<T.WebSearchEngine>;
export const WebSearchConfig = z.object({
  engine: WebSearchEngine,
  key: KeyStatus,
  baseUrl: z.exactOptional(z.string()),
}) satisfies Codec<T.WebSearchConfig>;
export const WebSearchUpdate = z.object({
  engine: WebSearchEngine,
  key: z.exactOptional(z.string().nullable()),
  baseUrl: z.exactOptional(z.string().nullable()),
}) satisfies Codec<T.WebSearchUpdate>;
export const ProviderVerificationStatus = z.enum(T.ProviderVerificationStatusValues) satisfies Codec<T.ProviderVerificationStatus>;
export const ProviderVerification = z.object({
  status: ProviderVerificationStatus,
  checkedAt: z.exactOptional(z.number()),
  error: z.exactOptional(z.string()),
}) satisfies Codec<T.ProviderVerification>;
export const ProviderConnection = z.object({
  id: z.string(),
  name: z.string(),
  adapter: ProviderConnectionAdapter,
  enabled: z.boolean(),
  key: KeyStatus,
  baseUrl: z.exactOptional(z.string()),
  models: z.array(ProviderModel),
  verification: z.exactOptional(ProviderVerification),
}) satisfies Codec<T.ProviderConnection>;
export const ProviderBinding = z.object({
  connection: z.string(),
  model: z.string(),
}) satisfies Codec<T.ProviderBinding>;
export const ProviderScene = z.enum(T.ProviderSceneValues) satisfies Codec<T.ProviderScene>;
export const ProviderScenePolicy = z.object({
  scene: ProviderScene,
  fallbacks: z.array(ProviderBinding),
  webSearch: z.exactOptional(z.boolean()),
}) satisfies Codec<T.ProviderScenePolicy>;
export const Readiness = z.union([z.object({
  ready: z.literal(true),
}), z.object({
  ready: z.literal(false),
  missing: Missing,
})]) satisfies Codec<T.Readiness>;
export const ProviderStatus = z.object({
  revision: z.number(),
  connections: z.array(ProviderConnection),
  orchestrator: ProviderBinding.nullable(),
  polish: ProviderBinding.nullable(),
  image: ProviderBinding.nullable(),
  live: ProviderBinding.nullable(),
  speakers: ProviderBinding.nullable(),
  voiceDesign: ProviderBinding.nullable(),
  transcription: ProviderBinding.nullable(),
  vision: ProviderBinding.nullable(),
  understanding: ProviderBinding.nullable(),
  speech: ProviderBinding.nullable(),
  scenePolicies: z.array(ProviderScenePolicy),
  webSearch: z.exactOptional(WebSearchConfig),
  chat: Readiness,
}) satisfies Codec<T.ProviderStatus>;
export const ProviderConnectionUpdate = z.object({
  id: z.string(),
  name: z.string(),
  adapter: ProviderConnectionAdapter,
  enabled: z.boolean(),
  key: z.exactOptional(z.string().nullable()),
  baseUrl: z.exactOptional(z.string().nullable()),
}) satisfies Codec<T.ProviderConnectionUpdate>;
export const ProviderUpdate = z.object({
  revision: z.number(),
  connections: z.array(ProviderConnectionUpdate),
  orchestrator: ProviderBinding.nullable(),
  polish: ProviderBinding.nullable(),
  speech: ProviderBinding.nullable(),
  understanding: ProviderBinding.nullable(),
  image: ProviderBinding.nullable(),
  live: ProviderBinding.nullable(),
  speakers: ProviderBinding.nullable(),
  voiceDesign: ProviderBinding.nullable(),
  transcription: ProviderBinding.nullable(),
  vision: ProviderBinding.nullable(),
  scenePolicies: z.array(ProviderScenePolicy),
  webSearch: z.exactOptional(WebSearchUpdate),
}) satisfies Codec<T.ProviderUpdate>;
export const ProviderVerifyRequest = z.object({
  connection: z.string(),
  revision: z.number(),
}) satisfies Codec<T.ProviderVerifyRequest>;
export const ProviderVoiceRequest = z.object({
  connection: z.string(),
  revision: z.number(),
  limit: z.exactOptional(z.number()),
  offset: z.exactOptional(z.number()),
  after: z.exactOptional(z.string()),
  status: z.exactOptional(z.string()),
}) satisfies Codec<T.ProviderVoiceRequest>;
export const ProviderVoiceListingVoices = z.object({
  id: z.string(),
  name: z.string(),
  createdAtSeconds: z.number(),
}) satisfies Codec<T.ProviderVoiceListingVoices>;
export const ProviderVoiceListing = z.object({
  connection: z.string(),
  revision: z.number(),
  voices: z.array(ProviderVoiceListingVoices),
  hasMore: z.boolean(),
  nextCursor: z.string().nullable(),
}) satisfies Codec<T.ProviderVoiceListing>;
export const RemotePlatform = z.enum(T.RemotePlatformValues) satisfies Codec<T.RemotePlatform>;
export const RemoteDeviceSummary = z.object({
  id: z.string(),
  name: z.string(),
  platform: RemotePlatform,
  scope: z.string(),
  createdAt: z.number(),
  lastSeenAt: z.exactOptional(z.number()),
  expiresAt: z.exactOptional(z.number()),
  revokedAt: z.exactOptional(z.number()),
}) satisfies Codec<T.RemoteDeviceSummary>;
export const RemoteStatus = z.object({
  enabled: z.boolean(),
  listening: z.boolean(),
  bindAddr: z.exactOptional(z.string()),
  port: z.number(),
  lanIp: z.exactOptional(z.string()),
  tailscaleIp: z.exactOptional(z.string()),
  tailscaleHost: z.exactOptional(z.string()),
  tailscaleOnline: z.boolean(),
  url: z.exactOptional(z.string()),
  devices: z.array(RemoteDeviceSummary),
}) satisfies Codec<T.RemoteStatus>;
export const RemoteEnableRequest = z.object({
  bindAddr: z.exactOptional(z.string()),
  port: z.exactOptional(z.number()),
  allowLan: z.exactOptional(z.boolean()),
}) satisfies Codec<T.RemoteEnableRequest>;
export const RemotePairCode = z.object({
  code: z.string(),
  pairUrl: z.string(),
  url: z.string(),
  expiresAt: z.number(),
  scope: z.exactOptional(z.string()),
}) satisfies Codec<T.RemotePairCode>;
export const RemotePairExchangeRequest = z.object({
  code: z.string(),
  deviceName: z.string(),
  platform: RemotePlatform,
  scope: z.exactOptional(z.string()),
}) satisfies Codec<T.RemotePairExchangeRequest>;
export const RemotePairExchangeResult = z.object({
  device: RemoteDeviceSummary,
  token: z.string(),
  serverName: z.string(),
  version: z.string(),
}) satisfies Codec<T.RemotePairExchangeResult>;
export const RemoteDeviceRevokeRequest = z.object({
  id: z.string(),
}) satisfies Codec<T.RemoteDeviceRevokeRequest>;
export const RemoteDeviceRotateResult = z.object({
  device: RemoteDeviceSummary,
  token: z.string(),
}) satisfies Codec<T.RemoteDeviceRotateResult>;
export const RemoteMediaSignRequest = z.object({
  path: z.string(),
}) satisfies Codec<T.RemoteMediaSignRequest>;
export const RemoteMediaSignResult = z.object({
  url: z.string(),
  expiresAt: z.number(),
}) satisfies Codec<T.RemoteMediaSignResult>;
export const RemoteWhoami = z.object({
  device: z.exactOptional(RemoteDeviceSummary),
  caller: z.string(),
  serverName: z.string(),
  version: z.string(),
  channel: z.string(),
  contractHash: z.exactOptional(z.string()),
}) satisfies Codec<T.RemoteWhoami>;
export const GitHubAuthMode = z.enum(T.GitHubAuthModeValues) satisfies Codec<T.GitHubAuthMode>;
export const GitHubStatus = z.object({
  installed: z.boolean(),
  version: z.exactOptional(z.string()),
  loggedIn: z.boolean(),
  account: z.exactOptional(z.string()),
  authMode: GitHubAuthMode,
  reason: z.string(),
  checkedAt: z.number(),
}) satisfies Codec<T.GitHubStatus>;
export const DayCount = z.object({
  day: z.string(),
  commits: z.number(),
}) satisfies Codec<T.DayCount>;
export const Author = z.object({
  name: z.string(),
  commits: z.number(),
}) satisfies Codec<T.Author>;
export const RepoActivity = z.object({
  repo: z.string(),
  at: z.number(),
  days: z.array(DayCount),
  authors: z.array(Author),
  total: z.number(),
  first: z.exactOptional(z.number()),
  last: z.exactOptional(z.number()),
}) satisfies Codec<T.RepoActivity>;
export const LanguageCount = z.object({
  name: z.string(),
  files: z.number(),
  code: z.number(),
  comments: z.number(),
  blanks: z.number(),
}) satisfies Codec<T.LanguageCount>;
export const RepoLanguages = z.object({
  repo: z.string(),
  at: z.number(),
  languages: z.array(LanguageCount),
}) satisfies Codec<T.RepoLanguages>;
export const RepoStack = z.object({
  name: z.string(),
  label: z.string(),
  test: z.exactOptional(z.string()),
  lint: z.exactOptional(z.string()),
  build: z.exactOptional(z.string()),
}) satisfies Codec<T.RepoStack>;
export const TemplateKind = z.object({
  id: z.string(),
  name: z.string(),
  icon: z.string(),
  templates: z.array(IssueTemplate),
}) satisfies Codec<T.TemplateKind>;
export const RepoTemplates = z.object({
  repo: z.string(),
  stack: RepoStack,
  recent: z.array(z.string()),
  kinds: z.array(TemplateKind),
}) satisfies Codec<T.RepoTemplates>;
export const PullRequestCapability = z.object({
  available: z.boolean(),
  reason: z.string(),
}) satisfies Codec<T.PullRequestCapability>;
export const RepoSummary = z.object({
  name: z.string(),
  path: z.string(),
  git: z.boolean(),
  external: z.boolean(),
  last: z.exactOptional(z.number()),
  branch: z.exactOptional(z.string()),
  maxSessions: z.number(),
  pullRequest: PullRequestCapability,
  health: z.exactOptional(RepoHealth),
}) satisfies Codec<T.RepoSummary>;
export const NewRepo = z.object({
  name: z.string(),
  github: z.exactOptional(z.string()),
}) satisfies Codec<T.NewRepo>;
export const MountRepo = z.object({
  path: z.string(),
  name: z.exactOptional(z.string()),
  initGit: z.exactOptional(z.boolean()),
}) satisfies Codec<T.MountRepo>;
export const RepoUnmountInput = z.object({
  id: z.string(),
}) satisfies Codec<T.RepoUnmountInput>;
export const Commit = z.object({
  hash: z.string(),
  subject: z.string(),
  at: z.number(),
}) satisfies Codec<T.Commit>;
export const UncommittedItem = z.object({
  path: z.string(),
  status: z.string(),
}) satisfies Codec<T.UncommittedItem>;
export const SubmitBranch = z.object({
  cwd: z.string(),
  branch: z.string(),
  sha: z.string(),
  base: z.string(),
  title: z.string(),
  body: z.string(),
  dryRun: z.exactOptional(z.boolean()),
}) satisfies Codec<T.SubmitBranch>;
export const PublishPlatform = z.enum(T.PublishPlatformValues) satisfies Codec<T.PublishPlatform>;
export const BranchCheck = z.enum(T.BranchCheckValues) satisfies Codec<T.BranchCheck>;
export const BranchPublicationState = z.enum(T.BranchPublicationStateValues) satisfies Codec<T.BranchPublicationState>;
export const BranchPublication = z.object({
  platform: PublishPlatform,
  repository: z.string(),
  branch: z.string(),
  sha: z.string(),
  base: z.string(),
  check: BranchCheck,
  pushed: z.boolean(),
  url: z.exactOptional(z.string()),
  number: z.exactOptional(z.number()),
  reused: z.exactOptional(z.boolean()),
  state: z.exactOptional(BranchPublicationState),
}) satisfies Codec<T.BranchPublication>;
export const ChangedFile = z.object({
  path: z.string(),
  status: z.string(),
  added: z.number(),
  removed: z.number(),
  patch: z.exactOptional(z.string()),
}) satisfies Codec<T.ChangedFile>;
export const Changes = z.object({
  revision: z.exactOptional(ReviewRevision),
  sinceReview: z.exactOptional(z.array(ChangedFile)),
  repo: z.string(),
  base: z.string(),
  branch: z.exactOptional(z.string()),
  commits: z.array(Commit),
  files: z.array(ChangedFile),
  uncommitted: z.array(UncommittedItem),
  conflicts: z.array(z.string()),
  behind: z.number(),
}) satisfies Codec<T.Changes>;
export const RepoLanguageListInput = z.object({
  id: z.string(),
}) satisfies Codec<T.RepoLanguageListInput>;
export const RepoTemplateListInput = z.object({
  id: z.string(),
}) satisfies Codec<T.RepoTemplateListInput>;
export const RepoActivityGetInput = z.object({
  id: z.string(),
}) satisfies Codec<T.RepoActivityGetInput>;
export const EffortLevel = z.enum(T.EffortLevelValues) satisfies Codec<T.EffortLevel>;
export const RuntimeRefreshInput = z.object({
  id: z.string(),
}) satisfies Codec<T.RuntimeRefreshInput>;
export const RuntimeSettingUpdateInput = z.object({
  id: z.string(),
  enabled: z.boolean(),
  binPath: z.string(),
  defaultModel: z.string(),
  defaultEffort: z.string(),
  env: z.record(z.string(), z.string()),
  dailyBudget: z.exactOptional(z.number()),
  maxWorking: z.exactOptional(z.number()),
}) satisfies Codec<T.RuntimeSettingUpdateInput>;
export const McpHostId = z.enum(T.McpHostIdValues) satisfies Codec<T.McpHostId>;
export const McpTransportKind = z.enum(T.McpTransportKindValues) satisfies Codec<T.McpTransportKind>;
export const McpServerTransportKind = z.enum(T.McpServerTransportKindValues) satisfies Codec<T.McpServerTransportKind>;
export const McpInstallStatus = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("notInstalled"),
}), z.object({
  kind: z.literal("installed"),
  transport: McpServerTransportKind,
}), z.object({
  kind: z.literal("outdated"),
  current: McpServerTransportKind,
  reason: z.string(),
}), z.object({
  kind: z.literal("unsupported"),
  reason: z.string(),
})]) satisfies Codec<T.McpInstallStatus>;
export const McpHostInfo = z.object({
  id: McpHostId,
  label: z.string(),
  installed: z.boolean(),
  configPath: z.exactOptional(z.string()),
  projectRelPath: z.exactOptional(z.string()),
  status: McpInstallStatus,
  supportsHttp: z.boolean(),
  httpSnippet: z.exactOptional(z.string()),
}) satisfies Codec<T.McpHostInfo>;
export const McpListInput = z.object({
  repoPath: z.exactOptional(z.string()),
}) satisfies Codec<T.McpListInput>;
export const McpListResult = z.object({
  serverName: z.string(),
  httpUrl: z.exactOptional(z.string()),
  repoPath: z.exactOptional(z.string()),
  legacyGlobalHosts: z.exactOptional(z.array(McpHostId)),
  hosts: z.array(McpHostInfo),
}) satisfies Codec<T.McpListResult>;
export const McpInstallInput = z.object({
  host: McpHostId,
  repoPath: z.exactOptional(z.string()),
  gitExclude: z.exactOptional(z.boolean()),
}) satisfies Codec<T.McpInstallInput>;
export const McpUninstallInput = z.object({
  host: McpHostId,
  repoPath: z.exactOptional(z.string()),
  cleanupLegacyGlobal: z.exactOptional(z.boolean()),
}) satisfies Codec<T.McpUninstallInput>;
export const McpServerEntry = z.object({
  host: McpHostId,
  name: z.string(),
  transport: McpServerTransportKind,
  command: z.exactOptional(z.string()),
  args: z.array(z.string()),
  env: z.record(z.string(), z.string()),
  url: z.exactOptional(z.string()),
  headers: z.record(z.string(), z.string()),
  enabled: z.boolean(),
  configPath: z.string(),
}) satisfies Codec<T.McpServerEntry>;
export const McpServerListInput = z.object({
  host: McpHostId,
}) satisfies Codec<T.McpServerListInput>;
export const McpServerListResult = z.object({
  host: McpHostId,
  configPath: z.exactOptional(z.string()),
  servers: z.array(McpServerEntry),
}) satisfies Codec<T.McpServerListResult>;
export const McpServerSaveInput = z.object({
  host: McpHostId,
  previousName: z.exactOptional(z.string()),
  name: z.string(),
  transport: McpServerTransportKind,
  command: z.exactOptional(z.string()),
  args: z.array(z.string()),
  env: z.record(z.string(), z.string()),
  url: z.exactOptional(z.string()),
  headers: z.record(z.string(), z.string()),
  enabled: z.boolean(),
}) satisfies Codec<T.McpServerSaveInput>;
export const McpServerToggleInput = z.object({
  host: McpHostId,
  name: z.string(),
  enabled: z.boolean(),
}) satisfies Codec<T.McpServerToggleInput>;
export const McpServerRemoveInput = z.object({
  host: McpHostId,
  name: z.string(),
}) satisfies Codec<T.McpServerRemoveInput>;
export const PhaseKind = z.enum(T.PhaseKindValues) satisfies Codec<T.PhaseKind>;
export const PhaseTone = z.enum(T.PhaseToneValues) satisfies Codec<T.PhaseTone>;
export const PhaseSpec = z.object({
  kind: PhaseKind,
  tone: PhaseTone,
  icon: z.string(),
  i18nKey: z.string(),
}) satisfies Codec<T.PhaseSpec>;
export const SessionEventType = z.enum(T.SessionEventTypeValues) satisfies Codec<T.SessionEventType>;
export const SessionEventKind = z.discriminatedUnion("type", [z.object({
  type: z.literal("run/start"),
  text: z.string(),
}), z.object({
  type: z.literal("user/message"),
  text: z.string(),
  attachments: z.exactOptional(z.array(z.string())),
  sendKey: z.exactOptional(z.string()),
}), z.object({
  type: z.literal("memory/recalled"),
  text: z.string(),
}), z.object({
  type: z.literal("assistant/thinking"),
  text: z.string(),
}), z.object({
  type: z.literal("assistant/message"),
  text: z.string(),
}), z.object({
  type: z.literal("tool/call"),
  text: z.string(),
  action: z.exactOptional(ToolAction),
  actionText: z.exactOptional(z.string()),
  tool: z.exactOptional(z.string()),
  input: z.exactOptional(z.string()),
  output: z.exactOptional(z.string()),
  ok: z.exactOptional(z.boolean()),
  attachments: z.exactOptional(z.array(z.string())),
  connection: z.exactOptional(ToolConnection),
}), z.object({
  type: z.literal("tool/result"),
  call: z.exactOptional(z.number()),
  text: z.string(),
  output: z.exactOptional(z.string()),
  ok: z.exactOptional(z.boolean()),
  attachments: z.exactOptional(z.array(z.string())),
}), z.object({
  type: z.literal("permission/request"),
  text: z.string(),
  tool: z.exactOptional(z.string()),
  input: z.exactOptional(z.string()),
  permission: z.exactOptional(SessionPermissionRequest),
}), z.object({
  type: z.literal("permission/resolved"),
  text: z.string(),
  ok: z.exactOptional(z.boolean()),
  permission: z.exactOptional(SessionPermissionRequest),
}), z.object({
  type: z.literal("interaction/request"),
  text: z.string(),
  interaction: z.exactOptional(SessionInteractionRequest),
}), z.object({
  type: z.literal("interaction/resolved"),
  text: z.string(),
  ok: z.exactOptional(z.boolean()),
  interactionResolution: z.exactOptional(SessionInteractionResolution),
}), z.object({
  type: z.literal("llm/retry"),
  text: z.string(),
}), z.object({
  type: z.literal("llm/usage"),
  text: z.string(),
  tokens: z.exactOptional(EventTokens),
}), z.object({
  type: z.literal("run/error"),
  text: z.string(),
  connection: z.exactOptional(ToolConnection),
  fix: z.exactOptional(Missing),
}), z.object({
  type: z.literal("run/end"),
  outcome: z.exactOptional(Outcome),
  text: z.string(),
}), z.object({
  type: z.literal("context/compacted"),
  text: z.string(),
  tokens: z.exactOptional(EventTokens),
}), z.object({
  type: z.literal("hook/notice"),
  text: z.string(),
  tool: z.exactOptional(z.string()),
  ok: z.exactOptional(z.boolean()),
})]) satisfies Codec<T.SessionEventKind>;
export const SessionPermissionDecision = z.enum(T.SessionPermissionDecisionValues) satisfies Codec<T.SessionPermissionDecision>;
export const SessionSlashCommand = z.object({
  name: z.string(),
  description: z.exactOptional(z.string()),
  argumentHint: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionSlashCommand>;
export const RunTriggerKind = z.enum(T.RunTriggerKindValues) satisfies Codec<T.RunTriggerKind>;
export const RunTrigger = z.object({
  kind: RunTriggerKind,
  message: z.exactOptional(z.string()),
  channel: z.exactOptional(z.string()),
  cron: z.exactOptional(z.string()),
  missed: z.exactOptional(z.boolean()),
}) satisfies Codec<T.RunTrigger>;
export const Run = z.object({
  needsReconciliation: z.exactOptional(z.boolean()),
  id: z.string(),
  session: SessionId,
  subagents: z.exactOptional(SessionSubagents),
  triggeredBy: RunTrigger,
  heard: z.array(z.string()),
  startedAt: z.number(),
  endedAt: z.exactOptional(z.number()),
  outcome: z.exactOptional(Outcome),
  summary: z.string(),
  spent: z.exactOptional(Spent),
  fix: z.exactOptional(Missing),
}) satisfies Codec<T.Run>;
export const SessionStopInput = z.object({
  id: z.string(),
}) satisfies Codec<T.SessionStopInput>;
export const SessionListInput = z.object({
  profile: z.exactOptional(z.string()),
  controller: z.exactOptional(SessionController),
  limit: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionListInput>;
export const SessionGetInput = z.object({
  id: z.string(),
}) satisfies Codec<T.SessionGetInput>;
export const SessionEventListInput = z.object({
  id: z.string(),
  run: z.exactOptional(z.string()),
  beforeSeq: z.exactOptional(z.number()),
  afterSeq: z.exactOptional(z.number()),
  limit: z.exactOptional(z.number()),
  recentRuns: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionEventListInput>;
export const ActivityStep = z.object({
  step: SessionEvent,
  durationMs: z.exactOptional(z.number()),
}) satisfies Codec<T.ActivityStep>;
export const ActivityEditedFile = z.object({
  path: z.string(),
  line: z.exactOptional(z.number()),
  canDiff: z.boolean(),
}) satisfies Codec<T.ActivityEditedFile>;
export const ActivityCommandPreview = z.object({
  seq: z.number(),
  command: z.string(),
  running: z.boolean(),
  failed: z.boolean(),
}) satisfies Codec<T.ActivityCommandPreview>;
export const TodoStepStatus = z.enum(T.TodoStepStatusValues) satisfies Codec<T.TodoStepStatus>;
export const TodoStep = z.object({
  title: z.string(),
  status: TodoStepStatus,
}) satisfies Codec<T.TodoStep>;
export const TodoChecklist = z.object({
  seq: z.number(),
  steps: z.array(TodoStep),
  doneCount: z.number(),
  inProgressCount: z.number(),
  failedCount: z.number(),
  totalCount: z.number(),
  activeStep: z.exactOptional(TodoStep),
}) satisfies Codec<T.TodoChecklist>;
export const ActivitySummary = z.object({
  totalSteps: z.number(),
  thinkingCount: z.number(),
  readCount: z.number(),
  searchCount: z.number(),
  editCount: z.number(),
  commandCount: z.number(),
  otherToolCount: z.number(),
  totalTools: z.number(),
  runningCount: z.number(),
  failedCount: z.number(),
  startedAt: z.number(),
  durationMs: z.number(),
  editedFiles: z.array(ActivityEditedFile),
  latestCommand: z.exactOptional(ActivityCommandPreview),
}) satisfies Codec<T.ActivitySummary>;
export const ChatFeedItem = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("step"),
  key: z.string(),
  step: SessionEvent,
  durationMs: z.exactOptional(z.number()),
  trailing: z.boolean(),
}), z.object({
  kind: z.literal("activity"),
  key: z.string(),
  steps: z.array(ActivityStep),
  summary: ActivitySummary,
  trailing: z.boolean(),
}), z.object({
  kind: z.literal("subagent"),
  key: z.string(),
  task: SessionEvent,
  durationMs: z.exactOptional(z.number()),
  steps: z.array(ActivityStep),
  summary: ActivitySummary,
  trailing: z.boolean(),
})]) satisfies Codec<T.ChatFeedItem>;
export const ToolDetails = z.object({
  headline: z.string(),
  formattedInput: z.string(),
  outputLines: z.number(),
}) satisfies Codec<T.ToolDetails>;
export const TerminalColor = z.enum(T.TerminalColorValues) satisfies Codec<T.TerminalColor>;
export const TerminalSpan = z.object({
  text: z.string(),
  color: z.exactOptional(TerminalColor),
  bold: z.boolean(),
  dim: z.boolean(),
}) satisfies Codec<T.TerminalSpan>;
export const TerminalLine = z.object({
  spans: z.array(TerminalSpan),
}) satisfies Codec<T.TerminalLine>;
export const ToolField = z.object({
  key: z.string(),
  value: z.string(),
}) satisfies Codec<T.ToolField>;
export const PlanOutcome = z.enum(T.PlanOutcomeValues) satisfies Codec<T.PlanOutcome>;
export const ToolPreview = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("edit"),
  path: z.string(),
  patch: z.string(),
  added: z.number(),
  removed: z.number(),
  rows: z.number(),
  created: z.boolean(),
}), z.object({
  kind: z.literal("command"),
  command: z.string(),
  cwd: z.exactOptional(z.string()),
  description: z.exactOptional(z.string()),
  background: z.boolean(),
  shell: z.exactOptional(z.string()),
  exitCode: z.exactOptional(z.number()),
  output: z.array(TerminalLine),
  hiddenLines: z.number(),
}), z.object({
  kind: z.literal("subagent"),
  description: z.exactOptional(z.string()),
  prompt: z.string(),
  agent: z.exactOptional(z.string()),
}), z.object({
  kind: z.literal("read"),
  path: z.string(),
  line: z.exactOptional(z.number()),
}), z.object({
  kind: z.literal("fields"),
  fields: z.array(ToolField),
}), z.object({
  kind: z.literal("plan"),
  plan: z.string(),
  outcome: PlanOutcome,
  feedback: z.exactOptional(z.string()),
}), z.object({
  kind: z.literal("web"),
  url: z.exactOptional(z.string()),
  query: z.exactOptional(z.string()),
  excerpt: z.exactOptional(z.string()),
}), z.object({
  kind: z.literal("mcp"),
  server: z.string(),
  tool: z.string(),
  fields: z.array(ToolField),
})]) satisfies Codec<T.ToolPreview>;
export const ChatToolStepProjection = z.object({
  seq: z.number(),
  target: z.exactOptional(ToolTarget),
  details: ToolDetails,
  todo: z.exactOptional(TodoChecklist),
  preview: z.exactOptional(ToolPreview),
}) satisfies Codec<T.ChatToolStepProjection>;
export const ChatTelemetry = z.object({
  cachedRead: z.number(),
  uncachedInput: z.number(),
  totalInput: z.number(),
  output: z.number(),
  reasoning: z.number(),
  contextUsed: z.number(),
  contextWindow: z.number(),
  contextPct: z.number(),
  cacheHitPct: z.number(),
  turns: z.number(),
  toolCount: z.number(),
  hasData: z.boolean(),
  costMicros: z.exactOptional(z.number()),
  lastTurnCostMicros: z.exactOptional(z.number()),
}) satisfies Codec<T.ChatTelemetry>;
export const BoardTextTokenKind = z.enum(T.BoardTextTokenKindValues) satisfies Codec<T.BoardTextTokenKind>;
export const BoardTextToken = z.object({
  kind: BoardTextTokenKind,
  value: z.string(),
}) satisfies Codec<T.BoardTextToken>;
export const ChatSessionProjection = z.object({
  visibleSteps: z.array(SessionEvent),
  feedItems: z.array(ChatFeedItem),
  latestTodos: z.exactOptional(TodoChecklist),
  telemetry: ChatTelemetry,
  toolEntries: z.array(ChatToolStepProjection),
}) satisfies Codec<T.ChatSessionProjection>;
export const ChatStepSplice = z.object({
  from: z.number(),
  steps: z.array(SessionEvent),
}) satisfies Codec<T.ChatStepSplice>;
export const ChatFeedSplice = z.object({
  from: z.number(),
  items: z.array(ChatFeedItem),
}) satisfies Codec<T.ChatFeedSplice>;
export const ChatToolSplice = z.object({
  from: z.number(),
  entries: z.array(ChatToolStepProjection),
}) satisfies Codec<T.ChatToolSplice>;
export const ChatProjectionDelta = z.object({
  visible: ChatStepSplice,
  feed: ChatFeedSplice,
  tools: ChatToolSplice,
  latestTodos: z.exactOptional(TodoChecklist),
  telemetry: ChatTelemetry,
}) satisfies Codec<T.ChatProjectionDelta>;
export const SessionEventPage = z.object({
  events: z.array(SessionEvent),
  hasMore: z.boolean(),
  oldestSeq: z.exactOptional(z.number()),
  newestSeq: z.exactOptional(z.number()),
  trajectory: SessionTrajectoryProjection,
}) satisfies Codec<T.SessionEventPage>;
export const SessionContextFile = z.object({
  path: z.string(),
  startLine: z.exactOptional(z.number()),
  endLine: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionContextFile>;
export const SessionOpenWorkspaceInput = z.object({
  sessionId: z.exactOptional(z.string()),
  runtime: z.string(),
  profile: z.exactOptional(z.string()),
  cwd: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  model: z.exactOptional(z.string()),
  effort: z.exactOptional(z.string()),
  permissionMode: z.exactOptional(SessionPermissionMode),
  title: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionOpenWorkspaceInput>;
export const SessionCloseWorkspaceInput = z.object({
  id: z.string(),
}) satisfies Codec<T.SessionCloseWorkspaceInput>;
export const SessionWorkspace = z.object({
  id: SessionId,
  session: Session,
  title: z.exactOptional(z.string()),
  model: z.exactOptional(z.string()),
  effort: z.exactOptional(z.string()),
  permissionMode: SessionPermissionMode,
}) satisfies Codec<T.SessionWorkspace>;
export const SessionSendInput = z.object({
  id: z.string(),
  text: z.string(),
  attachments: z.exactOptional(z.array(z.string())),
  contextFiles: z.exactOptional(z.array(SessionContextFile)),
  sendKey: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionSendInput>;
export const SessionRespondPermissionInput = z.object({
  id: z.string(),
  requestId: z.string(),
  decision: SessionPermissionDecision,
  message: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionRespondPermissionInput>;
export const SessionRespondInteractionInput = z.object({
  id: z.string(),
  requestId: z.string(),
  optionId: z.exactOptional(z.string()),
  optionIds: z.exactOptional(z.array(z.string())),
  text: z.exactOptional(z.string()),
  cancelled: z.exactOptional(z.boolean()),
}) satisfies Codec<T.SessionRespondInteractionInput>;
export const SessionSetConfigInput = z.object({
  id: z.string(),
  model: z.exactOptional(z.string()),
  effort: z.exactOptional(z.string()),
  permissionMode: z.exactOptional(SessionPermissionMode),
}) satisfies Codec<T.SessionSetConfigInput>;
export const SessionSwarmRole = z.enum(T.SessionSwarmRoleValues) satisfies Codec<T.SessionSwarmRole>;
export const SessionSwarmMemberState = z.enum(T.SessionSwarmMemberStateValues) satisfies Codec<T.SessionSwarmMemberState>;
export const SessionSwarmMember = z.object({
  name: z.string(),
  conversationId: z.string(),
  role: SessionSwarmRole,
  state: SessionSwarmMemberState,
  wakeMode: z.exactOptional(z.string()),
  waitSince: z.exactOptional(z.number()),
  model: z.exactOptional(z.string()),
  workspaceMode: z.exactOptional(z.string()),
  workspace: z.exactOptional(z.string()),
  diffAdded: z.exactOptional(z.number()),
  diffRemoved: z.exactOptional(z.number()),
  task: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionSwarmMember>;
export const SessionSwarmThread = z.object({
  id: z.string(),
  title: z.string(),
  goal: z.exactOptional(z.string()),
  members: z.array(z.string()),
}) satisfies Codec<T.SessionSwarmThread>;
export const SessionSwarmOverview = z.object({
  goalTitle: z.exactOptional(z.string()),
  goalLine: z.exactOptional(z.string()),
  threads: z.array(SessionSwarmThread),
  tasks: z.record(z.string(), z.string()),
}) satisfies Codec<T.SessionSwarmOverview>;
export const SessionSwarmMessage = z.object({
  seq: z.number(),
  agent: z.string(),
  text: z.string(),
  time: z.string(),
  kind: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionSwarmMessage>;
export const SessionSwarmState = z.object({
  swarmId: z.string(),
  title: z.exactOptional(z.string()),
  workingCount: z.number(),
  activeCount: z.number(),
  members: z.array(SessionSwarmMember),
  overview: z.exactOptional(SessionSwarmOverview),
  messages: z.array(SessionSwarmMessage),
  totalMessages: z.number(),
}) satisfies Codec<T.SessionSwarmState>;
export const SessionChildToolCall = z.object({
  name: z.string(),
  args: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionChildToolCall>;
export const SessionChildStep = z.object({
  stepIndex: z.number(),
  source: z.string(),
  kind: z.string(),
  status: z.exactOptional(z.string()),
  createdAt: z.exactOptional(z.string()),
  model: z.exactOptional(z.string()),
  thinking: z.exactOptional(z.string()),
  content: z.exactOptional(z.string()),
  error: z.exactOptional(z.string()),
  toolCalls: z.array(SessionChildToolCall),
  inputTokens: z.exactOptional(z.number()),
  cacheReadTokens: z.exactOptional(z.number()),
  outputTokens: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionChildStep>;
export const SessionChildTranscriptInput = z.object({
  id: z.string(),
  conversationId: z.string(),
  limit: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionChildTranscriptInput>;
export const SessionChildTranscript = z.object({
  conversationId: z.string(),
  steps: z.array(SessionChildStep),
}) satisfies Codec<T.SessionChildTranscript>;
export const SessionCompactInput = z.object({
  id: z.string(),
}) satisfies Codec<T.SessionCompactInput>;
export const SessionCompactResult = z.object({
  id: z.string(),
  compacted: z.boolean(),
  summary: z.exactOptional(z.string()),
  reason: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionCompactResult>;
export const SessionRunCodeInput = z.object({
  id: z.string(),
  script: z.string(),
  seed: z.exactOptional(z.number()),
  timeoutMs: z.exactOptional(z.number()),
  maxSteps: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionRunCodeInput>;
export const SessionRunCodeResult = z.object({
  id: z.string(),
  taskId: z.string(),
  outputJson: z.string(),
  executedSteps: z.number(),
  replayedCalls: z.number(),
  replayedSleeps: z.number(),
  virtualNowMs: z.number(),
}) satisfies Codec<T.SessionRunCodeResult>;
export const SessionEvalRequest = z.object({
  id: z.exactOptional(z.string()),
  on: z.number(),
  want: z.string(),
}) satisfies Codec<T.SessionEvalRequest>;
export const SessionEval = z.object({
  id: z.string(),
  file: z.string(),
}) satisfies Codec<T.SessionEval>;
export const SessionApprovalListInput = z.object({
  id: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionApprovalListInput>;
export const SessionApproval = z.object({
  id: z.string(),
  taskId: z.string(),
  toolCallId: z.string(),
  toolName: z.string(),
  argumentsJson: z.string(),
  reason: z.string(),
  requestedAtMs: z.number(),
}) satisfies Codec<T.SessionApproval>;
export const SessionApprovalResolveInput = z.object({
  id: z.string(),
  taskId: z.string(),
  toolCallId: z.string(),
  approved: z.boolean(),
  reason: z.exactOptional(z.string()),
}) satisfies Codec<T.SessionApprovalResolveInput>;
export const SessionWatchPayload = z.object({
  id: z.string(),
  afterSeq: z.exactOptional(z.number()),
}) satisfies Codec<T.SessionWatchPayload>;
export const SessionWatchEvent = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("state"),
  session: Session,
  title: z.exactOptional(z.string()),
  model: z.exactOptional(z.string()),
  effort: z.exactOptional(z.string()),
  permissionMode: SessionPermissionMode,
  pendingPermissions: z.array(SessionPermissionRequest),
  pendingInteractions: z.array(SessionInteractionRequest),
  tokens: z.exactOptional(EventTokens),
  swarm: z.exactOptional(SessionSwarmState),
  commands: z.exactOptional(z.array(SessionSlashCommand)),
}), z.object({
  kind: z.literal("history"),
  session: SessionId,
  projection: ChatSessionProjection,
}), z.object({
  kind: z.literal("event"),
  session: SessionId,
  event: SessionEvent,
  delta: ChatProjectionDelta,
}), z.object({
  kind: z.literal("missing"),
  session: SessionId,
})]) satisfies Codec<T.SessionWatchEvent>;
export const MemorySourceKind = z.enum(T.MemorySourceKindValues) satisfies Codec<T.MemorySourceKind>;
export const MemorySource = z.object({
  kind: MemorySourceKind,
  url: z.string(),
  enabled: z.boolean(),
  read: z.boolean(),
  write: z.boolean(),
  everything: z.boolean(),
  user: z.exactOptional(z.string()),
  key: KeyStatus,
}) satisfies Codec<T.MemorySource>;
export const SpacePaths = z.object({
  repos: z.string(),
}) satisfies Codec<T.SpacePaths>;
export const Feature = z.enum(T.FeatureValues) satisfies Codec<T.Feature>;
export const UserProfile = z.object({
  displayName: z.exactOptional(z.string()),
  avatarAttachmentId: z.exactOptional(z.string()),
  avatarPreset: z.exactOptional(z.string()),
  tagline: z.exactOptional(z.string()),
}) satisfies Codec<T.UserProfile>;
export const VoiceSettings = z.object({
  persona: z.string(),
  greeting: z.string(),
}) satisfies Codec<T.VoiceSettings>;
export const SettingsStatus = z.object({
  file: z.string(),
  home: z.string(),
  paths: SpacePaths,
  version: z.string(),
  locale: Locale,
  deepseekApiKey: KeyStatus,
  githubToken: KeyStatus,
  voice: VoiceSettings,
  voiceDefaults: VoiceSettings,
  readiness: z.record(Feature, Readiness),
  memorySources: z.array(MemorySource),
  profile: z.exactOptional(UserProfile),
  storageBackend: z.exactOptional(z.string()),
}) satisfies Codec<T.SettingsStatus>;
export const MemorySourceUpdate = z.object({
  kind: MemorySourceKind,
  url: z.string(),
  enabled: z.boolean(),
  read: z.boolean(),
  write: z.boolean(),
  everything: z.exactOptional(z.boolean()),
  user: z.exactOptional(z.string()),
  key: z.exactOptional(z.string()),
}) satisfies Codec<T.MemorySourceUpdate>;
export const SettingsUpdateVoice = z.object({
  persona: z.exactOptional(z.string()),
  greeting: z.exactOptional(z.string()),
}) satisfies Codec<T.SettingsUpdateVoice>;
export const SettingsUpdate = z.object({
  locale: z.exactOptional(Locale),
  deepseekApiKey: z.exactOptional(z.string()),
  githubToken: z.exactOptional(z.string()),
  voice: z.exactOptional(SettingsUpdateVoice),
  memorySources: z.exactOptional(z.array(MemorySourceUpdate)),
  profile: z.exactOptional(UserProfile),
}) satisfies Codec<T.SettingsUpdate>;
export const VoiceCall = z.object({
  agentId: z.string(),
}) satisfies Codec<T.VoiceCall>;
export const VoiceGrant = z.object({
  channel: z.string(),
  uid: z.string(),
}) satisfies Codec<T.VoiceGrant>;
export const VdpEndpointInfo = z.object({
  protocolVersion: z.string(),
  pid: z.number(),
  channel: z.string(),
  appVersion: z.string(),
  home: z.string(),
  port: z.number(),
  httpUrl: z.string(),
  wsUrl: z.string(),
  token: z.string(),
  startedAt: z.number(),
}) satisfies Codec<T.VdpEndpointInfo>;
export const VdpTargetKind = z.enum(T.VdpTargetKindValues) satisfies Codec<T.VdpTargetKind>;
export const VdpTarget = z.object({
  id: z.string(),
  kind: VdpTargetKind,
  title: z.string(),
  url: z.exactOptional(z.string()),
  attached: z.boolean(),
}) satisfies Codec<T.VdpTarget>;
export const VdpTargetListResult = z.object({
  targets: z.array(VdpTarget),
}) satisfies Codec<T.VdpTargetListResult>;
export const VdpScreenshotResult = z.object({
  mime: z.string(),
  data: z.string(),
  width: z.number(),
  height: z.number(),
}) satisfies Codec<T.VdpScreenshotResult>;
export const VdpPageMetrics = z.object({
  width: z.number(),
  height: z.number(),
  scaleFactor: z.number(),
  themeDark: z.boolean(),
  lastFrameMs: z.exactOptional(z.number()),
}) satisfies Codec<T.VdpPageMetrics>;
export const VdpEvent = z.object({
  method: z.string(),
  params: z.exactOptional(z.unknown()),
  sessionId: z.exactOptional(z.string()),
}) satisfies Codec<T.VdpEvent>;
export const VdpBufferedEvent = z.object({
  id: z.number(),
  event: VdpEvent,
}) satisfies Codec<T.VdpBufferedEvent>;
export const VdpLogEntriesResult = z.object({
  entries: z.array(VdpBufferedEvent),
  latestId: z.number(),
}) satisfies Codec<T.VdpLogEntriesResult>;
export const VdpShellStateSummary = z.object({
  route: z.exactOptional(z.string()),
  theme_dark: z.exactOptional(z.boolean()),
}) satisfies Codec<T.VdpShellStateSummary>;
export const VdpLogEventParams = z.object({
  level: z.exactOptional(z.string()),
  source: z.exactOptional(z.string()),
  view: z.exactOptional(z.string()),
  message: z.exactOptional(z.string()),
  frameMs: z.exactOptional(z.number()),
  timestamp: z.exactOptional(z.number()),
}) satisfies Codec<T.VdpLogEventParams>;
export const VdpUiNode: Codec<T.VdpUiNode> = z.lazy((): Codec<T.VdpUiNode> => z.object({
  testId: z.exactOptional(z.string()),
  role: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
  route: z.exactOptional(z.string()),
  source: z.exactOptional(z.string()),
  bounds: z.exactOptional(VdpUiBounds),
  pressable: z.exactOptional(z.boolean()),
  children: z.exactOptional(z.array(VdpUiNode)),
}));
export const VdpUiQueryResult = z.object({
  view: z.string(),
  nodes: z.array(VdpUiNode),
}) satisfies Codec<T.VdpUiQueryResult>;
export const VdpUiGetTreeParams = z.object({
  view: z.exactOptional(z.string()),
  maxDepth: z.exactOptional(z.number()),
}) satisfies Codec<T.VdpUiGetTreeParams>;
export const VdpUiDumpLayoutParams = z.object({
  view: z.exactOptional(z.string()),
  maxDepth: z.exactOptional(z.number()),
}) satisfies Codec<T.VdpUiDumpLayoutParams>;
export const VdpUiQueryParams = z.object({
  testId: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
  role: z.exactOptional(z.string()),
  view: z.exactOptional(z.string()),
}) satisfies Codec<T.VdpUiQueryParams>;
export const VdpUiPressParams = z.object({
  testId: z.string(),
  view: z.exactOptional(z.string()),
}) satisfies Codec<T.VdpUiPressParams>;
export const VdpUiWaitForParams = z.object({
  testId: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
  view: z.exactOptional(z.string()),
  timeoutMs: z.exactOptional(z.number()),
}) satisfies Codec<T.VdpUiWaitForParams>;
export const VdpCallResult = z.unknown() satisfies Codec<T.VdpCallResult>;
export const VdpUiCall = z.discriminatedUnion("method", [z.object({
  method: z.literal("UI.getTree"),
  params: VdpUiGetTreeParams,
}), z.object({
  method: z.literal("UI.dumpLayout"),
  params: VdpUiDumpLayoutParams,
}), z.object({
  method: z.literal("UI.query"),
  params: VdpUiQueryParams,
}), z.object({
  method: z.literal("UI.press"),
  params: VdpUiPressParams,
}), z.object({
  method: z.literal("UI.waitFor"),
  params: VdpUiWaitForParams,
})]) satisfies Codec<T.VdpUiCall>;
export const VdpUiRequest = z.intersection(z.object({
  reqId: z.string(),
}), z.discriminatedUnion("method", [z.object({
  method: z.literal("UI.getTree"),
  params: VdpUiGetTreeParams,
}), z.object({
  method: z.literal("UI.dumpLayout"),
  params: VdpUiDumpLayoutParams,
}), z.object({
  method: z.literal("UI.query"),
  params: VdpUiQueryParams,
}), z.object({
  method: z.literal("UI.press"),
  params: VdpUiPressParams,
}), z.object({
  method: z.literal("UI.waitFor"),
  params: VdpUiWaitForParams,
})])) satisfies Codec<T.VdpUiRequest>;
export const VdpUiConfig = z.object({
  logEnabled: z.boolean(),
}) satisfies Codec<T.VdpUiConfig>;
