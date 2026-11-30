// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.

import { z } from "zod";

import type { Codec } from "./codec";
import type { Branded } from "./common/shapes";
import { ParticipantId } from "./schemaHelpers";
import * as agentShapes from "./agent/shapes.gen";
import type * as attachmentShapes from "./attachment/shapes.gen";
import * as channelShapes from "./channel/shapes.gen";
import * as commonShapes from "./common/shapes.gen";
import * as connectorShapes from "./connector/shapes.gen";
import * as coreShapes from "./core/shapes.gen";
import type * as cronShapes from "./cron/shapes.gen";
import * as debugShapes from "./debug/shapes.gen";
import * as gameShapes from "./game/shapes.gen";
import * as hostShapes from "./host/shapes.gen";
import * as inboxShapes from "./inbox/shapes.gen";
import * as issueShapes from "./issue/shapes.gen";
import * as machineShapes from "./machine/shapes.gen";
import * as mediaShapes from "./media/shapes.gen";
import * as memoryShapes from "./memory/shapes.gen";
import * as noteShapes from "./note/shapes.gen";
import * as providerShapes from "./provider/shapes.gen";
import * as remoteShapes from "./remote/shapes.gen";
import * as repoShapes from "./repo/shapes.gen";
import * as runtimeShapes from "./runtime/shapes.gen";
import * as sessionShapes from "./session/shapes.gen";
import * as settingShapes from "./setting/shapes.gen";
import * as voiceShapes from "./voice/shapes.gen";

/** A string read as one kind of id. The only place a plain string becomes a branded one without a check of its own. */
const branded = <B extends Branded<string>>(): z.ZodType<B, string> =>
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- a brand is a promise about where the string came from, not a shape to check
  z.string().transform((s) => s as B);

export { ParticipantId };

export const AgentProblemLevel = z.enum(agentShapes.AgentProblemLevelValues) satisfies Codec<agentShapes.AgentProblemLevel>;
export const AgentProblem = z.object({
  field: z.string(),
  level: AgentProblemLevel,
  text: z.string(),
}) satisfies Codec<agentShapes.AgentProblem>;
export const PersonaMode = z.enum(agentShapes.PersonaModeValues) satisfies Codec<agentShapes.PersonaMode>;
export const Toolset = z.enum(agentShapes.ToolsetValues) satisfies Codec<agentShapes.Toolset>;
export const MCPServerStdio = z.object({
  type: z.literal("stdio"),
  name: z.string(),
  command: z.string(),
  args: z.array(z.string()),
  env: z.record(z.string(), z.string()),
}) satisfies Codec<agentShapes.MCPServerStdio>;
export const MCPServerHTTP = z.object({
  type: z.literal("http"),
  name: z.string(),
  url: z.string(),
  headers: z.record(z.string(), z.string()),
}) satisfies Codec<agentShapes.MCPServerHTTP>;
export const MCPServer = z.discriminatedUnion("type", [MCPServerStdio, MCPServerHTTP]) satisfies Codec<agentShapes.MCPServer>;
export const Species = z.enum(agentShapes.SpeciesValues) satisfies Codec<agentShapes.Species>;
export const Outfit = z.enum(agentShapes.OutfitValues) satisfies Codec<agentShapes.Outfit>;
export const Build = z.enum(agentShapes.BuildValues) satisfies Codec<agentShapes.Build>;
export const Head = z.enum(agentShapes.HeadValues) satisfies Codec<agentShapes.Head>;
export const OrchestratorLook = z.enum(agentShapes.OrchestratorLookValues) satisfies Codec<agentShapes.OrchestratorLook>;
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
}) satisfies Codec<agentShapes.Look>;
export const AgentFrom = z.object({
  template: z.string(),
  version: z.number(),
}) satisfies Codec<agentShapes.AgentFrom>;
export const AgentExecutionMode = z.enum(agentShapes.AgentExecutionModeValues) satisfies Codec<agentShapes.AgentExecutionMode>;
export const AgentRole = z.enum(commonShapes.AgentRoleValues) satisfies Codec<commonShapes.AgentRole>;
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
}) satisfies Codec<agentShapes.Agent>;
export const AgentTemplateSource = z.enum(agentShapes.AgentTemplateSourceValues) satisfies Codec<agentShapes.AgentTemplateSource>;
export const TemplateCategory = z.enum(agentShapes.TemplateCategoryValues) satisfies Codec<agentShapes.TemplateCategory>;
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
}) satisfies Codec<agentShapes.AgentTemplate>;
export const AgentValidateRequest = z.object({
  agents: z.array(Agent),
}) satisfies Codec<agentShapes.AgentValidateRequest>;
export const AgentValidation = z.object({
  id: z.string(),
  problems: z.array(AgentProblem),
}) satisfies Codec<agentShapes.AgentValidation>;
export const Skill = z.object({
  id: z.string(),
  name: z.string(),
  description: z.string(),
  body: z.string(),
  builtIn: z.exactOptional(z.boolean()),
}) satisfies Codec<agentShapes.Skill>;
export const AgentDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<agentShapes.AgentDeleteInput>;
export const AgentRegisterInput = z.object({
  id: z.exactOptional(z.string()),
  name: z.string(),
  runtime: z.exactOptional(z.string()),
  duty: z.exactOptional(z.string()),
  avatar: z.exactOptional(z.string()),
  code: z.exactOptional(z.string()),
  tags: z.exactOptional(z.array(z.string())),
}) satisfies Codec<agentShapes.AgentRegisterInput>;
export const AgentTemplateInstallInput = z.object({
  id: z.string(),
  runtime: z.exactOptional(z.string()),
}) satisfies Codec<agentShapes.AgentTemplateInstallInput>;
export const AgentTemplateUpdateInput = z.object({
  agent: z.string(),
}) satisfies Codec<agentShapes.AgentTemplateUpdateInput>;
export const AgentTemplateAddInput = z.object({
  path: z.string(),
}) satisfies Codec<agentShapes.AgentTemplateAddInput>;
export const SkillDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<agentShapes.SkillDeleteInput>;
export const Attachment = z.object({
  id: z.string(),
  name: z.string(),
  type: z.string(),
  size: z.number(),
}) satisfies Codec<attachmentShapes.Attachment>;
export const AttachmentUpload = z.object({
  name: z.string(),
  type: z.string(),
  data: z.string(),
}) satisfies Codec<attachmentShapes.AttachmentUpload>;
export const AttachmentImportPathInput = z.object({
  path: z.string(),
  name: z.exactOptional(z.string()),
  mime: z.exactOptional(z.string()),
}) satisfies Codec<attachmentShapes.AttachmentImportPathInput>;
export const MessageKind = z.enum(channelShapes.MessageKindValues) satisfies Codec<channelShapes.MessageKind>;
export const ChannelSummary = z.object({
  unreadTotal: z.number(),
  unreadUnder: z.record(z.string(), z.number()),
}) satisfies Codec<channelShapes.ChannelSummary>;
export const Notify = z.enum(channelShapes.NotifyValues) satisfies Codec<channelShapes.Notify>;
export const Embed = z.object({
  url: z.string(),
  title: z.string(),
  description: z.string(),
  site: z.string(),
  image: z.string(),
}) satisfies Codec<channelShapes.Embed>;
export const Reaction = z.object({
  emoji: z.string(),
  by: z.array(z.string()),
}) satisfies Codec<channelShapes.Reaction>;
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
})]) satisfies Codec<commonShapes.Actor>;
export const MessageId = branded<commonShapes.MessageId>();
export const NoteId = branded<commonShapes.NoteId>();
export const NoteType = z.enum(noteShapes.NoteTypeValues) satisfies Codec<noteShapes.NoteType>;
export const NoteCard = z.object({
  id: NoteId,
  title: z.string(),
  noteType: NoteType,
  version: z.number(),
  note: z.string(),
}) satisfies Codec<noteShapes.NoteCard>;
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
}) satisfies Codec<noteShapes.NoteViewContext>;
export const Outcome = z.enum(commonShapes.OutcomeValues) satisfies Codec<commonShapes.Outcome>;
export const SessionId = branded<commonShapes.SessionId>();
export const Spent = z.object({
  tokens: z.number(),
  cny: z.exactOptional(z.number()),
}) satisfies Codec<commonShapes.Spent>;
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
}) satisfies Codec<channelShapes.ChatMessage>;
export const ChannelType = z.enum(channelShapes.ChannelTypeValues) satisfies Codec<channelShapes.ChannelType>;
export const SubjectKind = z.enum(channelShapes.SubjectKindValues) satisfies Codec<channelShapes.SubjectKind>;
export const ChannelLast = z.object({
  from: z.string(),
  name: z.string(),
  text: z.string(),
  at: z.number(),
}) satisfies Codec<channelShapes.ChannelLast>;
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
}) satisfies Codec<channelShapes.Channel>;
export const UserMention = z.object({
  message: ChatMessage,
  channel: z.string(),
  address: z.string(),
}) satisfies Codec<channelShapes.UserMention>;
export const Chat = z.object({
  channels: z.array(Channel),
  userMentions: z.array(UserMention),
}) satisfies Codec<channelShapes.Chat>;
export const ChannelEvent = z.discriminatedUnion("_tag", [z.object({
  _tag: z.literal("Message"),
  message: ChatMessage,
}), z.object({
  _tag: z.literal("Reset"),
})]) satisfies Codec<channelShapes.ChannelEvent>;
export const ChannelCommand = z.object({
  name: z.string(),
  args: z.string(),
}) satisfies Codec<channelShapes.ChannelCommand>;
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
}) satisfies Codec<channelShapes.SayRequest>;
export const ChannelUpdate = z.object({
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  name: z.exactOptional(z.string()),
  category: z.exactOptional(z.string()),
  before: z.exactOptional(z.string()),
  members: z.exactOptional(z.array(z.string())),
}) satisfies Codec<channelShapes.ChannelUpdate>;
export const ChannelRequest = z.object({
  name: z.string(),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
}) satisfies Codec<channelShapes.ChannelRequest>;
export const ChatReadRequest = z.object({
  number: z.number(),
}) satisfies Codec<channelShapes.ChatReadRequest>;
export const MessageEdit = z.object({
  id: MessageId,
  text: z.string(),
  from: z.exactOptional(ParticipantId),
  attachments: z.exactOptional(z.array(z.string())),
}) satisfies Codec<channelShapes.MessageEdit>;
export const NotifyRequest = z.object({
  id: z.string(),
  notify: Notify,
}) satisfies Codec<channelShapes.NotifyRequest>;
export const ReactionSet = z.object({
  id: MessageId,
  emoji: z.string(),
  on: z.boolean(),
  from: z.exactOptional(ParticipantId),
}) satisfies Codec<channelShapes.ReactionSet>;
export const OnSet = z.object({
  id: z.string(),
  on: z.boolean(),
}) satisfies Codec<channelShapes.OnSet>;
export const MessageSearch = z.object({
  text: z.string(),
  channel: z.exactOptional(z.string()),
}) satisfies Codec<channelShapes.MessageSearch>;
export const ChannelUnread = z.object({
  channel: z.string(),
  unread: z.number(),
  mentionsYou: z.boolean(),
  latest: z.exactOptional(z.string()),
}) satisfies Codec<channelShapes.ChannelUnread>;
export const MessageHit = z.object({
  message: ChatMessage,
  channel: z.string(),
  address: z.string(),
}) satisfies Codec<channelShapes.MessageHit>;
export const FactMessageChanged = z.object({
  type: z.literal("messageChanged"),
  at: z.number(),
  message: ChatMessage,
  thread: z.exactOptional(z.string()),
  answers: z.exactOptional(SessionId),
}) satisfies Codec<channelShapes.FactMessageChanged>;
export const FactChannelChanged = z.object({
  type: z.literal("channelChanged"),
  at: z.number(),
  channel: Channel,
}) satisfies Codec<channelShapes.FactChannelChanged>;
export const FactChannelRemoved = z.object({
  type: z.literal("channelRemoved"),
  at: z.number(),
  id: z.string(),
}) satisfies Codec<channelShapes.FactChannelRemoved>;
export const FactUserMentionsChanged = z.object({
  type: z.literal("userMentionsChanged"),
  at: z.number(),
  mentions: z.array(UserMention),
}) satisfies Codec<channelShapes.FactUserMentionsChanged>;
export const ChannelUpdateInput = z.object({
  id: z.string(),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  name: z.exactOptional(z.string()),
  category: z.exactOptional(z.string()),
  before: z.exactOptional(z.string()),
  members: z.exactOptional(z.array(z.string())),
}) satisfies Codec<channelShapes.ChannelUpdateInput>;
export const ChannelDefaultSetInput = z.object({
  id: z.string(),
}) satisfies Codec<channelShapes.ChannelDefaultSetInput>;
export const ChannelMessageListInput = z.object({
  id: z.string(),
  before: z.exactOptional(z.number()),
  limit: z.exactOptional(z.number()),
}) satisfies Codec<channelShapes.ChannelMessageListInput>;
export const ChannelMarkReadInput = z.object({
  id: z.string(),
  number: z.number(),
  from: z.exactOptional(ParticipantId),
}) satisfies Codec<channelShapes.ChannelMarkReadInput>;
export const ChannelMessageDeleteInput = z.object({
  id: MessageId,
}) satisfies Codec<channelShapes.ChannelMessageDeleteInput>;
export const ChannelPinSetInput = z.object({
  id: MessageId,
  on: z.boolean(),
}) satisfies Codec<channelShapes.ChannelPinSetInput>;
export const ChannelPinListInput = z.object({
  id: z.string(),
}) satisfies Codec<channelShapes.ChannelPinListInput>;
export const ChannelThreadCreateInput = z.object({
  id: MessageId,
  requestKey: z.exactOptional(z.string()),
}) satisfies Codec<channelShapes.ChannelThreadCreateInput>;
export const ChannelDirectCreateInput = z.object({
  agent: z.string(),
  from: z.exactOptional(ParticipantId),
}) satisfies Codec<channelShapes.ChannelDirectCreateInput>;
export const ChannelMarkUnreadInput = z.object({
  id: z.string(),
  number: z.number(),
  from: z.exactOptional(ParticipantId),
}) satisfies Codec<channelShapes.ChannelMarkUnreadInput>;
export const IssueId = branded<commonShapes.IssueId>();
export const SuggestionId = branded<commonShapes.SuggestionId>();
export const Validation = z.object({
  problem: z.string(),
}) satisfies Codec<commonShapes.Validation>;
export const ActorKind = z.enum(commonShapes.ActorKindValues) satisfies Codec<commonShapes.ActorKind>;
export const Retry = z.object({
  attempt: z.number(),
  of: z.exactOptional(z.number()),
}) satisfies Codec<commonShapes.Retry>;
export const Preview = z.object({
  does: z.array(z.string()),
}) satisfies Codec<commonShapes.Preview>;
export const Applied = z.object({
  seq: z.number(),
}) satisfies Codec<commonShapes.Applied>;
export const KeySource = z.enum(commonShapes.KeySourceValues) satisfies Codec<commonShapes.KeySource>;
export const KeyStatus = z.object({
  source: KeySource.nullable(),
  hint: z.exactOptional(z.string()),
}) satisfies Codec<commonShapes.KeyStatus>;
export const Locale = z.enum(commonShapes.LocaleValues) satisfies Codec<commonShapes.Locale>;
export const CompareAnnotationSide = z.enum(commonShapes.CompareAnnotationSideValues) satisfies Codec<commonShapes.CompareAnnotationSide>;
export const CompareAnnotationTone = z.enum(commonShapes.CompareAnnotationToneValues) satisfies Codec<commonShapes.CompareAnnotationTone>;
export const CompareImage = z.object({
  attachment: z.exactOptional(z.string()),
  url: z.exactOptional(z.string()),
  label: z.exactOptional(z.string()),
}) satisfies Codec<commonShapes.CompareImage>;
export const CompareAnnotation = z.object({
  n: z.number(),
  side: z.exactOptional(CompareAnnotationSide),
  rect: z.tuple([z.number(), z.number(), z.number(), z.number()]),
  tone: z.exactOptional(CompareAnnotationTone),
  note: z.string(),
}) satisfies Codec<commonShapes.CompareAnnotation>;
export const CompareSpec = z.object({
  title: z.exactOptional(z.string()),
  before: z.exactOptional(CompareImage),
  after: z.exactOptional(CompareImage),
  image: z.exactOptional(CompareImage),
  annotations: z.exactOptional(z.array(CompareAnnotation)),
}) satisfies Codec<commonShapes.CompareSpec>;
export const CompareMarkdownSegment = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("markdown"),
  text: z.string(),
}), z.object({
  kind: z.literal("compare"),
  raw: z.string(),
  spec: CompareSpec,
})]) satisfies Codec<commonShapes.CompareMarkdownSegment>;
export const ConnectorID = z.enum(connectorShapes.ConnectorIDValues) satisfies Codec<connectorShapes.ConnectorID>;
export const ConnectorState = z.enum(connectorShapes.ConnectorStateValues) satisfies Codec<connectorShapes.ConnectorState>;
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
}) satisfies Codec<connectorShapes.ConnectorStatus>;
export const ConnectorLogin = z.object({
  force: z.exactOptional(z.boolean()),
  appId: z.exactOptional(z.string()),
  secret: z.exactOptional(z.string()),
}) satisfies Codec<connectorShapes.ConnectorLogin>;
export const VerifyRequest = z.object({
  code: z.string(),
}) satisfies Codec<connectorShapes.VerifyRequest>;
export const ConnectorsChannelRequest = z.object({
  channel: z.string(),
}) satisfies Codec<connectorShapes.ConnectorsChannelRequest>;
export const FactConnectorChanged = z.object({
  type: z.literal("connectorChanged"),
  at: z.number(),
  status: ConnectorStatus,
}) satisfies Codec<connectorShapes.FactConnectorChanged>;
export const ConnectorLoginInput = z.object({
  id: z.string(),
  force: z.exactOptional(z.boolean()),
  appId: z.exactOptional(z.string()),
  secret: z.exactOptional(z.string()),
}) satisfies Codec<connectorShapes.ConnectorLoginInput>;
export const ConnectorVerifyInput = z.object({
  id: z.string(),
  code: z.string(),
}) satisfies Codec<connectorShapes.ConnectorVerifyInput>;
export const ConnectorLogoutInput = z.object({
  id: z.string(),
}) satisfies Codec<connectorShapes.ConnectorLogoutInput>;
export const ConnectorChannelSetInput = z.object({
  id: z.string(),
  channel: z.string(),
}) satisfies Codec<connectorShapes.ConnectorChannelSetInput>;
export const CallState = z.enum(voiceShapes.CallStateValues) satisfies Codec<voiceShapes.CallState>;
export const Repo = z.object({
  path: z.string(),
  commits: z.number(),
}) satisfies Codec<repoShapes.Repo>;
export const CommitCount = z.object({
  total: z.number(),
  repos: z.array(Repo),
}) satisfies Codec<gameShapes.CommitCount>;
export const CronWhenDaily = z.object({
  kind: z.literal("daily"),
  time: z.string(),
}) satisfies Codec<cronShapes.CronWhenDaily>;
export const CronWhenEvery = z.object({
  kind: z.literal("every"),
  minutes: z.number(),
}) satisfies Codec<cronShapes.CronWhenEvery>;
export const CronWhenExpr = z.object({
  kind: z.literal("cron"),
  expr: z.string(),
}) satisfies Codec<cronShapes.CronWhenExpr>;
export const CronWhenOnce = z.object({
  kind: z.literal("once"),
  at: z.number(),
}) satisfies Codec<cronShapes.CronWhenOnce>;
export const CronWhenWeekly = z.object({
  kind: z.literal("weekly"),
  days: z.array(z.number()),
  time: z.string(),
}) satisfies Codec<cronShapes.CronWhenWeekly>;
export const CronWhen = z.discriminatedUnion("kind", [CronWhenOnce, CronWhenEvery, CronWhenDaily, CronWhenWeekly, CronWhenExpr]) satisfies Codec<cronShapes.CronWhen>;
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
}) satisfies Codec<cronShapes.Cron>;
export const InboxFromOrchestrator = z.object({
  kind: z.literal("orchestrator"),
}) satisfies Codec<inboxShapes.InboxFromOrchestrator>;
export const InboxFromRuntime = z.object({
  kind: z.literal("runtime"),
}) satisfies Codec<inboxShapes.InboxFromRuntime>;
export const InboxFromSession = z.object({
  kind: z.literal("session"),
  id: SessionId,
  name: z.string(),
  agent: z.string(),
}) satisfies Codec<inboxShapes.InboxFromSession>;
export const InboxFrom = z.discriminatedUnion("kind", [InboxFromSession, InboxFromOrchestrator, InboxFromRuntime]) satisfies Codec<inboxShapes.InboxFrom>;
export const InboxKind = z.enum(inboxShapes.InboxKindValues) satisfies Codec<inboxShapes.InboxKind>;
export const InboxTargetChat = z.object({
  kind: z.literal("chat"),
  channel: z.string(),
}) satisfies Codec<inboxShapes.InboxTargetChat>;
export const InboxTargetIssue = z.object({
  kind: z.literal("issue"),
  id: IssueId,
}) satisfies Codec<inboxShapes.InboxTargetIssue>;
export const InboxTargetRuntime = z.object({
  kind: z.literal("runtime"),
  taskId: z.string(),
  sessionId: z.exactOptional(SessionId),
}) satisfies Codec<inboxShapes.InboxTargetRuntime>;
export const InboxTargetSession = z.object({
  kind: z.literal("session"),
  id: SessionId,
}) satisfies Codec<inboxShapes.InboxTargetSession>;
export const InboxTarget = z.discriminatedUnion("kind", [InboxTargetSession, InboxTargetIssue, InboxTargetChat, InboxTargetRuntime]) satisfies Codec<inboxShapes.InboxTarget>;
export const InboxWords = z.object({
  label: z.string(),
  title: z.string(),
  body: z.string(),
  tray: z.string(),
}) satisfies Codec<inboxShapes.InboxWords>;
export const InboxItem = z.object({
  id: z.string(),
  kind: InboxKind,
  from: InboxFrom,
  who: z.string(),
  text: z.string(),
  at: z.number(),
  target: InboxTarget,
  words: InboxWords,
}) satisfies Codec<inboxShapes.InboxItem>;
export const ActorRef = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("user"),
  id: z.string(),
}), z.object({
  kind: z.literal("agent"),
  id: z.string(),
})]) satisfies Codec<issueShapes.ActorRef>;
export const Execution = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("worker"),
  session: SessionId,
  startedAt: z.number(),
}), z.object({
  kind: z.literal("orchestrator"),
  session: z.string(),
  startedAt: z.number(),
})]) satisfies Codec<issueShapes.Execution>;
export const Assignment = z.object({
  id: z.string(),
  issue: IssueId,
  agent: z.string(),
  assignedAt: z.number(),
  endedAt: z.exactOptional(z.number()),
  executions: z.array(Execution),
}) satisfies Codec<issueShapes.Assignment>;
export const Conflict = z.object({
  base: z.string(),
  files: z.array(z.string()),
}) satisfies Codec<repoShapes.Conflict>;
export const CheckResult = z.enum(issueShapes.CheckResultValues) satisfies Codec<issueShapes.CheckResult>;
export const CriterionCheck = z.object({
  criterion: z.number(),
  result: CheckResult,
  proof: z.string(),
}) satisfies Codec<issueShapes.CriterionCheck>;
export const Deliverable = z.enum(issueShapes.DeliverableValues) satisfies Codec<issueShapes.Deliverable>;
export const ReviewRevision = z.object({
  baseCommit: z.string(),
  tree: z.string(),
}) satisfies Codec<repoShapes.ReviewRevision>;
export const CodeReview = z.object({
  at: z.number(),
  revision: ReviewRevision,
}) satisfies Codec<issueShapes.CodeReview>;
export const ProjectCheckStatus = z.enum(issueShapes.ProjectCheckStatusValues) satisfies Codec<issueShapes.ProjectCheckStatus>;
export const ProjectCheckReceipt = z.object({
  targetBranch: z.string(),
  targetCommit: z.string(),
  sourceTree: z.string(),
  candidateCommit: z.string(),
  candidateTree: z.string(),
  status: ProjectCheckStatus,
  command: z.exactOptional(z.string()),
  output: z.exactOptional(z.string()),
}) satisfies Codec<issueShapes.ProjectCheckReceipt>;
export const DeliveryEvidence = z.object({
  reviews: z.array(CodeReview),
  check: z.exactOptional(ProjectCheckReceipt),
  mergedCommit: z.exactOptional(z.string()),
}) satisfies Codec<issueShapes.DeliveryEvidence>;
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
})]) satisfies Codec<issueShapes.DeliveryReceipt>;
export const Finding = z.object({
  id: z.string(),
  text: z.string(),
  at: z.number(),
  resolved: z.boolean(),
}) satisfies Codec<issueShapes.Finding>;
export const IssueAnswer = z.object({
  conclusion: z.string(),
  evidence: z.array(z.string()),
  unsure: z.array(z.string()),
  next: z.array(z.string()),
}) satisfies Codec<sessionShapes.IssueAnswer>;
export const IssueCanceled = z.enum(issueShapes.IssueCanceledValues) satisfies Codec<issueShapes.IssueCanceled>;
export const IssueConstraints = z.object({
  check: z.exactOptional(z.string()),
  scope: z.array(z.string()),
  acceptance: z.boolean(),
}) satisfies Codec<issueShapes.IssueConstraints>;
export const IssueLastRun = z.object({
  startedAt: z.number(),
  endedAt: z.exactOptional(z.number()),
  outcome: z.exactOptional(Outcome),
}) satisfies Codec<issueShapes.IssueLastRun>;
export const HumanPauseSource = z.enum(issueShapes.HumanPauseSourceValues) satisfies Codec<issueShapes.HumanPauseSource>;
export const ResumeCondition = z.enum(issueShapes.ResumeConditionValues) satisfies Codec<issueShapes.ResumeCondition>;
export const HumanPause = z.object({
  source: HumanPauseSource,
  clearCondition: ResumeCondition,
  pausedAt: z.number(),
  sessionId: z.exactOptional(z.string()),
  note: z.exactOptional(z.string()),
}) satisfies Codec<issueShapes.HumanPause>;
export const MandateStrength = z.enum(issueShapes.MandateStrengthValues) satisfies Codec<issueShapes.MandateStrength>;
export const IssueMandate = z.object({
  originTriggerId: z.exactOptional(z.string()),
  strength: MandateStrength,
  maxBotReviewRounds: z.number(),
  autoSubmitPr: z.boolean(),
  pause: z.exactOptional(HumanPause),
}) satisfies Codec<issueShapes.IssueMandate>;
export const IssueMove = z.enum(issueShapes.IssueMoveValues) satisfies Codec<issueShapes.IssueMove>;
export const IssueStatus = z.enum(issueShapes.IssueStatusValues) satisfies Codec<issueShapes.IssueStatus>;
export const IssueMoveOption = z.object({
  to: IssueStatus,
  does: IssueMove,
}) satisfies Codec<issueShapes.IssueMoveOption>;
export const IssueRefining = z.object({
  session: SessionId,
  name: z.string(),
}) satisfies Codec<issueShapes.IssueRefining>;
export const IssueRelationKind = z.enum(issueShapes.IssueRelationKindValues) satisfies Codec<issueShapes.IssueRelationKind>;
export const IssueRelation = z.object({
  kind: IssueRelationKind,
  issue: IssueId,
}) satisfies Codec<issueShapes.IssueRelation>;
export const IssueAct = z.enum(issueShapes.IssueActValues) satisfies Codec<issueShapes.IssueAct>;
export const ActWords = z.enum(issueShapes.ActWordsValues) satisfies Codec<issueShapes.ActWords>;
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
})]) satisfies Codec<issueShapes.IssueAction>;
export const IssueStageKind = z.enum(issueShapes.IssueStageKindValues) satisfies Codec<issueShapes.IssueStageKind>;
export const StuckReason = z.enum(issueShapes.StuckReasonValues) satisfies Codec<issueShapes.StuckReason>;
export const IssueStage = z.object({
  state: IssueStageKind,
  since: z.exactOptional(z.number()),
  stuck: z.exactOptional(StuckReason),
  lead: z.exactOptional(IssueAct),
  acts: z.array(IssueAction),
}) satisfies Codec<issueShapes.IssueStage>;
export const Landing = z.enum(issueShapes.LandingValues) satisfies Codec<issueShapes.Landing>;
export const Priority = z.enum(issueShapes.PriorityValues) satisfies Codec<issueShapes.Priority>;
export const PullRequestState = z.enum(issueShapes.PullRequestStateValues) satisfies Codec<issueShapes.PullRequestState>;
export const PullRequest = z.object({
  url: z.string(),
  number: z.number(),
  state: PullRequestState,
}) satisfies Codec<issueShapes.PullRequest>;
export const Question = z.object({
  question: z.string(),
  options: z.array(z.string()),
}) satisfies Codec<issueShapes.Question>;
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
  criteria: z.array(z.string()),
  checks: z.array(CriterionCheck),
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
}) satisfies Codec<issueShapes.Issue>;
export const MachinePlatform = z.enum(machineShapes.MachinePlatformValues) satisfies Codec<machineShapes.MachinePlatform>;
export const MachineStatus = z.enum(machineShapes.MachineStatusValues) satisfies Codec<machineShapes.MachineStatus>;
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
}) satisfies Codec<sessionShapes.Machine>;
export const MediaAudioFormat = z.enum(mediaShapes.MediaAudioFormatValues) satisfies Codec<mediaShapes.MediaAudioFormat>;
export const MediaAudioMetadataSource = z.enum(mediaShapes.MediaAudioMetadataSourceValues) satisfies Codec<mediaShapes.MediaAudioMetadataSource>;
export const MediaAudioMetadata = z.object({
  source: MediaAudioMetadataSource,
  sampleRate: z.exactOptional(z.number()),
  duration: z.exactOptional(z.number()),
  channels: z.exactOptional(z.number()),
  bitDepth: z.exactOptional(z.number()),
}) satisfies Codec<mediaShapes.MediaAudioMetadata>;
export const MediaAudioSegment = z.object({
  speaker: z.string(),
  text: z.string(),
  start: z.number(),
  end: z.number(),
}) satisfies Codec<mediaShapes.MediaAudioSegment>;
export const MediaAudioVoice = z.object({
  id: z.string(),
  name: z.string(),
  createdAtSeconds: z.number(),
}) satisfies Codec<mediaShapes.MediaAudioVoice>;
export const MediaAudioResult = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("clone"),
  voice: MediaAudioVoice,
}), z.object({
  kind: z.literal("transcription"),
  text: z.string(),
  segments: z.array(MediaAudioSegment),
})]) satisfies Codec<mediaShapes.MediaAudioResult>;
export const MediaAudioUsage = z.object({
  inputCharacters: z.exactOptional(z.number()),
  promptTokens: z.exactOptional(z.number()),
  completionTokens: z.exactOptional(z.number()),
  totalTokens: z.exactOptional(z.number()),
  inputAudioSeconds: z.exactOptional(z.number()),
}) satisfies Codec<mediaShapes.MediaAudioUsage>;
export const MediaCloneRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  input: z.string(),
  name: z.exactOptional(z.string()),
  consent: z.literal(true),
}) satisfies Codec<mediaShapes.MediaCloneRequest>;
export const MediaInputKind = z.enum(mediaShapes.MediaInputKindValues) satisfies Codec<mediaShapes.MediaInputKind>;
export const MediaInputReference = z.object({
  id: z.string(),
  kind: MediaInputKind,
  name: z.string(),
  mime: z.string(),
  size: z.number(),
  hash: z.string(),
}) satisfies Codec<mediaShapes.MediaInputReference>;
export const MediaPhase = z.enum(mediaShapes.MediaPhaseValues) satisfies Codec<mediaShapes.MediaPhase>;
export const MediaSource = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("user"),
}), z.object({
  kind: z.literal("orchestrator"),
  agent: z.string(),
  channel: z.string(),
})]) satisfies Codec<mediaShapes.MediaSource>;
export const MediaSpeakersRequestSegments = z.object({
  speaker: z.string(),
  text: z.string(),
}) satisfies Codec<mediaShapes.MediaSpeakersRequestSegments>;
export const MediaSpeakersRequestSpeakers = z.object({
  id: z.string(),
  voice: z.string(),
}) satisfies Codec<mediaShapes.MediaSpeakersRequestSpeakers>;
export const MediaSpeakersRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  speakers: z.array(MediaSpeakersRequestSpeakers),
  segments: z.array(MediaSpeakersRequestSegments),
  format: MediaAudioFormat,
}) satisfies Codec<mediaShapes.MediaSpeakersRequest>;
export const MediaTranscriptionRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  input: z.string(),
  allowUpload: z.literal(true),
  diarize: z.exactOptional(z.boolean()),
  keyterms: z.exactOptional(z.array(z.string())),
  streaming: z.exactOptional(z.boolean()),
}) satisfies Codec<mediaShapes.MediaTranscriptionRequest>;
export const MediaVoiceDesignRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
  text: z.string(),
  instruction: z.string(),
  format: MediaAudioFormat,
}) satisfies Codec<mediaShapes.MediaVoiceDesignRequest>;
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
})]) satisfies Codec<mediaShapes.MediaAudioJob>;
export const MediaImageJobKind = z.enum(mediaShapes.MediaImageJobKindValues) satisfies Codec<mediaShapes.MediaImageJobKind>;
export const MediaImageUsage = z.object({
  images: z.number(),
  width: z.number(),
  height: z.number(),
}) satisfies Codec<mediaShapes.MediaImageUsage>;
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
}) satisfies Codec<mediaShapes.MediaImageJob>;
export const MediaSpeechJobKind = z.enum(mediaShapes.MediaSpeechJobKindValues) satisfies Codec<mediaShapes.MediaSpeechJobKind>;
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
}) satisfies Codec<mediaShapes.MediaSpeechJob>;
export const MediaCleanup = z.enum(mediaShapes.MediaCleanupValues) satisfies Codec<mediaShapes.MediaCleanup>;
export const MediaUnderstandingAuthorization = z.object({
  channel: z.string(),
  expiresAt: z.number(),
}) satisfies Codec<mediaShapes.MediaUnderstandingAuthorization>;
export const MediaUnderstandingJobKind = z.enum(mediaShapes.MediaUnderstandingJobKindValues) satisfies Codec<mediaShapes.MediaUnderstandingJobKind>;
export const MediaUnderstandingPhase = z.enum(mediaShapes.MediaUnderstandingPhaseValues) satisfies Codec<mediaShapes.MediaUnderstandingPhase>;
export const MediaUnderstandingResultIncompleteReason = z.enum(mediaShapes.MediaUnderstandingResultIncompleteReasonValues) satisfies Codec<mediaShapes.MediaUnderstandingResultIncompleteReason>;
export const MediaUnderstandingResultUsage = z.object({
  inputTokens: z.number(),
  outputTokens: z.number(),
  totalTokens: z.number(),
}) satisfies Codec<mediaShapes.MediaUnderstandingResultUsage>;
export const MediaUnderstandingStatus = z.enum(mediaShapes.MediaUnderstandingStatusValues) satisfies Codec<mediaShapes.MediaUnderstandingStatus>;
export const MediaUnderstandingResult = z.object({
  model: z.string(),
  text: z.string(),
  status: MediaUnderstandingStatus,
  incompleteReason: MediaUnderstandingResultIncompleteReason.nullable(),
  usage: MediaUnderstandingResultUsage,
}) satisfies Codec<mediaShapes.MediaUnderstandingResult>;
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
}) satisfies Codec<mediaShapes.MediaUnderstandingJob>;
export const MediaJob = z.union([MediaImageJob, MediaUnderstandingJob, MediaSpeechJob, MediaAudioJob]) satisfies Codec<mediaShapes.MediaJob>;
export const AgentTally = z.object({
  hired: z.number(),
  harvested: z.number(),
  failed: z.number(),
}) satisfies Codec<gameShapes.AgentTally>;
export const DailyTaskKind = z.enum(gameShapes.DailyTaskKindValues) satisfies Codec<gameShapes.DailyTaskKind>;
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
}) satisfies Codec<gameShapes.DailyTask>;
export const DailyTaskBoard = z.object({
  day: z.string(),
  tasks: z.array(DailyTask),
  settledCoinsToday: z.number(),
}) satisfies Codec<gameShapes.DailyTaskBoard>;
export const ProgressTitle = z.object({
  id: z.string(),
  tier: z.number(),
}) satisfies Codec<gameShapes.ProgressTitle>;
export const Unlock = z.object({
  id: z.string(),
  tier: z.number(),
  at: z.number(),
}) satisfies Codec<gameShapes.Unlock>;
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
}) satisfies Codec<gameShapes.Progress>;
export const ContextRef = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("channel"),
  id: z.string(),
}), z.object({
  kind: z.literal("note"),
  id: NoteId,
})]) satisfies Codec<sessionShapes.ContextRef>;
export const SessionPermissionMode = z.enum(sessionShapes.SessionPermissionModeValues) satisfies Codec<sessionShapes.SessionPermissionMode>;
export const ExecutionPolicy = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("directCwd"),
  repo: z.exactOptional(z.string()),
  permissionMode: SessionPermissionMode,
}), z.object({
  kind: z.literal("sandboxDir"),
})]) satisfies Codec<sessionShapes.ExecutionPolicy>;
export const LastRun = z.object({
  needsReconciliation: z.exactOptional(z.boolean()),
  outcome: Outcome,
  summary: z.string(),
  at: z.number(),
  spent: z.exactOptional(Spent),
  answer: z.exactOptional(IssueAnswer),
}) satisfies Codec<sessionShapes.LastRun>;
export const SessionClose = z.enum(sessionShapes.SessionCloseValues) satisfies Codec<sessionShapes.SessionClose>;
export const PhaseClosed = z.object({
  _tag: z.literal("closed"),
  at: z.number(),
  closed: SessionClose,
}) satisfies Codec<sessionShapes.PhaseClosed>;
export const PhaseDone = z.object({
  _tag: z.literal("done"),
}) satisfies Codec<sessionShapes.PhaseDone>;
export const PhaseFailed = z.object({
  _tag: z.literal("failed"),
}) satisfies Codec<sessionShapes.PhaseFailed>;
export const PhaseResting = z.object({
  _tag: z.literal("resting"),
}) satisfies Codec<sessionShapes.PhaseResting>;
export const SessionAction = z.enum(sessionShapes.SessionActionValues) satisfies Codec<sessionShapes.SessionAction>;
export const Doing = z.object({
  action: SessionAction,
  label: z.string(),
}) satisfies Codec<sessionShapes.Doing>;
export const PhaseWorking = z.object({
  _tag: z.literal("working"),
  since: z.number(),
  quietSince: z.exactOptional(z.number()),
  retry: z.exactOptional(Retry),
  doing: Doing,
}) satisfies Codec<sessionShapes.PhaseWorking>;
export const Phase = z.discriminatedUnion("_tag", [PhaseWorking, PhaseDone, PhaseFailed, PhaseResting, PhaseClosed]) satisfies Codec<sessionShapes.Phase>;
export const SessionController = z.enum(sessionShapes.SessionControllerValues) satisfies Codec<sessionShapes.SessionController>;
export const SubagentStatus = z.enum(sessionShapes.SubagentStatusValues) satisfies Codec<sessionShapes.SubagentStatus>;
export const SubagentStepStatus = z.enum(sessionShapes.SubagentStepStatusValues) satisfies Codec<sessionShapes.SubagentStepStatus>;
export const SubagentStep = z.object({
  step: z.string(),
  status: SubagentStepStatus,
}) satisfies Codec<sessionShapes.SubagentStep>;
export const ToolAction = z.enum(sessionShapes.ToolActionValues) satisfies Codec<sessionShapes.ToolAction>;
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
}) satisfies Codec<sessionShapes.SubagentThread>;
export const SubagentWait = z.object({
  threadId: z.string(),
  callId: z.string(),
  targets: z.array(z.string()),
}) satisfies Codec<sessionShapes.SubagentWait>;
export const SessionSubagents = z.object({
  run: z.string(),
  rootThreadId: z.string(),
  disconnectedAt: z.exactOptional(z.number()),
  threads: z.array(SubagentThread),
  waits: z.array(SubagentWait),
}) satisfies Codec<sessionShapes.SessionSubagents>;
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
}) satisfies Codec<sessionShapes.SessionTelemetry>;
export const ToolConnectionStatus = z.enum(sessionShapes.ToolConnectionStatusValues) satisfies Codec<sessionShapes.ToolConnectionStatus>;
export const ToolConnection = z.object({
  server: z.string(),
  status: ToolConnectionStatus,
  reason: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.ToolConnection>;
export const Session = z.object({
  id: SessionId,
  controller: SessionController,
  role: z.exactOptional(AgentRole),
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
}) satisfies Codec<sessionShapes.Session>;
export const PlayAction = z.object({
  at: z.number(),
  action: SessionAction,
  label: z.string(),
}) satisfies Codec<gameShapes.PlayAction>;
export const SessionPlay = z.object({
  station: z.number(),
  toolsThisRun: z.number(),
  counts: z.record(z.string(), z.number()),
  files: z.array(z.string()),
  commands: z.array(z.string()),
  runStartedAt: z.exactOptional(z.number()),
  history: z.array(PlayAction),
}) satisfies Codec<gameShapes.SessionPlay>;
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
}) satisfies Codec<coreShapes.SpaceState>;
export const SliceKind = z.enum(coreShapes.SliceKindValues) satisfies Codec<coreShapes.SliceKind>;
export const NoticeLevel = z.enum(coreShapes.NoticeLevelValues) satisfies Codec<coreShapes.NoticeLevel>;
export const BoardCardPreview = z.object({
  attachmentId: z.exactOptional(z.string()),
  url: z.exactOptional(z.string()),
  isCompare: z.boolean(),
}) satisfies Codec<issueShapes.BoardCardPreview>;
export const IssueCardKind = z.enum(issueShapes.IssueCardKindValues) satisfies Codec<issueShapes.IssueCardKind>;
export const IssueLane = z.enum(issueShapes.IssueLaneValues) satisfies Codec<issueShapes.IssueLane>;
export const IssuePromptKind = z.enum(issueShapes.IssuePromptKindValues) satisfies Codec<issueShapes.IssuePromptKind>;
export const IssueScheduleSpan = z.object({
  startMs: z.number(),
  endMs: z.number(),
  durationDays: z.number(),
  hasExplicitStart: z.boolean(),
  hasExplicitDue: z.boolean(),
  rolledUp: z.boolean(),
  overdue: z.boolean(),
}) satisfies Codec<issueShapes.IssueScheduleSpan>;
export const BoardIssueSummary = z.object({
  lane: IssueLane,
  cardKind: IssueCardKind,
  familyDone: z.number(),
  familyTotal: z.number(),
  prompt: z.exactOptional(IssuePromptKind),
  preview: z.exactOptional(BoardCardPreview),
  schedule: z.exactOptional(IssueScheduleSpan),
}) satisfies Codec<issueShapes.BoardIssueSummary>;
export const BoardLaneCounts = z.object({
  backlog: z.number(),
  todo: z.number(),
  inProgress: z.number(),
  inReview: z.number(),
  done: z.number(),
  canceled: z.number(),
}) satisfies Codec<issueShapes.BoardLaneCounts>;
export const BoardScheduleEntry = z.object({
  issueId: IssueId,
  span: IssueScheduleSpan,
  depth: z.number(),
  isParent: z.boolean(),
  childCount: z.number(),
}) satisfies Codec<issueShapes.BoardScheduleEntry>;
export const BoardSchedule = z.object({
  todayDayMs: z.number(),
  scheduled: z.array(BoardScheduleEntry),
  unscheduledIds: z.array(IssueId),
}) satisfies Codec<issueShapes.BoardSchedule>;
export const BoardSummary = z.object({
  laneCounts: BoardLaneCounts,
  runningSlots: z.number(),
  maxRunning: z.number(),
  byIssue: z.record(z.string(), BoardIssueSummary),
  schedule: z.exactOptional(BoardSchedule),
}) satisfies Codec<issueShapes.BoardSummary>;
export const RepoHealthReason = z.enum(repoShapes.RepoHealthReasonValues) satisfies Codec<repoShapes.RepoHealthReason>;
export const RepoHealthStatus = z.enum(repoShapes.RepoHealthStatusValues) satisfies Codec<repoShapes.RepoHealthStatus>;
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
}) satisfies Codec<repoShapes.RepoHealth>;
export const BoardSlice = z.object({
  seq: z.number(),
  issues: z.array(Issue),
  boardSummary: z.exactOptional(BoardSummary),
  commits: z.exactOptional(CommitCount),
  repoHealth: z.exactOptional(z.array(RepoHealth)),
}) satisfies Codec<coreShapes.BoardSlice>;
export const DoingView = z.object({
  action: SessionAction,
  label: z.string(),
  actionText: z.string(),
}) satisfies Codec<sessionShapes.DoingView>;
export const PhaseWorkingView = z.object({
  _tag: z.literal("working"),
  since: z.number(),
  quietSince: z.exactOptional(z.number()),
  retry: z.exactOptional(Retry),
  doing: DoingView,
}) satisfies Codec<sessionShapes.PhaseWorkingView>;
export const PhaseView = z.discriminatedUnion("_tag", [PhaseWorkingView, PhaseDone, PhaseFailed, PhaseResting, PhaseClosed]) satisfies Codec<sessionShapes.PhaseView>;
export const SessionView = z.object({
  id: SessionId,
  controller: SessionController,
  role: z.exactOptional(AgentRole),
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
}) satisfies Codec<sessionShapes.SessionView>;
export const SessionsSlice = z.object({
  seq: z.number(),
  sessions: z.array(SessionView),
  machines: z.array(Machine),
}) satisfies Codec<coreShapes.SessionsSlice>;
export const CollabSlice = z.object({
  seq: z.number(),
  chat: z.exactOptional(Chat),
  channelSummary: z.exactOptional(ChannelSummary),
  connectors: z.array(ConnectorStatus),
}) satisfies Codec<coreShapes.CollabSlice>;
export const InboxSlice = z.object({
  seq: z.number(),
  items: z.array(InboxItem),
  call: CallState,
  callReason: z.string(),
}) satisfies Codec<coreShapes.InboxSlice>;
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
}) satisfies Codec<cronShapes.CronView>;
export const MediaSummary = z.object({
  activeCount: z.number(),
  activeIds: z.array(z.string()),
}) satisfies Codec<mediaShapes.MediaSummary>;
export const OpsSlice = z.object({
  seq: z.number(),
  crons: z.array(CronView),
  media: z.exactOptional(z.array(MediaJob)),
  mediaSummary: z.exactOptional(MediaSummary),
}) satisfies Codec<coreShapes.OpsSlice>;
export const FarmLevel = z.object({
  level: z.number(),
  xp: z.number(),
  need: z.number(),
}) satisfies Codec<gameShapes.FarmLevel>;
export const BadgeTone = z.enum(gameShapes.BadgeToneValues) satisfies Codec<gameShapes.BadgeTone>;
export const Badge = z.object({
  text: z.string(),
  tone: BadgeTone,
}) satisfies Codec<gameShapes.Badge>;
export const Crop = z.enum(gameShapes.CropValues) satisfies Codec<gameShapes.Crop>;
export const PlotView = z.object({
  crop: Crop,
  badge: z.exactOptional(Badge),
}) satisfies Codec<gameShapes.PlotView>;
export const PlayActionView = z.object({
  at: z.number(),
  action: SessionAction,
  label: z.string(),
  actionText: z.string(),
}) satisfies Codec<gameShapes.PlayActionView>;
export const SessionPlayView = z.object({
  station: z.number(),
  toolsThisRun: z.number(),
  counts: z.record(z.string(), z.number()),
  files: z.array(z.string()),
  commands: z.array(z.string()),
  runStartedAt: z.exactOptional(z.number()),
  history: z.array(PlayActionView),
}) satisfies Codec<gameShapes.SessionPlayView>;
export const YardDecoration = z.object({
  id: z.string(),
  asset: z.string(),
  title: z.string(),
  x: z.number(),
  z: z.number(),
  yawDeg: z.number(),
  scale: z.number(),
}) satisfies Codec<gameShapes.YardDecoration>;
export const FarmView = z.object({
  level: FarmLevel,
  plots: z.record(z.string(), PlotView),
  plays: z.record(z.string(), SessionPlayView),
  decorations: z.exactOptional(z.array(YardDecoration)),
}) satisfies Codec<gameShapes.FarmView>;
export const GameEffectAchievement = z.object({
  kind: z.literal("achievement"),
  achievement: z.string(),
  tier: z.number(),
  title: z.string(),
  reached: z.string(),
  detail: z.string(),
  coins: z.number(),
  oneOff: z.boolean(),
}) satisfies Codec<gameShapes.GameEffectAchievement>;
export const GameEffectLevelUp = z.object({
  kind: z.literal("levelUp"),
  level: z.number(),
}) satisfies Codec<gameShapes.GameEffectLevelUp>;
export const GameEffectPenalty = z.object({
  kind: z.literal("penalty"),
  sessionId: SessionId,
}) satisfies Codec<gameShapes.GameEffectPenalty>;
export const GameEffectReward = z.object({
  kind: z.literal("reward"),
  sessionId: z.exactOptional(SessionId),
  coins: z.number(),
  streak: z.number(),
}) satisfies Codec<gameShapes.GameEffectReward>;
export const GameEffect = z.discriminatedUnion("kind", [GameEffectReward, GameEffectPenalty, GameEffectLevelUp, GameEffectAchievement]) satisfies Codec<gameShapes.GameEffect>;
export const FarmFrame = z.object({
  seq: z.number(),
  view: FarmView,
  progress: z.exactOptional(Progress),
  effects: z.array(GameEffect),
}) satisfies Codec<gameShapes.FarmFrame>;
export const SliceBundle = z.object({
  seq: z.number(),
  board: BoardSlice,
  sessions: SessionsSlice,
  collab: CollabSlice,
  inbox: InboxSlice,
  ops: OpsSlice,
  farm: FarmFrame,
}) satisfies Codec<coreShapes.SliceBundle>;
export const Health = z.object({
  ok: z.boolean(),
  version: z.string(),
}) satisfies Codec<coreShapes.Health>;
export const FactCallChanged = z.object({
  type: z.literal("callChanged"),
  at: z.number(),
  state: CallState,
  reason: z.string(),
}) satisfies Codec<voiceShapes.FactCallChanged>;
export const FactCronChanged = z.object({
  type: z.literal("cronChanged"),
  at: z.number(),
  cron: Cron,
}) satisfies Codec<cronShapes.FactCronChanged>;
export const FactCronRemoved = z.object({
  type: z.literal("cronRemoved"),
  at: z.number(),
  id: z.string(),
}) satisfies Codec<cronShapes.FactCronRemoved>;
export const FactIssueChanged = z.object({
  type: z.literal("issueChanged"),
  at: z.number(),
  issue: Issue,
}) satisfies Codec<issueShapes.FactIssueChanged>;
export const FactIssueRemoved = z.object({
  type: z.literal("issueRemoved"),
  at: z.number(),
  id: IssueId,
}) satisfies Codec<issueShapes.FactIssueRemoved>;
export const FactMachineChanged = z.object({
  type: z.literal("machineChanged"),
  at: z.number(),
  machine: Machine,
}) satisfies Codec<sessionShapes.FactMachineChanged>;
export const FactMachineRemoved = z.object({
  type: z.literal("machineRemoved"),
  at: z.number(),
  id: z.string(),
}) satisfies Codec<sessionShapes.FactMachineRemoved>;
export const FactMediaChanged = z.object({
  type: z.literal("mediaChanged"),
  at: z.number(),
  jobs: z.array(MediaJob),
}) satisfies Codec<mediaShapes.FactMediaChanged>;
export const FactProgressChangedStation = z.object({
  id: SessionId,
  station: z.number(),
}) satisfies Codec<gameShapes.FactProgressChangedStation>;
export const ProgressNews = z.object({
  coins: z.exactOptional(z.number()),
  session: z.exactOptional(SessionId),
  unlocked: z.array(Unlock),
}) satisfies Codec<gameShapes.ProgressNews>;
export const FactProgressChanged = z.object({
  type: z.literal("progressChanged"),
  at: z.number(),
  progress: z.exactOptional(Progress),
  news: z.exactOptional(ProgressNews),
  commits: z.exactOptional(CommitCount),
  station: z.exactOptional(FactProgressChangedStation),
}) satisfies Codec<gameShapes.FactProgressChanged>;
export const FactRuntimeInboxChanged = z.object({
  type: z.literal("runtimeInboxChanged"),
  at: z.number(),
  items: z.array(InboxItem),
}) satisfies Codec<inboxShapes.FactRuntimeInboxChanged>;
export const FactSessionChanged = z.object({
  type: z.literal("sessionChanged"),
  at: z.number(),
  session: Session,
}) satisfies Codec<sessionShapes.FactSessionChanged>;
export const FactSessionLeft = z.object({
  type: z.literal("sessionLeft"),
  at: z.number(),
  id: SessionId,
  closed: z.exactOptional(SessionClose),
  merged: z.exactOptional(z.number()),
}) satisfies Codec<sessionShapes.FactSessionLeft>;
export const FactSessionPhaseChanged = z.object({
  type: z.literal("sessionPhaseChanged"),
  at: z.number(),
  id: SessionId,
  phase: Phase,
  channel: z.exactOptional(z.string()),
  spent: z.exactOptional(Spent),
  brief: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.FactSessionPhaseChanged>;
export const PhaseRestingOnly = PhaseResting satisfies Codec<sessionShapes.PhaseRestingOnly>;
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
  checks: z.array(CriterionCheck),
  answer: z.exactOptional(IssueAnswer),
}) satisfies Codec<issueShapes.FactSessionReported>;
export const FactSessionSubagentsChanged = z.object({
  type: z.literal("sessionSubagentsChanged"),
  at: z.number(),
  id: SessionId,
  subagents: z.exactOptional(SessionSubagents),
}) satisfies Codec<sessionShapes.FactSessionSubagentsChanged>;
export const FactSessionToolChanged = z.object({
  type: z.literal("sessionToolChanged"),
  at: z.number(),
  id: SessionId,
  connection: ToolConnection,
}) satisfies Codec<sessionShapes.FactSessionToolChanged>;
export const FactSessionToolsReset = z.object({
  type: z.literal("sessionToolsReset"),
  at: z.number(),
  id: SessionId,
}) satisfies Codec<sessionShapes.FactSessionToolsReset>;
export const Fact = z.discriminatedUnion("type", [FactCallChanged, FactSessionToolChanged, FactSessionToolsReset, FactSessionSubagentsChanged, FactSessionPhaseChanged, FactMessageChanged, FactChannelChanged, FactUserMentionsChanged, FactSessionChanged, FactSessionReported, FactSessionLeft, FactProgressChanged, FactIssueChanged, FactIssueRemoved, FactChannelRemoved, FactCronChanged, FactCronRemoved, FactConnectorChanged, FactMachineChanged, FactMachineRemoved, FactMediaChanged, FactRuntimeInboxChanged]) satisfies Codec<coreShapes.Fact>;
export const EventTokens = z.object({
  input: z.number(),
  cacheRead: z.number(),
  output: z.number(),
  cacheWrite: z.exactOptional(z.number()),
  reasoning: z.exactOptional(z.number()),
  contextUsed: z.exactOptional(z.number()),
  contextWindow: z.exactOptional(z.number()),
}) satisfies Codec<sessionShapes.EventTokens>;
export const SessionEventType = z.enum(sessionShapes.SessionEventTypeValues) satisfies Codec<sessionShapes.SessionEventType>;
export const SessionInteractionOption = z.object({
  id: z.string(),
  label: z.string(),
  description: z.exactOptional(z.string()),
  warning: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.SessionInteractionOption>;
export const SessionInteractionRequest = z.object({
  requestId: z.string(),
  question: z.string(),
  options: z.array(SessionInteractionOption),
  allowCustom: z.boolean(),
}) satisfies Codec<sessionShapes.SessionInteractionRequest>;
export const SessionInteractionResolution = z.object({
  requestId: z.string(),
  accepted: z.boolean(),
  choice: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.SessionInteractionResolution>;
export const SessionPermissionRequest = z.object({
  requestId: z.string(),
  tool: z.string(),
  summary: z.string(),
  input: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.SessionPermissionRequest>;
export const SessionEvent = z.object({
  seq: z.number(),
  revision: z.number(),
  time: z.number(),
  type: SessionEventType,
  run: z.exactOptional(z.string()),
  call: z.exactOptional(z.number()),
  under: z.exactOptional(z.number()),
  threadId: z.exactOptional(z.string()),
  text: z.string(),
  action: z.exactOptional(ToolAction),
  actionText: z.exactOptional(z.string()),
  tool: z.exactOptional(z.string()),
  input: z.exactOptional(z.string()),
  output: z.exactOptional(z.string()),
  ok: z.exactOptional(z.boolean()),
  tokens: z.exactOptional(EventTokens),
  connection: z.exactOptional(ToolConnection),
  permission: z.exactOptional(SessionPermissionRequest),
  interaction: z.exactOptional(SessionInteractionRequest),
  interactionResolution: z.exactOptional(SessionInteractionResolution),
}) satisfies Codec<sessionShapes.SessionEvent>;
export const LiveEventSession = z.object({
  type: z.literal("event"),
  at: z.number(),
  id: SessionId,
  activity: SessionEvent,
}) satisfies Codec<coreShapes.LiveEventSession>;
export const LiveEventNotice = z.object({
  type: z.literal("notice"),
  at: z.number(),
  level: NoticeLevel,
  text: z.string(),
}) satisfies Codec<coreShapes.LiveEventNotice>;
export const Balance = z.object({
  currency: z.string(),
  amount: z.number(),
}) satisfies Codec<runtimeShapes.Balance>;
export const AccountUsageBalance = z.object({
  status: z.literal("balance"),
  provider: z.string(),
  available: z.boolean(),
  balances: z.array(Balance),
}) satisfies Codec<runtimeShapes.AccountUsageBalance>;
export const AccountUsageLoginRequired = z.object({
  status: z.literal("login_required"),
}) satisfies Codec<runtimeShapes.AccountUsageLoginRequired>;
export const UsageWindow = z.object({
  label: z.string(),
  usedPercent: z.number(),
  resetsAt: z.number().nullable(),
}) satisfies Codec<runtimeShapes.UsageWindow>;
export const AccountUsageOk = z.object({
  status: z.literal("ok"),
  subscription: z.string().nullable(),
  windows: z.array(UsageWindow),
}) satisfies Codec<runtimeShapes.AccountUsageOk>;
export const AccountUsageUnavailable = z.object({
  status: z.literal("unavailable"),
  reason: z.string(),
}) satisfies Codec<runtimeShapes.AccountUsageUnavailable>;
export const AccountUsage = z.discriminatedUnion("status", [AccountUsageOk, AccountUsageBalance, AccountUsageLoginRequired, AccountUsageUnavailable]) satisfies Codec<runtimeShapes.AccountUsage>;
export const Via = z.enum(runtimeShapes.ViaValues) satisfies Codec<runtimeShapes.Via>;
export const InstallationAvailable = z.object({
  status: z.literal("available"),
  via: Via,
  command: z.string(),
  version: z.string().nullable(),
}) satisfies Codec<runtimeShapes.InstallationAvailable>;
export const InstallationChecking = z.object({
  status: z.literal("checking"),
}) satisfies Codec<runtimeShapes.InstallationChecking>;
export const InstallationNotFound = z.object({
  status: z.literal("not_found"),
}) satisfies Codec<runtimeShapes.InstallationNotFound>;
export const InstallationUnsupported = z.object({
  status: z.literal("unsupported"),
  reason: z.string(),
  signInCommand: z.exactOptional(z.string()),
}) satisfies Codec<runtimeShapes.InstallationUnsupported>;
export const Installation = z.discriminatedUnion("status", [InstallationAvailable, InstallationNotFound, InstallationChecking, InstallationUnsupported]) satisfies Codec<runtimeShapes.Installation>;
export const InventoryEntry = z.object({
  name: z.string(),
  description: z.string(),
  source: z.string(),
  enabled: z.boolean(),
}) satisfies Codec<runtimeShapes.InventoryEntry>;
export const ModelEntry = z.object({
  id: z.string(),
  name: z.string(),
  effortLevels: z.array(z.string()),
  defaultEffort: z.exactOptional(z.string()),
  isDefault: z.boolean(),
}) satisfies Codec<runtimeShapes.ModelEntry>;
export const RuntimePreset = z.object({
  id: z.string(),
  label: z.string(),
  blurb: z.string(),
  look: Look,
}) satisfies Codec<runtimeShapes.RuntimePreset>;
export const RuntimeQuota = z.object({
  left: z.exactOptional(z.number()),
  text: z.string(),
}) satisfies Codec<runtimeShapes.RuntimeQuota>;
export const RuntimeSettings = z.object({
  enabled: z.boolean(),
  binPath: z.string(),
  defaultModel: z.string(),
  defaultEffort: z.string(),
  env: z.record(z.string(), z.string()),
  dailyBudget: z.exactOptional(z.number()),
  maxWorking: z.exactOptional(z.number()),
}) satisfies Codec<runtimeShapes.RuntimeSettings>;
export const RuntimeCapability = z.enum(runtimeShapes.RuntimeCapabilityValues) satisfies Codec<runtimeShapes.RuntimeCapability>;
export const RuntimeSupport = z.object({
  steer: z.boolean(),
  refused: z.record(z.string(), z.string()),
  capabilities: z.array(RuntimeCapability),
  inProcess: z.boolean(),
  inSessionConfig: z.exactOptional(z.boolean()),
}) satisfies Codec<runtimeShapes.RuntimeSupport>;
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
}) satisfies Codec<runtimeShapes.RuntimeInfo>;
export const LiveEventRuntime = z.object({
  type: z.literal("runtime"),
  at: z.number(),
  info: RuntimeInfo,
}) satisfies Codec<coreShapes.LiveEventRuntime>;
export const LiveEvent = z.discriminatedUnion("type", [LiveEventSession, LiveEventNotice, LiveEventRuntime]) satisfies Codec<coreShapes.LiveEvent>;
export const ChannelFollowPayload = z.object({
  id: z.string(),
  after: z.number(),
}) satisfies Codec<coreShapes.ChannelFollowPayload>;
export const ChannelReportsPayload = z.object({
  after: z.exactOptional(z.string()),
}) satisfies Codec<coreShapes.ChannelReportsPayload>;
export const RetroWindow = z.enum(coreShapes.RetroWindowValues) satisfies Codec<coreShapes.RetroWindow>;
export const IssueRetroGetInput = z.object({
  window: z.exactOptional(RetroWindow),
}) satisfies Codec<coreShapes.IssueRetroGetInput>;
export const RetroDurationStats = z.object({
  sampleCount: z.number(),
  medianMs: z.exactOptional(z.number()),
  p90Ms: z.exactOptional(z.number()),
}) satisfies Codec<coreShapes.RetroDurationStats>;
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
}) satisfies Codec<coreShapes.RetroOverdueItem>;
export const RetroReworkItem = z.object({
  id: IssueId,
  number: z.number(),
  title: z.string(),
  status: IssueStatus,
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  findingsCount: z.number(),
  unresolvedCount: z.number(),
}) satisfies Codec<coreShapes.RetroReworkItem>;
export const RetroBreakdownBucket = z.object({
  key: z.string(),
  totalCount: z.number(),
  completedCount: z.number(),
  canceledCount: z.number(),
  overdueCount: z.number(),
  reworkCount: z.number(),
  medianCycleMs: z.exactOptional(z.number()),
}) satisfies Codec<coreShapes.RetroBreakdownBucket>;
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
}) satisfies Codec<coreShapes.IssueRetroReport>;
export const CronRequest = z.object({
  name: z.string(),
  text: z.string(),
  channel: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  when: CronWhen,
  tz: z.exactOptional(z.string()),
}) satisfies Codec<cronShapes.CronRequest>;
export const CronUpdate = z.object({
  enabled: z.exactOptional(z.boolean()),
}) satisfies Codec<cronShapes.CronUpdate>;
export const CronUpdateInput = z.object({
  id: z.string(),
  enabled: z.exactOptional(z.boolean()),
}) satisfies Codec<cronShapes.CronUpdateInput>;
export const CronDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<cronShapes.CronDeleteInput>;
export const DebugTimelineLane = z.enum(debugShapes.DebugTimelineLaneValues) satisfies Codec<debugShapes.DebugTimelineLane>;
export const DebugTimelineEvent = z.object({
  id: z.number(),
  time: z.number(),
  lane: DebugTimelineLane,
  kind: z.string(),
  traceId: z.exactOptional(z.number()),
  durationUs: z.exactOptional(z.number()),
  summary: z.string(),
  detail: z.exactOptional(z.unknown()),
  slow: z.exactOptional(z.boolean()),
}) satisfies Codec<debugShapes.DebugTimelineEvent>;
export const DebugTimelineQuery = z.object({
  lane: z.exactOptional(DebugTimelineLane),
  afterId: z.exactOptional(z.number()),
  limit: z.exactOptional(z.number()),
  search: z.exactOptional(z.string()),
}) satisfies Codec<debugShapes.DebugTimelineQuery>;
export const DebugTimelinePage = z.object({
  events: z.array(DebugTimelineEvent),
  latestId: z.number(),
  dropped: z.number(),
}) satisfies Codec<debugShapes.DebugTimelinePage>;
export const DebugTrajectoryKind = z.enum(debugShapes.DebugTrajectoryKindValues) satisfies Codec<debugShapes.DebugTrajectoryKind>;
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
}) satisfies Codec<debugShapes.DebugTrajectorySummary>;
export const DebugTrajectoryRawEntry = z.object({
  seq: z.number(),
  time: z.number(),
  kind: z.string(),
  frameType: z.exactOptional(z.string()),
  agentPath: z.array(z.string()),
  traceId: z.exactOptional(z.number()),
  summary: z.string(),
  payload: z.exactOptional(z.string()),
  originalBytes: z.number(),
  truncated: z.boolean(),
}) satisfies Codec<debugShapes.DebugTrajectoryRawEntry>;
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
  traceIds: z.array(z.number()),
}) satisfies Codec<debugShapes.DebugTrajectoryTurn>;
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
  traceIds: z.array(z.number()),
}) satisfies Codec<debugShapes.DebugTrajectorySubagentNode>;
export const DebugTrajectoryDetail = z.object({
  summary: DebugTrajectorySummary,
  systemPrompt: z.exactOptional(z.string()),
  turns: z.array(DebugTrajectoryTurn),
  subagentPaths: z.array(z.string()),
  subagentNodes: z.array(DebugTrajectorySubagentNode),
  voyageRecordCount: z.number(),
}) satisfies Codec<debugShapes.DebugTrajectoryDetail>;
export const DebugTrajectoryGetRequest = z.object({
  id: z.string(),
  kind: z.exactOptional(DebugTrajectoryKind),
}) satisfies Codec<debugShapes.DebugTrajectoryGetRequest>;
export const DebugTrajectoryExportRequest = z.object({
  id: z.string(),
  kind: z.exactOptional(DebugTrajectoryKind),
  outDir: z.exactOptional(z.string()),
}) satisfies Codec<debugShapes.DebugTrajectoryExportRequest>;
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
}) satisfies Codec<debugShapes.DebugTrajectoryExportResult>;
export const DebugRuntimeSummary = z.object({
  id: z.string(),
  name: z.string(),
  installed: z.boolean(),
  ready: z.boolean(),
  version: z.exactOptional(z.string()),
}) satisfies Codec<debugShapes.DebugRuntimeSummary>;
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
}) satisfies Codec<debugShapes.DebugOverview>;
export const DebugGraphClient = z.object({
  id: z.string(),
  kind: z.string(),
  label: z.string(),
  watches: z.array(z.string()),
  subscriptions: z.array(z.string()),
}) satisfies Codec<debugShapes.DebugGraphClient>;
export const DebugGraphSession = z.object({
  sessionId: z.string(),
  issueId: z.exactOptional(z.number()),
  title: z.string(),
  runtime: z.string(),
  status: z.string(),
  cwd: z.exactOptional(z.string()),
  kind: DebugTrajectoryKind,
}) satisfies Codec<debugShapes.DebugGraphSession>;
export const DebugGraph = z.object({
  clients: z.array(DebugGraphClient),
  sessions: z.array(DebugGraphSession),
}) satisfies Codec<debugShapes.DebugGraph>;
export const DebugCacheStat = z.object({
  name: z.string(),
  entries: z.number(),
  detail: z.exactOptional(z.string()),
}) satisfies Codec<debugShapes.DebugCacheStat>;
export const DebugCollabClock = z.object({
  peerId: z.string(),
  counter: z.number(),
}) satisfies Codec<debugShapes.DebugCollabClock>;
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
}) satisfies Codec<debugShapes.DebugCollabPresence>;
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
}) satisfies Codec<debugShapes.DebugCollabNoteState>;
export const DebugStateCounts = z.object({
  issues: z.number(),
  sessions: z.number(),
  channels: z.number(),
  agents: z.number(),
  repos: z.number(),
  notes: z.number(),
  inbox: z.number(),
  mediaJobs: z.number(),
}) satisfies Codec<debugShapes.DebugStateCounts>;
export const DebugStateCache = z.object({
  seq: z.number(),
  sliceSeqs: z.record(z.string(), z.number()),
  sliceWatchers: z.record(z.string(), z.number()),
  counts: DebugStateCounts,
  caches: z.array(DebugCacheStat),
  collab: z.array(DebugCollabNoteState),
}) satisfies Codec<debugShapes.DebugStateCache>;
export const DebugOverrideConfig = z.object({
  rpcDelayMs: z.number(),
  sliceDelayMs: z.number(),
  targetFilter: z.exactOptional(z.string()),
  disconnectTopic: z.exactOptional(z.string()),
}) satisfies Codec<debugShapes.DebugOverrideConfig>;
export const DebugBundleResult = z.object({
  path: z.string(),
  sizeBytes: z.number(),
  files: z.array(z.string()),
  redactedCount: z.number(),
}) satisfies Codec<debugShapes.DebugBundleResult>;
export const DebugSnapshot = z.object({
  overview: DebugOverview,
  routes: z.unknown(),
  overrides: DebugOverrideConfig,
  graph: DebugGraph,
  stateCache: DebugStateCache,
  recentTimeline: z.array(DebugTimelineEvent),
}) satisfies Codec<debugShapes.DebugSnapshot>;
export const AchievementCategory = z.enum(gameShapes.AchievementCategoryValues) satisfies Codec<gameShapes.AchievementCategory>;
export const AchievementTier = z.object({
  need: z.number(),
  title: z.string(),
  coins: z.number(),
  reached: z.string(),
}) satisfies Codec<gameShapes.AchievementTier>;
export const Achievement = z.object({
  id: z.string(),
  category: AchievementCategory,
  title: z.string(),
  detail: z.string(),
  unit: z.exactOptional(z.string()),
  wearable: z.boolean(),
  tiers: z.array(AchievementTier),
}) satisfies Codec<gameShapes.Achievement>;
export const AchievementStanding = z.object({
  id: z.string(),
  tier: z.number(),
  count: z.number(),
  next: z.exactOptional(z.number()),
}) satisfies Codec<gameShapes.AchievementStanding>;
export const AchievementList = z.object({
  items: z.array(Achievement),
  standings: z.array(AchievementStanding),
}) satisfies Codec<gameShapes.AchievementList>;
export const ShopItemKind = z.enum(gameShapes.ShopItemKindValues) satisfies Codec<gameShapes.ShopItemKind>;
export const YardDecorationPlacement = z.object({
  asset: z.string(),
  x: z.number(),
  z: z.number(),
  yawDeg: z.number(),
  scale: z.number(),
}) satisfies Codec<gameShapes.YardDecorationPlacement>;
export const TemplateBlank = z.object({
  start: z.number(),
  end: z.number(),
}) satisfies Codec<repoShapes.TemplateBlank>;
export const IssueTemplate = z.object({
  id: z.string(),
  title: z.string(),
  done: z.string(),
  text: z.string(),
  blank: z.exactOptional(TemplateBlank),
}) satisfies Codec<repoShapes.IssueTemplate>;
export const ShopItem = z.object({
  id: z.string(),
  kind: ShopItemKind,
  title: z.string(),
  detail: z.string(),
  price: z.number(),
  owned: z.boolean(),
  decoration: z.exactOptional(YardDecorationPlacement),
  template: z.exactOptional(IssueTemplate),
}) satisfies Codec<gameShapes.ShopItem>;
export const FarmShopView = z.object({
  coins: z.number(),
  items: z.array(ShopItem),
  daily: DailyTaskBoard,
}) satisfies Codec<gameShapes.FarmShopView>;
export const ShopPurchaseRequest = z.object({
  id: z.string(),
}) satisfies Codec<gameShapes.ShopPurchaseRequest>;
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
}) satisfies Codec<gameShapes.LedgerEntryHarvested>;
export const LedgerEntryFailed = z.object({
  kind: z.literal("failed"),
  at: z.number(),
  session: SessionId,
  agent: z.exactOptional(z.string()),
}) satisfies Codec<gameShapes.LedgerEntryFailed>;
export const LedgerEntryConflicted = z.object({
  kind: z.literal("conflicted"),
  at: z.number(),
  session: SessionId,
}) satisfies Codec<gameShapes.LedgerEntryConflicted>;
export const LedgerEntryTold = z.object({
  kind: z.literal("told"),
  at: z.number(),
  session: SessionId,
}) satisfies Codec<gameShapes.LedgerEntryTold>;
export const LedgerEntryReviewed = z.object({
  kind: z.literal("reviewed"),
  at: z.number(),
  session: SessionId,
}) satisfies Codec<gameShapes.LedgerEntryReviewed>;
export const LedgerEntryFamily = z.object({
  kind: z.literal("family"),
  at: z.number(),
  issue: IssueId,
  merged: z.number(),
  parallel: z.boolean(),
}) satisfies Codec<gameShapes.LedgerEntryFamily>;
export const LedgerEntryHandoff = z.object({
  kind: z.literal("handoff"),
  at: z.number(),
  session: SessionId,
  to: z.string(),
}) satisfies Codec<gameShapes.LedgerEntryHandoff>;
export const LedgerEntryCalled = z.object({
  kind: z.literal("called"),
  at: z.number(),
  session: SessionId,
}) satisfies Codec<gameShapes.LedgerEntryCalled>;
export const LedgerEntryHired = z.object({
  kind: z.literal("hired"),
  at: z.number(),
  session: SessionId,
  agent: z.exactOptional(z.string()),
}) satisfies Codec<gameShapes.LedgerEntryHired>;
export const LedgerEntryMomentKind = z.enum(gameShapes.LedgerEntryMomentKindValues) satisfies Codec<gameShapes.LedgerEntryMomentKind>;
export const LedgerEntryMoment = z.object({
  kind: z.union([z.literal("opened"), z.literal("split"), z.literal("voice"), z.literal("busy6")]),
  at: z.number(),
}) satisfies Codec<gameShapes.LedgerEntryMoment>;
export const LedgerEntryLevel = z.object({
  kind: z.literal("level"),
  at: z.number(),
  level: z.number(),
}) satisfies Codec<gameShapes.LedgerEntryLevel>;
export const LedgerEntryTitled = z.object({
  kind: z.literal("titled"),
  at: z.number(),
  achievement: z.exactOptional(z.string()),
  tier: z.exactOptional(z.number()),
}) satisfies Codec<gameShapes.LedgerEntryTitled>;
export const LedgerEntryPurchased = z.object({
  kind: z.literal("purchased"),
  at: z.number(),
  itemId: z.string(),
  itemKind: ShopItemKind,
  price: z.number(),
}) satisfies Codec<gameShapes.LedgerEntryPurchased>;
export const LedgerEntryDailySettled = z.object({
  kind: z.literal("dailySettled"),
  at: z.number(),
  day: z.string(),
  taskId: z.string(),
  taskKind: DailyTaskKind,
  coins: z.number(),
}) satisfies Codec<gameShapes.LedgerEntryDailySettled>;
export const LedgerEntryCheckPassed = z.object({
  kind: z.literal("checkPassed"),
  at: z.number(),
  key: z.string(),
}) satisfies Codec<gameShapes.LedgerEntryCheckPassed>;
export const LedgerEntryReviewCompleted = z.object({
  kind: z.literal("reviewCompleted"),
  at: z.number(),
  key: z.string(),
  passed: z.boolean(),
}) satisfies Codec<gameShapes.LedgerEntryReviewCompleted>;
export const LedgerEntryDelivered = z.object({
  kind: z.literal("delivered"),
  at: z.number(),
  issue: IssueId,
  clean: z.boolean(),
}) satisfies Codec<gameShapes.LedgerEntryDelivered>;
export const LedgerEntry = z.union([LedgerEntryHarvested, LedgerEntryFailed, LedgerEntryConflicted, LedgerEntryTold, LedgerEntryReviewed, LedgerEntryFamily, LedgerEntryHandoff, LedgerEntryCalled, LedgerEntryHired, LedgerEntryMoment, LedgerEntryLevel, LedgerEntryTitled, LedgerEntryPurchased, LedgerEntryDailySettled, LedgerEntryCheckPassed, LedgerEntryReviewCompleted, LedgerEntryDelivered]) satisfies Codec<gameShapes.LedgerEntry>;
export const ChooseTitleRequest = z.object({
  achievement: z.exactOptional(z.string()),
  tier: z.exactOptional(z.number()),
}) satisfies Codec<gameShapes.ChooseTitleRequest>;
export const HostPanel = z.enum(hostShapes.HostPanelValues) satisfies Codec<hostShapes.HostPanel>;
export const HostRailRunningState = z.enum(hostShapes.HostRailRunningStateValues) satisfies Codec<hostShapes.HostRailRunningState>;
export const HostRailWorktree = z.object({
  path: z.string(),
  branch: z.exactOptional(z.string()),
  main: z.boolean(),
}) satisfies Codec<hostShapes.HostRailWorktree>;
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
}) satisfies Codec<hostShapes.HostRailTab>;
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
}) satisfies Codec<hostShapes.HostRailProject>;
export const HostRailFrame = z.object({
  projects: z.array(HostRailProject),
  panel: HostPanel,
  inspectorOpen: z.exactOptional(z.boolean()),
}) satisfies Codec<hostShapes.HostRailFrame>;
export const HostTreeItem: Codec<hostShapes.HostTreeItem> = z.lazy((): Codec<hostShapes.HostTreeItem> => z.object({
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
}) satisfies Codec<hostShapes.HostFileTreeFrame>;
export const HostGitFileRow = z.object({
  path: z.string(),
  code: z.string(),
  tone: z.string(),
}) satisfies Codec<hostShapes.HostGitFileRow>;
export const HostGitBranch = z.object({
  name: z.string(),
  head: z.boolean(),
  upstream: z.exactOptional(z.string()),
}) satisfies Codec<hostShapes.HostGitBranch>;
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
}) satisfies Codec<hostShapes.HostGitWorktree>;
export const HostGitCommit = z.object({
  id: z.string(),
  short: z.string(),
  summary: z.string(),
  author: z.string(),
  time: z.number(),
}) satisfies Codec<hostShapes.HostGitCommit>;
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
  error: z.exactOptional(z.string()),
  busy: z.boolean(),
}) satisfies Codec<hostShapes.HostGitPanelFrame>;
export const HostPaletteMode = z.enum(hostShapes.HostPaletteModeValues) satisfies Codec<hostShapes.HostPaletteMode>;
export const HostPaletteCommand = z.object({
  id: z.string(),
  label: z.string(),
  detail: z.exactOptional(z.string()),
  group: z.string(),
  shortcut: z.exactOptional(z.string()),
}) satisfies Codec<hostShapes.HostPaletteCommand>;
export const HostPaletteFileMatch = z.object({
  id: z.string(),
  label: z.string(),
  detail: z.string(),
  indices: z.array(z.number()),
}) satisfies Codec<hostShapes.HostPaletteFileMatch>;
export const HostPaletteSearchHit = z.object({
  id: z.string(),
  label: z.string(),
  detail: z.string(),
  ranges: z.array(z.tuple([z.number(), z.number()])),
}) satisfies Codec<hostShapes.HostPaletteSearchHit>;
export const HostPaletteItem = z.union([HostPaletteCommand, HostPaletteFileMatch, HostPaletteSearchHit]) satisfies Codec<hostShapes.HostPaletteItem>;
export const HostPaletteFrame = z.object({
  mode: HostPaletteMode,
  query: z.string(),
  items: z.array(HostPaletteItem),
  loading: z.boolean(),
  note: z.exactOptional(z.string()),
}) satisfies Codec<hostShapes.HostPaletteFrame>;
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
  type: z.literal("global_rail"),
  rail_width: z.number(),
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
})]) satisfies Codec<hostShapes.HostAction>;
export const HostThemeChoice = z.enum(hostShapes.HostThemeChoiceValues) satisfies Codec<hostShapes.HostThemeChoice>;
export const HostMotionChoice = z.enum(hostShapes.HostMotionChoiceValues) satisfies Codec<hostShapes.HostMotionChoice>;
export const HostOpeningPhase = z.enum(hostShapes.HostOpeningPhaseValues) satisfies Codec<hostShapes.HostOpeningPhase>;
export const DesktopConnectionMode = z.enum(hostShapes.DesktopConnectionModeValues) satisfies Codec<hostShapes.DesktopConnectionMode>;
export const DesktopConnectionSource = z.enum(hostShapes.DesktopConnectionSourceValues) satisfies Codec<hostShapes.DesktopConnectionSource>;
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
}) satisfies Codec<hostShapes.DesktopConnectionSnapshot>;
export const ConnectionSaveRequest = z.object({
  url: z.string(),
  token: z.exactOptional(z.string()),
  pairCode: z.exactOptional(z.string()),
  deviceName: z.exactOptional(z.string()),
  label: z.exactOptional(z.string()),
}) satisfies Codec<hostShapes.ConnectionSaveRequest>;
export const HostSoundName = z.enum(hostShapes.HostSoundNameValues) satisfies Codec<hostShapes.HostSoundName>;
export const HostFontPayload = z.object({
  monoFont: z.exactOptional(z.string()),
  terminalFontSize: z.exactOptional(z.number()),
  uiFontSize: z.exactOptional(z.number()),
}) satisfies Codec<hostShapes.HostFontPayload>;
export const HostIslandTriggerMode = z.enum(hostShapes.HostIslandTriggerModeValues) satisfies Codec<hostShapes.HostIslandTriggerMode>;
export const HostIslandCompactStyle = z.enum(hostShapes.HostIslandCompactStyleValues) satisfies Codec<hostShapes.HostIslandCompactStyle>;
export const HostIslandAgentVisibility = z.enum(hostShapes.HostIslandAgentVisibilityValues) satisfies Codec<hostShapes.HostIslandAgentVisibility>;
export const HostIslandAgentPolicy = z.object({
  visibility: z.exactOptional(HostIslandAgentVisibility),
  ringTone: z.exactOptional(z.string()),
  showRuntimeBadge: z.exactOptional(z.boolean()),
}) satisfies Codec<hostShapes.HostIslandAgentPolicy>;
export const HostIslandPayload = z.object({
  enabled: z.exactOptional(z.boolean()),
  triggerMode: z.exactOptional(HostIslandTriggerMode),
  compactStyle: z.exactOptional(HostIslandCompactStyle),
  redactDetails: z.exactOptional(z.boolean()),
  agentPolicies: z.exactOptional(z.record(z.string(), HostIslandAgentPolicy)),
}) satisfies Codec<hostShapes.HostIslandPayload>;
export const HostNotifyPayload = z.object({
  title: z.string(),
  body: z.string(),
}) satisfies Codec<hostShapes.HostNotifyPayload>;
export const HostTrayPayload = z.object({
  title: z.string(),
  lines: z.array(z.string()),
}) satisfies Codec<hostShapes.HostTrayPayload>;
export const HostOpeningPayload = z.object({
  phase: HostOpeningPhase,
  progress: z.number(),
}) satisfies Codec<hostShapes.HostOpeningPayload>;
export const HostOpenTerminalPayload = z.object({
  cwd: z.string(),
  title: z.exactOptional(z.string()),
  command: z.exactOptional(z.string()),
}) satisfies Codec<hostShapes.HostOpenTerminalPayload>;
export const HostOpenUrlPayload = z.object({
  url: z.string(),
}) satisfies Codec<hostShapes.HostOpenUrlPayload>;
export const HostOpenFilePayload = z.object({
  path: z.string(),
  worktree: z.exactOptional(z.string()),
}) satisfies Codec<hostShapes.HostOpenFilePayload>;
export const HostSaveFilePayload = z.object({
  path: z.string(),
  name: z.exactOptional(z.string()),
}) satisfies Codec<hostShapes.HostSaveFilePayload>;
export const HostIdPayload = z.object({
  id: z.exactOptional(z.string()),
}) satisfies Codec<hostShapes.HostIdPayload>;
export const HostVoiceMutePayload = z.object({
  id: z.exactOptional(z.string()),
  muted: z.boolean(),
}) satisfies Codec<hostShapes.HostVoiceMutePayload>;
export const HostPlayAudioPayload = z.object({
  path: z.string(),
  position: z.exactOptional(z.number()),
}) satisfies Codec<hostShapes.HostPlayAudioPayload>;
export const HostPlaySoundPayload = z.object({
  name: HostSoundName,
}) satisfies Codec<hostShapes.HostPlaySoundPayload>;
export const HostReadFilePayload = z.object({
  path: z.string(),
}) satisfies Codec<hostShapes.HostReadFilePayload>;
export const HostSha256Payload = z.object({
  text: z.string(),
}) satisfies Codec<hostShapes.HostSha256Payload>;
export const HostRandomBytesPayload = z.object({
  length: z.number(),
}) satisfies Codec<hostShapes.HostRandomBytesPayload>;
export const HostQrPayload = z.object({
  text: z.string(),
  border: z.exactOptional(z.number()),
}) satisfies Codec<hostShapes.HostQrPayload>;
export const NoteAppletInfo = z.object({
  noteId: z.string(),
  noteType: z.string(),
  appName: z.string(),
  bundleId: z.string(),
  bundlePath: z.string(),
  alwaysOnTop: z.boolean(),
  installed: z.boolean(),
}) satisfies Codec<hostShapes.NoteAppletInfo>;
export const HostAppletInstallPayload = z.object({
  noteId: z.string(),
  noteType: z.string(),
  appName: z.string(),
  alwaysOnTop: z.boolean(),
}) satisfies Codec<hostShapes.HostAppletInstallPayload>;
export const HostAppletIdPayload = z.object({
  noteId: z.string(),
}) satisfies Codec<hostShapes.HostAppletIdPayload>;
export const AppletRemoveResult = z.object({
  removed: z.boolean(),
  bundlePath: z.exactOptional(z.string()),
}) satisfies Codec<hostShapes.AppletRemoveResult>;
export const AppletOpenResult = z.object({
  opened: z.boolean(),
  bundlePath: z.string(),
}) satisfies Codec<hostShapes.AppletOpenResult>;
export const HostCaptureWebViewPayload = z.object({
  width: z.exactOptional(z.number()),
  height: z.exactOptional(z.number()),
}) satisfies Codec<hostShapes.HostCaptureWebViewPayload>;
export const HostVdpDiscoverPayload = z.object({
  extraHomes: z.exactOptional(z.array(z.string())),
}) satisfies Codec<hostShapes.HostVdpDiscoverPayload>;
export const HostVdpCallPayload = z.object({
  wsUrl: z.exactOptional(z.string()),
  port: z.exactOptional(z.number()),
  token: z.exactOptional(z.string()),
  method: z.string(),
  params: z.exactOptional(z.unknown()),
  sessionId: z.exactOptional(z.string()),
  timeoutMs: z.exactOptional(z.number()),
}) satisfies Codec<hostShapes.HostVdpCallPayload>;
export const HostCapturedImage = z.object({
  mime: z.string(),
  data: z.string(),
  width: z.number(),
  height: z.number(),
}) satisfies Codec<hostShapes.HostCapturedImage>;
export const HostCommandLineState = z.object({
  command: z.string(),
  link: z.string(),
  installed: z.boolean(),
  onPath: z.boolean(),
  taken: z.boolean(),
}) satisfies Codec<hostShapes.HostCommandLineState>;
export const QrMatrix = z.object({
  size: z.number(),
  rows: z.array(z.string()),
}) satisfies Codec<hostShapes.QrMatrix>;
export const HostLocalFile = z.object({
  path: z.string(),
  name: z.string(),
  type: z.string(),
  size: z.number(),
}) satisfies Codec<hostShapes.HostLocalFile>;
export const HostLocalFolder = z.object({
  path: z.string(),
  name: z.string(),
  git: z.boolean(),
}) satisfies Codec<hostShapes.HostLocalFolder>;
export const HostLiveVoicePhase = z.enum(hostShapes.HostLiveVoicePhaseValues) satisfies Codec<hostShapes.HostLiveVoicePhase>;
export const HostLiveVoiceState = z.object({
  phase: HostLiveVoicePhase,
  muted: z.boolean(),
  micLevel: z.number(),
  problem: z.string().nullable(),
  heard: z.string(),
  said: z.string(),
}) satisfies Codec<hostShapes.HostLiveVoiceState>;
export const HostAsrPhase = z.enum(hostShapes.HostAsrPhaseValues) satisfies Codec<hostShapes.HostAsrPhase>;
export const HostAsrState = z.object({
  phase: HostAsrPhase,
  micLevel: z.number(),
  text: z.string(),
  partial: z.string(),
  rawText: z.exactOptional(z.string()),
  problem: z.string().nullable(),
}) satisfies Codec<hostShapes.HostAsrState>;
export const HostSpeechAudioPhase = z.enum(hostShapes.HostSpeechAudioPhaseValues) satisfies Codec<hostShapes.HostSpeechAudioPhase>;
export const HostSpeechAudioState = z.object({
  phase: HostSpeechAudioPhase,
  problem: z.string().nullable(),
}) satisfies Codec<hostShapes.HostSpeechAudioState>;
export const HostPhoneCallLog = z.object({
  call: InboxItem,
  answered: z.boolean(),
}) satisfies Codec<hostShapes.HostPhoneCallLog>;
export const HostViewParams = z.object({
  view: z.exactOptional(z.string()),
  locale: z.exactOptional(Locale),
  motion: z.exactOptional(HostMotionChoice),
  route: z.exactOptional(z.string()),
  role: z.exactOptional(z.string()),
  assetsDir: z.exactOptional(z.string()),
  globalShell: z.exactOptional(z.boolean()),
  connectionMode: z.exactOptional(DesktopConnectionMode),
}) satisfies Codec<hostShapes.HostViewParams>;
export const HostChatPaneParams = z.object({
  tabId: z.number(),
  cwd: z.string(),
  repo: z.exactOptional(z.string()),
  sessionId: z.string(),
  runtime: z.string(),
  title: z.exactOptional(z.string()),
}) satisfies Codec<hostShapes.HostChatPaneParams>;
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
}) satisfies Codec<hostShapes.HostFarmFormParams>;
export const HostFarmCalls = z.object({
  open: z.boolean(),
  narrow: z.boolean(),
  ringing: InboxItem.nullable(),
  missed: z.array(InboxItem),
  log: z.array(HostPhoneCallLog),
}) satisfies Codec<hostShapes.HostFarmCalls>;
export const HostFarmPhoneParams = z.object({
  unfolded: z.boolean(),
  calls: HostFarmCalls,
}) satisfies Codec<hostShapes.HostFarmPhoneParams>;
export const HostDevToolsParams = z.object({
  detached: z.boolean(),
}) satisfies Codec<hostShapes.HostDevToolsParams>;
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
  op: z.literal("host.opening"),
  payload: HostOpeningPayload,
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
})]) satisfies Codec<hostShapes.HostOp>;
export const IssueStatusTone = z.enum(issueShapes.IssueStatusToneValues) satisfies Codec<issueShapes.IssueStatusTone>;
export const IssueStatusSpec = z.object({
  status: IssueStatus,
  closed: z.boolean(),
  order: z.number(),
  tone: IssueStatusTone,
}) satisfies Codec<issueShapes.IssueStatusSpec>;
export const MilestoneKind = z.enum(issueShapes.MilestoneKindValues) satisfies Codec<issueShapes.MilestoneKind>;
export const Milestone = z.object({
  at: z.number(),
  kind: MilestoneKind,
  who: z.exactOptional(z.string()),
  text: z.string(),
  said: z.exactOptional(z.string()),
  run: z.exactOptional(z.string()),
}) satisfies Codec<issueShapes.Milestone>;
export const IssueTimeline = z.object({
  milestones: z.array(Milestone),
  spent: z.exactOptional(Spent),
}) satisfies Codec<issueShapes.IssueTimeline>;
export const IssueReportMemoryScope = z.enum(issueShapes.IssueReportMemoryScopeValues) satisfies Codec<issueShapes.IssueReportMemoryScope>;
export const IssueReportMemory = z.object({
  text: z.string(),
  scope: IssueReportMemoryScope,
}) satisfies Codec<issueShapes.IssueReportMemory>;
export const IssueReport = z.object({
  summary: z.string(),
  questions: z.array(Question),
  checks: z.array(CriterionCheck),
  remember: z.array(IssueReportMemory),
  prSubmit: z.boolean(),
  answer: z.exactOptional(IssueAnswer),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
}) satisfies Codec<issueShapes.IssueReport>;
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
  criteria: z.array(z.string()),
  checks: z.array(CriterionCheck),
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
  seq: z.number(),
}) satisfies Codec<issueShapes.AppliedIssue>;
export const IssueUpdate = z.object({
  title: z.exactOptional(z.string()),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  machineId: z.exactOptional(z.string()),
  priority: z.exactOptional(Priority),
  criteria: z.exactOptional(z.array(z.string())),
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
}) satisfies Codec<issueShapes.IssueUpdate>;
export const IssueHistory = z.object({
  issue: Issue,
  sessions: z.array(Session),
  missingSessions: z.array(SessionId),
}) satisfies Codec<issueShapes.IssueHistory>;
export const IssueRefineRequest = z.object({
  text: z.exactOptional(z.string()),
  edit: z.exactOptional(IssueUpdate),
}) satisfies Codec<issueShapes.IssueRefineRequest>;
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
  criteria: z.exactOptional(z.array(z.string())),
  attachments: z.exactOptional(z.array(z.string())),
  tags: z.exactOptional(z.array(z.string())),
  startAt: z.exactOptional(z.number()),
  dueAt: z.exactOptional(z.number()),
  owner: z.exactOptional(ActorRef),
  relations: z.exactOptional(z.array(IssueRelation)),
  bodyNoteId: z.exactOptional(NoteId),
  requestKey: z.exactOptional(z.string()),
}) satisfies Codec<issueShapes.IssueRequest>;
export const CommentRequest = z.object({
  text: z.string(),
  sendKey: z.exactOptional(z.string()),
}) satisfies Codec<issueShapes.CommentRequest>;
export const IssueReviewRequest = z.object({
  revision: z.exactOptional(ReviewRevision),
  pass: z.boolean(),
  findings: z.exactOptional(z.array(z.string())),
  text: z.exactOptional(z.string()),
}) satisfies Codec<issueShapes.IssueReviewRequest>;
export const IssueFilter = z.object({
  status: z.exactOptional(IssueStatus),
  text: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  limit: z.exactOptional(z.number()),
  closed: z.exactOptional(z.boolean()),
  wantsUser: z.exactOptional(z.boolean()),
}) satisfies Codec<issueShapes.IssueFilter>;
export const IssueChildDraft = z.object({
  id: z.string(),
  title: z.exactOptional(z.string()),
  brief: z.string(),
  needs: z.exactOptional(z.array(z.string())),
  agent: z.exactOptional(z.string()),
  check: z.exactOptional(z.string()),
  scope: z.exactOptional(z.array(z.string())),
  acceptance: z.exactOptional(z.boolean()),
}) satisfies Codec<issueShapes.IssueChildDraft>;
export const IssueSplitRequest = z.object({
  title: z.exactOptional(z.string()),
  tasks: z.array(IssueChildDraft),
}) satisfies Codec<issueShapes.IssueSplitRequest>;
export const IssueStatusRequest = z.object({
  revision: z.exactOptional(ReviewRevision),
  status: IssueStatus,
  text: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  edit: z.exactOptional(IssueUpdate),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
  requestKey: z.exactOptional(z.string()),
}) satisfies Codec<issueShapes.IssueStatusRequest>;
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
})]) satisfies Codec<issueShapes.IssueWatch>;
export const IssueConversationGetInput = z.object({
  id: z.string(),
}) satisfies Codec<issueShapes.IssueConversationGetInput>;
export const IssueCommentCreateInput = z.object({
  id: z.string(),
  text: z.string(),
  sendKey: z.exactOptional(z.string()),
}) satisfies Codec<issueShapes.IssueCommentCreateInput>;
export const IssueDiffGetInput = z.object({
  id: z.string(),
  sinceTree: z.exactOptional(z.string()),
}) satisfies Codec<issueShapes.IssueDiffGetInput>;
export const IssueReviewInput = z.object({
  revision: z.exactOptional(ReviewRevision),
  id: z.string(),
  pass: z.boolean(),
  findings: z.exactOptional(z.array(z.string())),
  text: z.exactOptional(z.string()),
}) satisfies Codec<issueShapes.IssueReviewInput>;
export const IssueSplitInput = z.object({
  id: z.string(),
  title: z.exactOptional(z.string()),
  tasks: z.array(IssueChildDraft),
}) satisfies Codec<issueShapes.IssueSplitInput>;
export const IssueGetInput = z.object({
  id: z.string(),
}) satisfies Codec<issueShapes.IssueGetInput>;
export const IssueRunListInput = z.object({
  id: z.string(),
}) satisfies Codec<issueShapes.IssueRunListInput>;
export const IssueTimelineGetInput = z.object({
  id: z.string(),
}) satisfies Codec<issueShapes.IssueTimelineGetInput>;
export const IssueUpdateInput = z.object({
  id: z.string(),
  title: z.exactOptional(z.string()),
  description: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  machineId: z.exactOptional(z.string()),
  priority: z.exactOptional(Priority),
  criteria: z.exactOptional(z.array(z.string())),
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
}) satisfies Codec<issueShapes.IssueUpdateInput>;
export const IssueDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<issueShapes.IssueDeleteInput>;
export const IssueStatusUpdateInput = z.object({
  revision: z.exactOptional(ReviewRevision),
  id: z.string(),
  status: IssueStatus,
  text: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  edit: z.exactOptional(IssueUpdate),
  deliveryReceipt: z.exactOptional(DeliveryReceipt),
  requestKey: z.exactOptional(z.string()),
}) satisfies Codec<issueShapes.IssueStatusUpdateInput>;
export const IssueRefineInput = z.object({
  id: z.string(),
  text: z.exactOptional(z.string()),
  edit: z.exactOptional(IssueUpdate),
}) satisfies Codec<issueShapes.IssueRefineInput>;
export const TriagePatch = z.object({
  priority: z.exactOptional(Priority),
  repo: z.exactOptional(z.string()),
  agent: z.exactOptional(z.string()),
  tags: z.exactOptional(z.array(z.string())),
  status: z.exactOptional(IssueStatus),
  relations: z.exactOptional(z.array(IssueRelation)),
  dueAt: z.exactOptional(z.number()),
}) satisfies Codec<issueShapes.TriagePatch>;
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
}) satisfies Codec<issueShapes.BacklogTriageSuggestion>;
export const DigestIssueRef = z.object({
  id: IssueId,
  number: z.number(),
  title: z.string(),
  detail: z.string(),
  stuck: z.exactOptional(StuckReason),
}) satisfies Codec<issueShapes.DigestIssueRef>;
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
}) satisfies Codec<issueShapes.DigestProgressSummary>;
export const MorningDigest = z.object({
  generatedAt: z.number(),
  windowStart: z.number(),
  windowEnd: z.number(),
  progress: DigestProgressSummary,
  repoHealth: z.array(RepoHealth),
  triage: z.array(BacklogTriageSuggestion),
}) satisfies Codec<issueShapes.MorningDigest>;
export const IssueDigestGetInput = z.object({
  windowHours: z.exactOptional(z.number()),
}) satisfies Codec<issueShapes.IssueDigestGetInput>;
export const BacklogTriageSuggestInput = z.object({
  issueId: z.string(),
  reason: z.string(),
  summary: z.exactOptional(z.string()),
  patch: TriagePatch,
}) satisfies Codec<issueShapes.BacklogTriageSuggestInput>;
export const BacklogTriageConfirmInput = z.object({
  id: z.string(),
}) satisfies Codec<issueShapes.BacklogTriageConfirmInput>;
export const BacklogTriageDismissInput = z.object({
  id: z.string(),
}) satisfies Codec<issueShapes.BacklogTriageDismissInput>;
export const RuntimeRef = z.object({
  machineId: z.string(),
  runtimeId: z.string(),
}) satisfies Codec<machineShapes.RuntimeRef>;
export const MachineRuntimeSummary = z.object({
  id: z.string(),
  label: z.string(),
  models: z.array(ModelEntry),
  capabilities: z.array(RuntimeCapability),
  available: z.boolean(),
}) satisfies Codec<machineShapes.MachineRuntimeSummary>;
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
}) satisfies Codec<machineShapes.MachineInfo>;
export const MachineInputKind = z.enum(machineShapes.MachineInputKindValues) satisfies Codec<machineShapes.MachineInputKind>;
export const MachineHello = z.object({
  type: z.literal("machine.hello"),
  machineId: z.string(),
  name: z.string(),
  platform: MachinePlatform,
  ephemeral: z.boolean(),
  runtimes: z.array(MachineRuntimeSummary),
}) satisfies Codec<machineShapes.MachineHello>;
export const MachineHelloAck = z.object({
  type: z.literal("machine.helloAck"),
  machineId: z.string(),
  serverVersion: z.string(),
  heartbeatMs: z.number(),
}) satisfies Codec<machineShapes.MachineHelloAck>;
export const MachineInventory = z.object({
  type: z.literal("machine.inventory"),
  machineId: z.string(),
  runtimes: z.array(MachineRuntimeSummary),
}) satisfies Codec<machineShapes.MachineInventory>;
export const MachinePing = z.object({
  type: z.literal("machine.ping"),
  ts: z.number(),
}) satisfies Codec<machineShapes.MachinePing>;
export const MachinePong = z.object({
  type: z.literal("machine.pong"),
  ts: z.number(),
}) satisfies Codec<machineShapes.MachinePong>;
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
}) satisfies Codec<machineShapes.MachineSessionOpen>;
export const MachineSessionOpened = z.object({
  type: z.literal("session.opened"),
  requestId: z.string(),
  sessionId: z.string(),
  ok: z.boolean(),
  workdir: z.exactOptional(z.string()),
  error: z.exactOptional(z.string()),
}) satisfies Codec<machineShapes.MachineSessionOpened>;
export const MachineSessionInput = z.object({
  type: z.literal("session.input"),
  requestId: z.string(),
  sessionId: z.string(),
  inputId: z.string(),
  kind: MachineInputKind,
  text: z.exactOptional(z.string()),
  model: z.exactOptional(z.string()),
  effort: z.exactOptional(z.string()),
}) satisfies Codec<machineShapes.MachineSessionInput>;
export const MachineSessionAck = z.object({
  type: z.literal("session.ack"),
  requestId: z.string(),
  sessionId: z.string(),
  inputId: z.string(),
  ok: z.boolean(),
  error: z.exactOptional(z.string()),
}) satisfies Codec<machineShapes.MachineSessionAck>;
export const MachineSessionRespond = z.object({
  type: z.literal("session.respond"),
  requestId: z.string(),
  sessionId: z.string(),
  targetId: z.string(),
  allow: z.boolean(),
  answer: z.exactOptional(z.string()),
}) satisfies Codec<machineShapes.MachineSessionRespond>;
export const MachineSessionAttach = z.object({
  type: z.literal("session.attach"),
  requestId: z.string(),
  sessionId: z.string(),
  afterSeq: z.number(),
}) satisfies Codec<machineShapes.MachineSessionAttach>;
export const MachineSessionEvent = z.object({
  type: z.literal("session.event"),
  sessionId: z.string(),
  seq: z.number(),
  at: z.number(),
  eventJson: z.string(),
  terminal: z.boolean(),
}) satisfies Codec<machineShapes.MachineSessionEvent>;
export const MachineSessionRecord = z.object({
  type: z.literal("session.record"),
  sessionId: z.string(),
  seq: z.number(),
  recordJson: z.string(),
}) satisfies Codec<machineShapes.MachineSessionRecord>;
export const MachineMcpRequest = z.object({
  type: z.literal("mcp.request"),
  requestId: z.string(),
  sessionId: z.string(),
  sessionToken: z.string(),
  method: z.string(),
  path: z.string(),
  body: z.string(),
}) satisfies Codec<machineShapes.MachineMcpRequest>;
export const MachineMcpResponse = z.object({
  type: z.literal("mcp.response"),
  requestId: z.string(),
  status: z.number(),
  contentType: z.string(),
  body: z.string(),
}) satisfies Codec<machineShapes.MachineMcpResponse>;
export const MachineAttachmentFetch = z.object({
  type: z.literal("attachment.fetch"),
  requestId: z.string(),
  attachmentId: z.string(),
}) satisfies Codec<machineShapes.MachineAttachmentFetch>;
export const MachineAttachmentData = z.object({
  type: z.literal("attachment.data"),
  requestId: z.string(),
  ok: z.boolean(),
  mime: z.exactOptional(z.string()),
  bytesB64: z.exactOptional(z.string()),
  error: z.exactOptional(z.string()),
}) satisfies Codec<machineShapes.MachineAttachmentData>;
export const MachineWireError = z.object({
  type: z.literal("error"),
  requestId: z.exactOptional(z.string()),
  code: z.string(),
  message: z.string(),
}) satisfies Codec<machineShapes.MachineWireError>;
export const MachineWireFrame = z.discriminatedUnion("type", [MachineHello, MachineHelloAck, MachineInventory, MachinePing, MachinePong, MachineSessionOpen, MachineSessionOpened, MachineSessionInput, MachineSessionAck, MachineSessionRespond, MachineSessionAttach, MachineSessionEvent, MachineSessionRecord, MachineMcpRequest, MachineMcpResponse, MachineAttachmentFetch, MachineAttachmentData, MachineWireError]) satisfies Codec<machineShapes.MachineWireFrame>;
export const MediaAudioAccountRequest = z.object({
  id: z.string(),
  connection: z.string(),
  revision: z.number(),
}) satisfies Codec<mediaShapes.MediaAudioAccountRequest>;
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
})]) satisfies Codec<mediaShapes.MediaAudioRequest>;
export const MediaInputRequest = z.object({
  kind: MediaInputKind,
  name: z.string(),
  mime: z.string(),
  size: z.number(),
}) satisfies Codec<mediaShapes.MediaInputRequest>;
export const MediaInputPhase = z.enum(mediaShapes.MediaInputPhaseValues) satisfies Codec<mediaShapes.MediaInputPhase>;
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
}) satisfies Codec<mediaShapes.MediaInput>;
export const MediaImageFormat = z.enum(mediaShapes.MediaImageFormatValues) satisfies Codec<mediaShapes.MediaImageFormat>;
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
}) satisfies Codec<mediaShapes.MediaImageRequest>;
export const MediaUnderstandingRequest = z.object({
  id: z.string(),
  prompt: z.string(),
  inputs: z.array(z.string()),
  connection: z.string(),
  revision: z.number(),
  allowUpload: z.literal(true),
  maxOutputTokens: z.number(),
}) satisfies Codec<mediaShapes.MediaUnderstandingRequest>;
export const MediaUnderstandingAuthorizationRequest = z.object({
  id: z.string(),
  prompt: z.string(),
  inputs: z.array(z.string()),
  connection: z.string(),
  revision: z.number(),
  allowUpload: z.literal(true),
  maxOutputTokens: z.number(),
  channel: z.string(),
}) satisfies Codec<mediaShapes.MediaUnderstandingAuthorizationRequest>;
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
})]) satisfies Codec<mediaShapes.MediaSpeechEvent>;
export const MediaSpeechRequest = z.object({
  id: z.string(),
  text: z.string(),
  voice: z.string(),
  format: MediaAudioFormat,
  asynchronous: z.exactOptional(z.boolean()),
  streaming: z.exactOptional(z.boolean()),
  connection: z.string(),
  revision: z.number(),
}) satisfies Codec<mediaShapes.MediaSpeechRequest>;
export const MediaJobRequest = z.object({
  id: z.string(),
}) satisfies Codec<mediaShapes.MediaJobRequest>;
export const JobKind = z.enum(mediaShapes.JobKindValues) satisfies Codec<mediaShapes.JobKind>;
export const LibraryOriginFetchedFrom = z.union([z.object({
  url: z.string(),
}), z.object({
  path: z.string(),
})]) satisfies Codec<mediaShapes.LibraryOriginFetchedFrom>;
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
})]) satisfies Codec<mediaShapes.LibraryOrigin>;
export const LibraryItem = z.object({
  attachment: Attachment,
  origin: LibraryOrigin,
  addedAt: z.number(),
  lastAt: z.number(),
}) satisfies Codec<mediaShapes.LibraryItem>;
export const LibraryOriginKind = z.enum(mediaShapes.LibraryOriginKindValues) satisfies Codec<mediaShapes.LibraryOriginKind>;
export const LibraryFileKind = z.enum(mediaShapes.LibraryFileKindValues) satisfies Codec<mediaShapes.LibraryFileKind>;
export const LibrarySort = z.enum(mediaShapes.LibrarySortValues) satisfies Codec<mediaShapes.LibrarySort>;
export const LibraryListRequest = z.object({
  origin: z.exactOptional(LibraryOriginKind),
  type: z.exactOptional(LibraryFileKind),
  text: z.exactOptional(z.string()),
  sort: z.exactOptional(LibrarySort),
}) satisfies Codec<mediaShapes.LibraryListRequest>;
export const LibraryAddRequest = z.object({
  attachment: z.exactOptional(z.string()),
  url: z.exactOptional(z.string()),
  path: z.exactOptional(z.string()),
  name: z.exactOptional(z.string()),
}) satisfies Codec<mediaShapes.LibraryAddRequest>;
export const MediaInputAdoptInput = z.object({
  attachment: z.string(),
}) satisfies Codec<mediaShapes.MediaInputAdoptInput>;
export const LibraryItemDeleteInput = z.object({
  id: z.string(),
}) satisfies Codec<mediaShapes.LibraryItemDeleteInput>;
export const Id = z.string() satisfies Codec<mediaShapes.Id>;
export const VoiceId = z.string() satisfies Codec<mediaShapes.VoiceId>;
export const SpeakerId = z.string() satisfies Codec<mediaShapes.SpeakerId>;
export const InputName = z.string() satisfies Codec<mediaShapes.InputName>;
export const Tokens = z.number() satisfies Codec<mediaShapes.Tokens>;
export const LibraryItems = z.array(z.object({
  attachment: Attachment,
  origin: LibraryOrigin,
  addedAt: z.number(),
  lastAt: z.number(),
})) satisfies Codec<mediaShapes.LibraryItems>;
export const RecallPreview = z.object({
  lines: z.array(z.string()),
  chars: z.number(),
  limit: z.number(),
}) satisfies Codec<memoryShapes.RecallPreview>;
export const MemoryKind = z.enum(memoryShapes.MemoryKindValues) satisfies Codec<memoryShapes.MemoryKind>;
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
}) satisfies Codec<memoryShapes.Memory>;
export const MemoryRequest = z.object({
  text: z.string(),
  repo: z.exactOptional(z.string()),
  requestKey: z.exactOptional(z.string()),
  kind: z.exactOptional(MemoryKind),
  scope: z.exactOptional(z.string()),
  title: z.exactOptional(z.string()),
  importance: z.exactOptional(z.number()),
}) satisfies Codec<memoryShapes.MemoryRequest>;
export const MemoryScope = z.discriminatedUnion("kind", [z.object({
  kind: z.literal("global"),
}), z.object({
  kind: z.literal("repo"),
  repo: z.string(),
}), z.object({
  kind: z.literal("farm"),
}), z.object({
  kind: z.literal("unknown"),
})]) satisfies Codec<memoryShapes.MemoryScope>;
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
}) satisfies Codec<memoryShapes.MemoryFound>;
export const MemorySearch = z.object({
  found: z.array(MemoryFound),
  coverage: z.array(z.string()),
}) satisfies Codec<memoryShapes.MemorySearch>;
export const MemorySourceInfo = z.object({
  name: z.string(),
  label: z.string(),
  on: z.boolean(),
  off: z.string(),
  canList: z.boolean(),
  canForget: z.boolean(),
  transcripts: z.boolean(),
}) satisfies Codec<settingShapes.MemorySourceInfo>;
export const MemoryList = z.object({
  memories: z.array(Memory),
  sources: z.array(MemorySourceInfo),
}) satisfies Codec<memoryShapes.MemoryList>;
export const MemoryListInput = z.object({
  agent: z.string(),
}) satisfies Codec<memoryShapes.MemoryListInput>;
export const MemoryRecallInput = z.object({
  agent: z.string(),
  repo: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
}) satisfies Codec<memoryShapes.MemoryRecallInput>;
export const MemoryCreateInput = z.object({
  agent: z.string(),
  text: z.string(),
  repo: z.exactOptional(z.string()),
  requestKey: z.exactOptional(z.string()),
  kind: z.exactOptional(MemoryKind),
  scope: z.exactOptional(z.string()),
  title: z.exactOptional(z.string()),
  importance: z.exactOptional(z.number()),
}) satisfies Codec<memoryShapes.MemoryCreateInput>;
export const MemorySearchInput = z.object({
  agent: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
}) satisfies Codec<memoryShapes.MemorySearchInput>;
export const MemoryDeleteInput = z.object({
  agent: z.string(),
  memory: z.string(),
}) satisfies Codec<memoryShapes.MemoryDeleteInput>;
export const NoteTypeSpec = z.object({
  noteType: NoteType,
  slug: z.string(),
  entryPath: z.string(),
  entryMime: z.string(),
  defaultDirs: z.array(z.string()),
  exportSuffix: z.string(),
}) satisfies Codec<noteShapes.NoteTypeSpec>;
export const NoteFileEncoding = z.enum(noteShapes.NoteFileEncodingValues) satisfies Codec<noteShapes.NoteFileEncoding>;
export const NoteVersion = z.object({
  version: z.number(),
  size: z.number(),
  note: z.string(),
  by: z.string(),
  byName: z.string(),
  at: z.number(),
}) satisfies Codec<noteShapes.NoteVersion>;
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
}) satisfies Codec<noteShapes.NoteCover>;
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
}) satisfies Codec<noteShapes.NoteCoverSetRequest>;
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
}) satisfies Codec<noteShapes.NoteAssetImportRequest>;
export const NotePreviewMinimapShape = z.object({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
  kind: z.string(),
  label: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NotePreviewMinimapShape>;
export const NotePreviewOutlineItem = z.object({
  depth: z.number(),
  text: z.string(),
  kind: z.string(),
  checked: z.exactOptional(z.boolean()),
}) satisfies Codec<noteShapes.NotePreviewOutlineItem>;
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
})]) satisfies Codec<noteShapes.NotePreview>;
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
}) satisfies Codec<noteShapes.Note>;
export const NoteFileMeta = z.object({
  path: z.string(),
  mime: z.string(),
  size: z.number(),
  hash: z.string(),
  updatedAt: z.number(),
}) satisfies Codec<noteShapes.NoteFileMeta>;
export const NoteAssetImportResult = z.object({
  note: Note,
  assetPath: z.string(),
  file: NoteFileMeta,
  cover: z.exactOptional(NoteCover),
  appendedBlockId: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteAssetImportResult>;
export const NotePdfPreset = z.enum(noteShapes.NotePdfPresetValues) satisfies Codec<noteShapes.NotePdfPreset>;
export const NoteExportPdfRequest = z.object({
  id: NoteId,
  version: z.exactOptional(z.number()),
  preset: z.exactOptional(NotePdfPreset),
  includeSpeakerNotes: z.exactOptional(z.boolean()),
}) satisfies Codec<noteShapes.NoteExportPdfRequest>;
export const NoteExportPdfResult = z.object({
  path: z.string(),
  url: z.string(),
  filename: z.string(),
  bytes: z.number(),
  pageCount: z.number(),
  bookmarkCount: z.number(),
}) satisfies Codec<noteShapes.NoteExportPdfResult>;
export const NotePreviewSwatch = z.object({
  name: z.string(),
  light: z.string(),
  dark: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NotePreviewSwatch>;
export const NotePreviewKpi = z.object({
  label: z.string(),
  value: z.string(),
}) satisfies Codec<noteShapes.NotePreviewKpi>;
export const NoteFileListRequest = z.object({
  id: NoteId,
  prefix: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteFileListRequest>;
export const NoteFileListResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  files: z.array(NoteFileMeta),
}) satisfies Codec<noteShapes.NoteFileListResult>;
export const NoteFileGetRequest = z.object({
  id: NoteId,
  path: z.string(),
  version: z.exactOptional(z.number()),
}) satisfies Codec<noteShapes.NoteFileGetRequest>;
export const NoteFileContent = z.object({
  noteId: NoteId,
  path: z.string(),
  mime: z.string(),
  encoding: NoteFileEncoding,
  content: z.string(),
  size: z.number(),
  hash: z.string(),
  updatedAt: z.number(),
}) satisfies Codec<noteShapes.NoteFileContent>;
export const NoteFileWriteItem = z.object({
  path: z.string(),
  content: z.string(),
  encoding: z.exactOptional(NoteFileEncoding),
  mime: z.exactOptional(z.string()),
  expectedHash: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteFileWriteItem>;
export const NoteFileWriteRequest = z.object({
  id: NoteId,
  files: z.array(NoteFileWriteItem),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
  announce: z.exactOptional(z.boolean()),
}) satisfies Codec<noteShapes.NoteFileWriteRequest>;
export const SuggestionChange = z.object({
  content: z.exactOptional(z.string()),
  patch: z.exactOptional(z.string()),
  target: z.exactOptional(z.string()),
  delete: z.exactOptional(z.boolean()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.SuggestionChange>;
export const SuggestionStatus = z.enum(noteShapes.SuggestionStatusValues) satisfies Codec<noteShapes.SuggestionStatus>;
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
}) satisfies Codec<noteShapes.Suggestion>;
export const NoteFileWriteResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  files: z.array(NoteFileMeta),
  frontiers: z.exactOptional(z.string()),
  suggestions: z.exactOptional(z.array(Suggestion)),
}) satisfies Codec<noteShapes.NoteFileWriteResult>;
export const NoteFileDeleteRequest = z.object({
  id: NoteId,
  path: z.string(),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteFileDeleteRequest>;
export const NoteFileDeleteResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  path: z.string(),
  frontiers: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteFileDeleteResult>;
export const NoteTypeInfo = z.object({
  type: NoteType,
  title: z.string(),
  summary: z.string(),
  entry: z.string(),
  references: z.array(z.string()),
}) satisfies Codec<noteShapes.NoteTypeInfo>;
export const NoteTypeReadRequest = z.object({
  type: NoteType,
  reference: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteTypeReadRequest>;
export const NoteTypeGuide = z.object({
  type: NoteType,
  title: z.string(),
  reference: z.string().nullable(),
  content: z.string(),
  references: z.array(z.string()),
}) satisfies Codec<noteShapes.NoteTypeGuide>;
export const NoteRequest = z.object({
  title: z.string(),
  noteType: NoteType,
  parentId: z.exactOptional(NoteId),
  sortOrder: z.exactOptional(z.number()),
  inTree: z.exactOptional(z.boolean()),
  content: z.exactOptional(z.string()),
  files: z.exactOptional(z.array(NoteFileWriteItem)),
  announce: z.exactOptional(z.boolean()),
  note: z.exactOptional(z.string()),
  channel: z.exactOptional(z.string()),
  issue: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteRequest>;
export const NoteVersionRequest = z.object({
  id: NoteId,
  content: z.exactOptional(z.string()),
  note: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteVersionRequest>;
export const NoteUpdateRequest = z.object({
  id: NoteId,
  title: z.exactOptional(z.string()),
  parentId: z.exactOptional(z.string()),
  sortOrder: z.exactOptional(z.number()),
  inTree: z.exactOptional(z.boolean()),
  issue: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteUpdateRequest>;
export const NoteListRequest = z.object({
  channel: z.exactOptional(z.string()),
  issue: z.exactOptional(z.string()),
  noteType: z.exactOptional(NoteType),
  parentId: z.exactOptional(NoteId),
}) satisfies Codec<noteShapes.NoteListRequest>;
export const NoteReadRequest = z.object({
  id: NoteId,
  version: z.exactOptional(z.number()),
}) satisfies Codec<noteShapes.NoteReadRequest>;
export const NoteContent = z.object({
  version: z.number(),
  content: z.string(),
}) satisfies Codec<noteShapes.NoteContent>;
export const NoteGetInput = z.object({
  id: NoteId,
}) satisfies Codec<noteShapes.NoteGetInput>;
export const NoteDeleteInput = z.object({
  id: NoteId,
}) satisfies Codec<noteShapes.NoteDeleteInput>;
export const NoteFollowPayload = z.object({
  id: NoteId,
  after: z.number(),
}) satisfies Codec<noteShapes.NoteFollowPayload>;
export const NoteEvent = z.discriminatedUnion("_tag", [z.object({
  _tag: z.literal("Files"),
  seq: z.number(),
  files: z.array(NoteFileMeta),
  deleted: z.array(z.string()),
  origin: z.exactOptional(z.string()),
  frontiers: z.exactOptional(z.string()),
}), z.object({
  _tag: z.literal("Reset"),
})]) satisfies Codec<noteShapes.NoteEvent>;
export const SuggestionCreate = z.object({
  path: z.string(),
  baseRev: z.number(),
  baseHash: z.exactOptional(z.string()),
  change: SuggestionChange,
  cursorStart: z.exactOptional(z.string()),
  cursorEnd: z.exactOptional(z.string()),
  startOffset: z.exactOptional(z.number()),
  endOffset: z.exactOptional(z.number()),
}) satisfies Codec<noteShapes.SuggestionCreate>;
export const SuggestionEventKind = z.enum(noteShapes.SuggestionEventKindValues) satisfies Codec<noteShapes.SuggestionEventKind>;
export const SuggestionEvent = z.object({
  _tag: SuggestionEventKind,
  suggestions: z.array(Suggestion),
}) satisfies Codec<noteShapes.SuggestionEvent>;
export const NoteSuggestionListInput = z.object({
  id: NoteId,
}) satisfies Codec<noteShapes.NoteSuggestionListInput>;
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
}) satisfies Codec<noteShapes.NoteSuggestionCreateInput>;
export const NoteSuggestionAcceptInput = z.object({
  id: NoteId,
  suggestion: SuggestionId,
}) satisfies Codec<noteShapes.NoteSuggestionAcceptInput>;
export const NoteSuggestionFollowPayload = z.object({
  id: NoteId,
}) satisfies Codec<noteShapes.NoteSuggestionFollowPayload>;
export const NotePresenceKind = z.enum(noteShapes.NotePresenceKindValues) satisfies Codec<noteShapes.NotePresenceKind>;
export const ViewportRect = z.object({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
  zoom: z.exactOptional(z.number()),
}) satisfies Codec<noteShapes.ViewportRect>;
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
  path: z.exactOptional(z.string()),
  viewport: z.exactOptional(ViewportRect),
  sessionId: z.exactOptional(SessionId),
  updatedAt: z.number(),
}) satisfies Codec<noteShapes.NotePresence>;
export const NotePresenceUpdateRequest = z.object({
  id: NoteId,
  presence: z.exactOptional(NotePresence),
  peerId: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NotePresenceUpdateRequest>;
export const NotePresenceFollowRequest = z.object({
  id: NoteId,
}) satisfies Codec<noteShapes.NotePresenceFollowRequest>;
export const NotePresenceEvent = z.discriminatedUnion("_tag", [z.object({
  _tag: z.literal("Snapshot"),
  peers: z.array(NotePresence),
}), z.object({
  _tag: z.literal("Upsert"),
  peer: NotePresence,
}), z.object({
  _tag: z.literal("Remove"),
  peerId: z.string(),
})]) satisfies Codec<noteShapes.NotePresenceEvent>;
export const NoteHistoryEntry = z.object({
  frontiers: z.string(),
  author: z.string(),
  agent: z.exactOptional(z.string()),
  sessionId: z.exactOptional(SessionId),
  turn: z.exactOptional(z.number()),
  origin: z.string(),
  summary: z.exactOptional(z.string()),
  at: z.number(),
}) satisfies Codec<noteShapes.NoteHistoryEntry>;
export const NoteHistoryListRequest = z.object({
  id: NoteId,
  limit: z.exactOptional(z.number()),
}) satisfies Codec<noteShapes.NoteHistoryListRequest>;
export const NoteHistoryPreviewRequest = z.object({
  id: NoteId,
  frontiers: z.string(),
}) satisfies Codec<noteShapes.NoteHistoryPreviewRequest>;
export const NoteHistoryPreviewResult = z.object({
  noteId: NoteId,
  noteType: NoteType,
  frontiers: z.string(),
  entry: z.exactOptional(NoteHistoryEntry),
  files: z.array(NoteFileContent),
}) satisfies Codec<noteShapes.NoteHistoryPreviewResult>;
export const NoteHistoryRestoreRequest = z.object({
  id: NoteId,
  frontiers: z.string(),
  note: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteHistoryRestoreRequest>;
export const NoteHistoryForkRequest = z.object({
  id: NoteId,
  frontiers: z.string(),
  title: z.exactOptional(z.string()),
  channel: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteHistoryForkRequest>;
export const NoteHistoryUndoOriginRequest = z.object({
  id: NoteId,
  origin: z.string(),
}) satisfies Codec<noteShapes.NoteHistoryUndoOriginRequest>;
export const NoteHistoryCompactRequest = z.object({
  id: NoteId,
}) satisfies Codec<noteShapes.NoteHistoryCompactRequest>;
export const NoteCollabExportRequest = z.object({
  id: NoteId,
  versionVector: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteCollabExportRequest>;
export const NoteCollabExportResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  versionVector: z.string(),
  frontiers: z.string(),
  snapshot: z.boolean(),
  update: z.string(),
}) satisfies Codec<noteShapes.NoteCollabExportResult>;
export const NoteCollabImportRequest = z.object({
  id: NoteId,
  update: z.string(),
  clientVersionVector: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteCollabImportRequest>;
export const NoteCollabImportResult = z.object({
  noteId: NoteId,
  seq: z.number(),
  versionVector: z.string(),
  frontiers: z.string(),
  files: z.array(NoteFileMeta),
  deleted: z.array(z.string()),
  serverUpdate: z.exactOptional(z.string()),
  serverSnapshot: z.exactOptional(z.boolean()),
}) satisfies Codec<noteShapes.NoteCollabImportResult>;
export const EntityKind = z.enum(noteShapes.EntityKindValues) satisfies Codec<noteShapes.EntityKind>;
export const RelationKind = z.enum(noteShapes.RelationKindValues) satisfies Codec<noteShapes.RelationKind>;
export const LinkOrigin = z.enum(noteShapes.LinkOriginValues) satisfies Codec<noteShapes.LinkOrigin>;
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
})]) satisfies Codec<noteShapes.EntityRef>;
export const NoteLinkRef = z.object({
  kind: EntityKind,
  id: z.string(),
  relation: RelationKind,
  title: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteLinkRef>;
export const NoteTreeMoveRequest = z.object({
  id: NoteId,
  parentId: z.exactOptional(NoteId),
  sortOrder: z.number(),
}) satisfies Codec<noteShapes.NoteTreeMoveRequest>;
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
}) satisfies Codec<noteShapes.EntityLink>;
export const EntityLinkListRequest = z.object({
  entityKind: EntityKind,
  entityId: z.string(),
  kind: z.exactOptional(RelationKind),
  origin: z.exactOptional(LinkOrigin),
}) satisfies Codec<noteShapes.EntityLinkListRequest>;
export const EntityLinkListResult = z.object({
  outgoing: z.array(EntityLink),
  backlinks: z.array(EntityLink),
}) satisfies Codec<noteShapes.EntityLinkListResult>;
export const EntityLinkUpsertRequest = z.object({
  source: EntityRef,
  kind: RelationKind,
  target: EntityRef,
  origin: z.exactOptional(LinkOrigin),
  reason: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.EntityLinkUpsertRequest>;
export const EntityLinkDeleteRequest = z.object({
  source: EntityRef,
  kind: RelationKind,
  target: EntityRef,
}) satisfies Codec<noteShapes.EntityLinkDeleteRequest>;
export const MediaAnnotationKind = z.enum(noteShapes.MediaAnnotationKindValues) satisfies Codec<noteShapes.MediaAnnotationKind>;
export const MediaAnnotationSeverity = z.enum(noteShapes.MediaAnnotationSeverityValues) satisfies Codec<noteShapes.MediaAnnotationSeverity>;
export const MediaAnnotationStatus = z.enum(noteShapes.MediaAnnotationStatusValues) satisfies Codec<noteShapes.MediaAnnotationStatus>;
export const MediaAnnotationSide = z.enum(noteShapes.MediaAnnotationSideValues) satisfies Codec<noteShapes.MediaAnnotationSide>;
export const MediaAnnotationRect = z.object({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
}) satisfies Codec<noteShapes.MediaAnnotationRect>;
export const MediaAnnotationPoint = z.object({
  x: z.number(),
  y: z.number(),
}) satisfies Codec<noteShapes.MediaAnnotationPoint>;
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
}) satisfies Codec<noteShapes.MediaAnnotation>;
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
}) satisfies Codec<noteShapes.MediaAnnotationSummary>;
export const BaseAnnotationRef = z.object({
  noteId: NoteId,
  blockId: z.string(),
  annotationId: z.string(),
  number: z.exactOptional(z.number()),
}) satisfies Codec<noteShapes.BaseAnnotationRef>;
export const ReviewSyncDirection = z.enum(noteShapes.ReviewSyncDirectionValues) satisfies Codec<noteShapes.ReviewSyncDirection>;
export const NoteAnnotationUpsertRequest = z.object({
  id: NoteId,
  blockId: z.exactOptional(z.string()),
  annotation: MediaAnnotation,
  baseNoteId: z.exactOptional(NoteId),
  baseSheetId: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteAnnotationUpsertRequest>;
export const NoteAnnotationDeleteRequest = z.object({
  id: NoteId,
  blockId: z.exactOptional(z.string()),
  annotationId: z.string(),
  baseNoteId: z.exactOptional(NoteId),
  baseSheetId: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteAnnotationDeleteRequest>;
export const NoteAnnotationMutationResult = z.object({
  noteId: NoteId,
  blockId: z.exactOptional(z.string()),
  annotations: z.array(MediaAnnotation),
  summary: MediaAnnotationSummary,
  syncedBaseNoteId: z.exactOptional(NoteId),
  syncedBaseRowId: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteAnnotationMutationResult>;
export const NoteReviewSyncRequest = z.object({
  id: NoteId,
  baseNoteId: z.exactOptional(NoteId),
  sheetId: z.exactOptional(z.string()),
  spawnIssueRepo: z.exactOptional(z.string()),
  direction: z.exactOptional(ReviewSyncDirection),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteReviewSyncRequest>;
export const BaseAgentColumnConfig = z.object({
  agentId: z.exactOptional(z.string()),
  promptTemplate: z.string(),
  targetColumnId: z.exactOptional(z.string()),
  spawnIssueRepo: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.BaseAgentColumnConfig>;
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
})]) satisfies Codec<noteShapes.BaseCellValue>;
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
}) satisfies Codec<noteShapes.BaseColumnConstraints>;
export const BaseColumnKind = z.enum(noteShapes.BaseColumnKindValues) satisfies Codec<noteShapes.BaseColumnKind>;
export const BaseSelectOption = z.object({
  value: z.string(),
  label: z.exactOptional(z.string()),
  color: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.BaseSelectOption>;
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
}) satisfies Codec<noteShapes.BaseColumn>;
export const BaseDecoration = z.object({
  coverAsset: z.exactOptional(z.string()),
  coverFocalY: z.exactOptional(z.number()),
  icon: z.exactOptional(z.string()),
  accent: z.exactOptional(z.string()),
  subtitle: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.BaseDecoration>;
export const BaseGroupSnapshot = z.object({
  key: z.string(),
  label: z.string(),
  rowIds: z.array(z.string()),
  count: z.number(),
  cell: z.exactOptional(BaseCellValue),
  uncategorized: z.exactOptional(z.boolean()),
}) satisfies Codec<noteShapes.BaseGroupSnapshot>;
export const BaseRow = z.object({
  id: z.string(),
  cells: z.record(z.string(), BaseCellValue),
  noteId: NoteId,
  annotationRef: z.exactOptional(BaseAnnotationRef),
  createdAt: z.number(),
  updatedAt: z.number(),
}) satisfies Codec<noteShapes.BaseRow>;
export const BaseSheetMeta = z.object({
  id: z.string(),
  name: z.string(),
  rowCount: z.number(),
}) satisfies Codec<noteShapes.BaseSheetMeta>;
export const BaseSummaryOp = z.enum(noteShapes.BaseSummaryOpValues) satisfies Codec<noteShapes.BaseSummaryOp>;
export const BaseSummaryResult = z.object({
  columnId: z.string(),
  op: BaseSummaryOp,
  value: z.string(),
}) satisfies Codec<noteShapes.BaseSummaryResult>;
export const BaseTimelineBar = z.object({
  rowId: z.string(),
  startMs: z.number(),
  endMs: z.number(),
  leftPct: z.number(),
  widthPct: z.number(),
}) satisfies Codec<noteShapes.BaseTimelineBar>;
export const BaseTimelineTick = z.object({
  key: z.string(),
  label: z.string(),
  leftPct: z.number(),
}) satisfies Codec<noteShapes.BaseTimelineTick>;
export const BaseTimelineSpan = z.object({
  dateColumnId: z.exactOptional(z.string()),
  minMs: z.number(),
  maxMs: z.number(),
  ticks: z.array(BaseTimelineTick),
  bars: z.array(BaseTimelineBar),
}) satisfies Codec<noteShapes.BaseTimelineSpan>;
export const BaseTimeline = z.object({
  week: BaseTimelineSpan,
  month: BaseTimelineSpan,
}) satisfies Codec<noteShapes.BaseTimeline>;
export const BaseFilterConjunction = z.enum(noteShapes.BaseFilterConjunctionValues) satisfies Codec<noteShapes.BaseFilterConjunction>;
export const BaseFilterOp = z.enum(noteShapes.BaseFilterOpValues) satisfies Codec<noteShapes.BaseFilterOp>;
export const BaseFilterRule = z.object({
  columnId: z.string(),
  op: BaseFilterOp,
  value: z.exactOptional(z.string()),
  values: z.exactOptional(z.array(z.string())),
}) satisfies Codec<noteShapes.BaseFilterRule>;
export const BaseFilterGroup: Codec<noteShapes.BaseFilterGroup> = z.lazy((): Codec<noteShapes.BaseFilterGroup> => z.object({
  conjunction: BaseFilterConjunction,
  rules: z.array(BaseFilterRule),
  groups: z.exactOptional(z.array(BaseFilterGroup)),
}));
export const BaseGalleryAspectRatio = z.enum(noteShapes.BaseGalleryAspectRatioValues) satisfies Codec<noteShapes.BaseGalleryAspectRatio>;
export const BaseGalleryCardSize = z.enum(noteShapes.BaseGalleryCardSizeValues) satisfies Codec<noteShapes.BaseGalleryCardSize>;
export const BaseGalleryFit = z.enum(noteShapes.BaseGalleryFitValues) satisfies Codec<noteShapes.BaseGalleryFit>;
export const BaseGalleryConfig = z.object({
  coverColumnId: z.exactOptional(z.string()),
  aspectRatio: z.exactOptional(BaseGalleryAspectRatio),
  fit: z.exactOptional(BaseGalleryFit),
  cardSize: z.exactOptional(BaseGalleryCardSize),
  visibleColumns: z.exactOptional(z.array(z.string())),
  showSubtitle: z.exactOptional(z.boolean()),
}) satisfies Codec<noteShapes.BaseGalleryConfig>;
export const BaseSortRule = z.object({
  columnId: z.string(),
  desc: z.boolean(),
}) satisfies Codec<noteShapes.BaseSortRule>;
export const BaseSummaryConfig = z.object({
  columnId: z.string(),
  op: BaseSummaryOp,
}) satisfies Codec<noteShapes.BaseSummaryConfig>;
export const BaseViewKind = z.enum(noteShapes.BaseViewKindValues) satisfies Codec<noteShapes.BaseViewKind>;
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
}) satisfies Codec<noteShapes.BaseViewConfig>;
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
}) satisfies Codec<noteShapes.BaseViewSnapshot>;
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
}) satisfies Codec<noteShapes.NoteReviewSyncResult>;
export const DocKpiItem = z.object({
  label: z.string(),
  value: z.string(),
  delta: z.exactOptional(z.string()),
  tone: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.DocKpiItem>;
export const DocChartSeries = z.object({
  name: z.string(),
  data: z.array(z.number()),
}) satisfies Codec<noteShapes.DocChartSeries>;
export const EmbedDisplayMode = z.enum(noteShapes.EmbedDisplayModeValues) satisfies Codec<noteShapes.EmbedDisplayMode>;
export const EmbedKind = z.enum(noteShapes.EmbedKindValues) satisfies Codec<noteShapes.EmbedKind>;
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
}) satisfies Codec<noteShapes.EmbedMeta>;
export const SvgArtifactStep = z.object({
  step: z.number(),
  title: z.string(),
  summary: z.exactOptional(z.string()),
  focusNodes: z.exactOptional(z.array(z.string())),
}) satisfies Codec<noteShapes.SvgArtifactStep>;
export const SvgNodeAnnotation = z.object({
  nodeId: z.string(),
  title: z.string(),
  detail: z.string(),
  badge: z.exactOptional(z.string()),
  link: z.exactOptional(z.string()),
  statePatchJson: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.SvgNodeAnnotation>;
export const DocBlock: Codec<noteShapes.DocBlock> = z.lazy((): Codec<noteShapes.DocBlock> => z.intersection(z.object({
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
  type: z.literal("list"),
  ordered: z.boolean(),
  items: z.array(z.string()),
}), z.object({
  type: z.literal("todo"),
  checked: z.boolean(),
  text: z.string(),
}), z.object({
  type: z.literal("callout"),
  tone: z.string(),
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
  kind: z.string(),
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
  mediaKind: z.string(),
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
  status: z.exactOptional(z.string()),
  tag: z.exactOptional(z.string()),
  limit: z.exactOptional(z.number()),
}), z.object({
  type: z.literal("columns"),
  columns: z.array(DocColumn),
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
  text: z.string(),
}), z.object({
  type: z.literal("table"),
  headers: z.array(z.string()),
  rows: z.array(z.array(z.string())),
  alignments: z.exactOptional(z.array(z.string())),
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
  type: z.literal("typst"),
  source: z.string(),
  title: z.exactOptional(z.string()),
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
  propsJson: z.exactOptional(z.string()),
  stateKey: z.exactOptional(z.string()),
  height: z.exactOptional(z.number()),
})])));
export const DocColumn: Codec<noteShapes.DocColumn> = z.lazy((): Codec<noteShapes.DocColumn> => z.object({
  blocks: z.array(DocBlock),
  widthRatio: z.exactOptional(z.number()),
}));
export const NoteEmbedUnfurlRequest = z.object({
  url: z.string(),
}) satisfies Codec<noteShapes.NoteEmbedUnfurlRequest>;
export const BlockKind = z.discriminatedUnion("type", [z.object({
  type: z.literal("prose"),
  text: z.string(),
}), z.object({
  type: z.literal("heading"),
  level: z.number(),
  text: z.string(),
}), z.object({
  type: z.literal("list"),
  ordered: z.boolean(),
  items: z.array(z.string()),
}), z.object({
  type: z.literal("todo"),
  checked: z.boolean(),
  text: z.string(),
}), z.object({
  type: z.literal("callout"),
  tone: z.string(),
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
  kind: z.string(),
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
  mediaKind: z.string(),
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
  status: z.exactOptional(z.string()),
  tag: z.exactOptional(z.string()),
  limit: z.exactOptional(z.number()),
}), z.object({
  type: z.literal("columns"),
  columns: z.array(DocColumn),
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
  text: z.string(),
}), z.object({
  type: z.literal("table"),
  headers: z.array(z.string()),
  rows: z.array(z.array(z.string())),
  alignments: z.exactOptional(z.array(z.string())),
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
  type: z.literal("typst"),
  source: z.string(),
  title: z.exactOptional(z.string()),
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
  propsJson: z.exactOptional(z.string()),
  stateKey: z.exactOptional(z.string()),
  height: z.exactOptional(z.number()),
})]) satisfies Codec<noteShapes.BlockKind>;
export const DocView = z.object({
  noteId: NoteId,
  title: z.string(),
  blocks: z.array(DocBlock),
  slideCount: z.number(),
  wordCount: z.number(),
  extractedLinks: z.array(NoteLinkRef),
  annotationSummary: z.exactOptional(MediaAnnotationSummary),
}) satisfies Codec<noteShapes.DocView>;
export const DocMutationOp = z.discriminatedUnion("op", [z.object({
  op: z.literal("insertBlock"),
  block: DocBlock,
  parentId: z.exactOptional(z.string()),
  columnIndex: z.exactOptional(z.number()),
  afterBlockId: z.exactOptional(z.string()),
}), z.object({
  op: z.literal("updateBlock"),
  block: DocBlock,
}), z.object({
  op: z.literal("moveBlock"),
  blockId: z.string(),
  parentId: z.exactOptional(z.string()),
  columnIndex: z.exactOptional(z.number()),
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
})]) satisfies Codec<noteShapes.DocMutationOp>;
export const NoteDocViewRequest = z.object({
  id: NoteId,
}) satisfies Codec<noteShapes.NoteDocViewRequest>;
export const NoteDocAppendBlockRequest = z.object({
  id: NoteId,
  block: DocBlock,
  afterBlockId: z.exactOptional(z.string()),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteDocAppendBlockRequest>;
export const NoteDocApplyOpsRequest = z.object({
  id: NoteId,
  ops: z.array(DocMutationOp),
  origin: z.exactOptional(z.string()),
  summary: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.NoteDocApplyOpsRequest>;
export const BaseSheet = z.object({
  id: z.string(),
  name: z.string(),
  columns: z.array(BaseColumn),
  rows: z.array(BaseRow),
  views: z.array(BaseViewConfig),
  decoration: z.exactOptional(BaseDecoration),
}) satisfies Codec<noteShapes.BaseSheet>;
export const BaseViewRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  viewId: z.exactOptional(z.string()),
  query: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.BaseViewRequest>;
export const BaseUpsertRowRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  rowId: z.exactOptional(z.string()),
  cells: z.record(z.string(), BaseCellValue),
  clearCells: z.exactOptional(z.array(z.string())),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.BaseUpsertRowRequest>;
export const BaseTemplateKind = z.enum(noteShapes.BaseTemplateKindValues) satisfies Codec<noteShapes.BaseTemplateKind>;
export const BaseMutateOp = z.enum(noteShapes.BaseMutateOpValues) satisfies Codec<noteShapes.BaseMutateOp>;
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
}) satisfies Codec<noteShapes.BaseCreateRequest>;
export const BaseCreateResult = z.object({
  note: Note,
  snapshot: BaseViewSnapshot,
}) satisfies Codec<noteShapes.BaseCreateResult>;
export const BaseColumnMutateRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  op: BaseMutateOp,
  column: z.exactOptional(BaseColumn),
  columnId: z.exactOptional(z.string()),
  columnIds: z.exactOptional(z.array(z.string())),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.BaseColumnMutateRequest>;
export const BaseViewMutateRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  op: BaseMutateOp,
  view: z.exactOptional(BaseViewConfig),
  viewId: z.exactOptional(z.string()),
  sheetDecoration: z.exactOptional(BaseDecoration),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.BaseViewMutateRequest>;
export const BaseRowMutateItem = z.object({
  rowId: z.exactOptional(z.string()),
  cells: z.record(z.string(), BaseCellValue),
  docBlocks: z.exactOptional(z.array(DocBlock)),
  coverAssetPath: z.exactOptional(z.string()),
  coverColumnId: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.BaseRowMutateItem>;
export const BaseRowMutateRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  op: BaseMutateOp,
  rows: z.exactOptional(z.array(BaseRowMutateItem)),
  rowIds: z.exactOptional(z.array(z.string())),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.BaseRowMutateRequest>;
export const BaseRunAgentColumnRequest = z.object({
  id: NoteId,
  sheetId: z.exactOptional(z.string()),
  columnId: z.string(),
  rowIds: z.exactOptional(z.array(z.string())),
  origin: z.exactOptional(z.string()),
}) satisfies Codec<noteShapes.BaseRunAgentColumnRequest>;
export const BaseRunAgentColumnResult = z.object({
  noteId: NoteId,
  sheetId: z.string(),
  columnId: z.string(),
  executed: z.number(),
  updatedRowIds: z.array(z.string()),
  spawnedIssueIds: z.array(z.string()),
}) satisfies Codec<noteShapes.BaseRunAgentColumnResult>;
export const ModelCapability = z.enum(providerShapes.ModelCapabilityValues) satisfies Codec<providerShapes.ModelCapability>;
export const ProviderModel = z.object({
  id: z.string(),
  owner: z.string(),
  capabilities: z.array(ModelCapability),
  contextWindow: z.exactOptional(z.number()),
  inputPriceUsd: z.exactOptional(z.number()),
  outputPriceUsd: z.exactOptional(z.number()),
}) satisfies Codec<providerShapes.ProviderModel>;
export const ProviderConnectionAdapter = z.enum(providerShapes.ProviderConnectionAdapterValues) satisfies Codec<providerShapes.ProviderConnectionAdapter>;
export const WebSearchEngine = z.enum(providerShapes.WebSearchEngineValues) satisfies Codec<providerShapes.WebSearchEngine>;
export const WebSearchConfig = z.object({
  engine: WebSearchEngine,
  key: KeyStatus,
  baseUrl: z.exactOptional(z.string()),
}) satisfies Codec<providerShapes.WebSearchConfig>;
export const WebSearchUpdate = z.object({
  engine: WebSearchEngine,
  key: z.exactOptional(z.string().nullable()),
  baseUrl: z.exactOptional(z.string().nullable()),
}) satisfies Codec<providerShapes.WebSearchUpdate>;
export const ProviderVerificationStatus = z.enum(providerShapes.ProviderVerificationStatusValues) satisfies Codec<providerShapes.ProviderVerificationStatus>;
export const ProviderVerification = z.object({
  status: ProviderVerificationStatus,
  checkedAt: z.exactOptional(z.number()),
  error: z.exactOptional(z.string()),
}) satisfies Codec<providerShapes.ProviderVerification>;
export const ProviderConnection = z.object({
  id: z.string(),
  name: z.string(),
  adapter: ProviderConnectionAdapter,
  enabled: z.boolean(),
  key: KeyStatus,
  baseUrl: z.exactOptional(z.string()),
  models: z.array(ProviderModel),
  verification: z.exactOptional(ProviderVerification),
}) satisfies Codec<providerShapes.ProviderConnection>;
export const ProviderBinding = z.object({
  connection: z.string(),
  model: z.string(),
}) satisfies Codec<providerShapes.ProviderBinding>;
export const ProviderScene = z.enum(providerShapes.ProviderSceneValues) satisfies Codec<providerShapes.ProviderScene>;
export const ProviderScenePolicy = z.object({
  scene: ProviderScene,
  fallbacks: z.array(ProviderBinding),
  webSearch: z.exactOptional(z.boolean()),
}) satisfies Codec<providerShapes.ProviderScenePolicy>;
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
}) satisfies Codec<providerShapes.ProviderStatus>;
export const ProviderConnectionUpdate = z.object({
  id: z.string(),
  name: z.string(),
  adapter: ProviderConnectionAdapter,
  enabled: z.boolean(),
  key: z.exactOptional(z.string().nullable()),
  baseUrl: z.exactOptional(z.string().nullable()),
}) satisfies Codec<providerShapes.ProviderConnectionUpdate>;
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
}) satisfies Codec<providerShapes.ProviderUpdate>;
export const ProviderVerifyRequest = z.object({
  connection: z.string(),
  revision: z.number(),
}) satisfies Codec<providerShapes.ProviderVerifyRequest>;
export const ProviderVoiceRequest = z.object({
  connection: z.string(),
  revision: z.number(),
  limit: z.exactOptional(z.number()),
  offset: z.exactOptional(z.number()),
  after: z.exactOptional(z.string()),
  status: z.exactOptional(z.string()),
}) satisfies Codec<providerShapes.ProviderVoiceRequest>;
export const ProviderVoiceListingVoices = z.object({
  id: z.string(),
  name: z.string(),
  createdAtSeconds: z.number(),
}) satisfies Codec<providerShapes.ProviderVoiceListingVoices>;
export const ProviderVoiceListing = z.object({
  connection: z.string(),
  revision: z.number(),
  voices: z.array(ProviderVoiceListingVoices),
  hasMore: z.boolean(),
  nextCursor: z.string().nullable(),
}) satisfies Codec<providerShapes.ProviderVoiceListing>;
export const RemotePlatform = z.enum(remoteShapes.RemotePlatformValues) satisfies Codec<remoteShapes.RemotePlatform>;
export const RemoteDeviceSummary = z.object({
  id: z.string(),
  name: z.string(),
  platform: RemotePlatform,
  scope: z.string(),
  createdAt: z.number(),
  lastSeenAt: z.exactOptional(z.number()),
  revokedAt: z.exactOptional(z.number()),
}) satisfies Codec<remoteShapes.RemoteDeviceSummary>;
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
}) satisfies Codec<remoteShapes.RemoteStatus>;
export const RemoteEnableRequest = z.object({
  bindAddr: z.exactOptional(z.string()),
  port: z.exactOptional(z.number()),
}) satisfies Codec<remoteShapes.RemoteEnableRequest>;
export const RemotePairCode = z.object({
  code: z.string(),
  pairUrl: z.string(),
  url: z.string(),
  expiresAt: z.number(),
  scope: z.exactOptional(z.string()),
}) satisfies Codec<remoteShapes.RemotePairCode>;
export const RemotePairExchangeRequest = z.object({
  code: z.string(),
  deviceName: z.string(),
  platform: RemotePlatform,
  scope: z.exactOptional(z.string()),
}) satisfies Codec<remoteShapes.RemotePairExchangeRequest>;
export const RemotePairExchangeResult = z.object({
  device: RemoteDeviceSummary,
  token: z.string(),
  serverName: z.string(),
  version: z.string(),
}) satisfies Codec<remoteShapes.RemotePairExchangeResult>;
export const RemoteDeviceRevokeRequest = z.object({
  id: z.string(),
}) satisfies Codec<remoteShapes.RemoteDeviceRevokeRequest>;
export const RemoteWhoami = z.object({
  device: z.exactOptional(RemoteDeviceSummary),
  caller: z.string(),
  serverName: z.string(),
  version: z.string(),
  channel: z.string(),
}) satisfies Codec<remoteShapes.RemoteWhoami>;
export const GitHubAuthMode = z.enum(repoShapes.GitHubAuthModeValues) satisfies Codec<repoShapes.GitHubAuthMode>;
export const GitHubStatus = z.object({
  installed: z.boolean(),
  version: z.exactOptional(z.string()),
  loggedIn: z.boolean(),
  account: z.exactOptional(z.string()),
  authMode: GitHubAuthMode,
  reason: z.string(),
  checkedAt: z.number(),
}) satisfies Codec<repoShapes.GitHubStatus>;
export const DayCount = z.object({
  day: z.string(),
  commits: z.number(),
}) satisfies Codec<repoShapes.DayCount>;
export const Author = z.object({
  name: z.string(),
  commits: z.number(),
}) satisfies Codec<repoShapes.Author>;
export const RepoActivity = z.object({
  repo: z.string(),
  at: z.number(),
  days: z.array(DayCount),
  authors: z.array(Author),
  total: z.number(),
  first: z.exactOptional(z.number()),
  last: z.exactOptional(z.number()),
}) satisfies Codec<repoShapes.RepoActivity>;
export const LanguageCount = z.object({
  name: z.string(),
  files: z.number(),
  code: z.number(),
  comments: z.number(),
  blanks: z.number(),
}) satisfies Codec<repoShapes.LanguageCount>;
export const RepoLanguages = z.object({
  repo: z.string(),
  at: z.number(),
  languages: z.array(LanguageCount),
}) satisfies Codec<repoShapes.RepoLanguages>;
export const RepoStack = z.object({
  name: z.string(),
  label: z.string(),
  test: z.exactOptional(z.string()),
  lint: z.exactOptional(z.string()),
  build: z.exactOptional(z.string()),
}) satisfies Codec<repoShapes.RepoStack>;
export const TemplateKind = z.object({
  id: z.string(),
  name: z.string(),
  icon: z.string(),
  templates: z.array(IssueTemplate),
}) satisfies Codec<repoShapes.TemplateKind>;
export const RepoTemplates = z.object({
  repo: z.string(),
  stack: RepoStack,
  recent: z.array(z.string()),
  kinds: z.array(TemplateKind),
}) satisfies Codec<repoShapes.RepoTemplates>;
export const PullRequestCapability = z.object({
  available: z.boolean(),
  reason: z.string(),
}) satisfies Codec<repoShapes.PullRequestCapability>;
export const RepoSummary = z.object({
  name: z.string(),
  path: z.string(),
  git: z.boolean(),
  external: z.boolean(),
  last: z.exactOptional(z.number()),
  maxSessions: z.number(),
  pullRequest: PullRequestCapability,
  health: z.exactOptional(RepoHealth),
}) satisfies Codec<repoShapes.RepoSummary>;
export const NewRepo = z.object({
  name: z.string(),
  github: z.exactOptional(z.string()),
}) satisfies Codec<repoShapes.NewRepo>;
export const MountRepo = z.object({
  path: z.string(),
  name: z.exactOptional(z.string()),
  initGit: z.exactOptional(z.boolean()),
}) satisfies Codec<repoShapes.MountRepo>;
export const RepoUnmountInput = z.object({
  id: z.string(),
}) satisfies Codec<repoShapes.RepoUnmountInput>;
export const Commit = z.object({
  hash: z.string(),
  subject: z.string(),
  at: z.number(),
}) satisfies Codec<repoShapes.Commit>;
export const UncommittedItem = z.object({
  path: z.string(),
  status: z.string(),
}) satisfies Codec<repoShapes.UncommittedItem>;
export const SubmitBranch = z.object({
  cwd: z.string(),
  branch: z.string(),
  sha: z.string(),
  base: z.string(),
  title: z.string(),
  body: z.string(),
  dryRun: z.exactOptional(z.boolean()),
}) satisfies Codec<repoShapes.SubmitBranch>;
export const PublishPlatform = z.enum(repoShapes.PublishPlatformValues) satisfies Codec<repoShapes.PublishPlatform>;
export const BranchCheck = z.enum(repoShapes.BranchCheckValues) satisfies Codec<repoShapes.BranchCheck>;
export const BranchPublicationState = z.enum(repoShapes.BranchPublicationStateValues) satisfies Codec<repoShapes.BranchPublicationState>;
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
}) satisfies Codec<repoShapes.BranchPublication>;
export const ChangedFile = z.object({
  path: z.string(),
  status: z.string(),
  added: z.number(),
  removed: z.number(),
  patch: z.exactOptional(z.string()),
}) satisfies Codec<repoShapes.ChangedFile>;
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
}) satisfies Codec<repoShapes.Changes>;
export const RepoLanguageListInput = z.object({
  id: z.string(),
}) satisfies Codec<repoShapes.RepoLanguageListInput>;
export const RepoTemplateListInput = z.object({
  id: z.string(),
}) satisfies Codec<repoShapes.RepoTemplateListInput>;
export const RepoActivityGetInput = z.object({
  id: z.string(),
}) satisfies Codec<repoShapes.RepoActivityGetInput>;
export const RuntimeRefreshInput = z.object({
  id: z.string(),
}) satisfies Codec<runtimeShapes.RuntimeRefreshInput>;
export const RuntimeSettingUpdateInput = z.object({
  id: z.string(),
  enabled: z.boolean(),
  binPath: z.string(),
  defaultModel: z.string(),
  defaultEffort: z.string(),
  env: z.record(z.string(), z.string()),
  dailyBudget: z.exactOptional(z.number()),
  maxWorking: z.exactOptional(z.number()),
}) satisfies Codec<runtimeShapes.RuntimeSettingUpdateInput>;
export const McpHostId = z.enum(runtimeShapes.McpHostIdValues) satisfies Codec<runtimeShapes.McpHostId>;
export const McpTransportKind = z.enum(runtimeShapes.McpTransportKindValues) satisfies Codec<runtimeShapes.McpTransportKind>;
export const McpServerTransportKind = z.enum(runtimeShapes.McpServerTransportKindValues) satisfies Codec<runtimeShapes.McpServerTransportKind>;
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
})]) satisfies Codec<runtimeShapes.McpInstallStatus>;
export const McpHostInfo = z.object({
  id: McpHostId,
  label: z.string(),
  installed: z.boolean(),
  configPath: z.exactOptional(z.string()),
  projectRelPath: z.exactOptional(z.string()),
  status: McpInstallStatus,
  supportsHttp: z.boolean(),
  httpSnippet: z.exactOptional(z.string()),
}) satisfies Codec<runtimeShapes.McpHostInfo>;
export const McpListInput = z.object({
  repoPath: z.exactOptional(z.string()),
}) satisfies Codec<runtimeShapes.McpListInput>;
export const McpListResult = z.object({
  serverName: z.string(),
  httpUrl: z.exactOptional(z.string()),
  repoPath: z.exactOptional(z.string()),
  legacyGlobalHosts: z.exactOptional(z.array(McpHostId)),
  hosts: z.array(McpHostInfo),
}) satisfies Codec<runtimeShapes.McpListResult>;
export const McpInstallInput = z.object({
  host: McpHostId,
  repoPath: z.exactOptional(z.string()),
  gitExclude: z.exactOptional(z.boolean()),
}) satisfies Codec<runtimeShapes.McpInstallInput>;
export const McpUninstallInput = z.object({
  host: McpHostId,
  repoPath: z.exactOptional(z.string()),
  cleanupLegacyGlobal: z.exactOptional(z.boolean()),
}) satisfies Codec<runtimeShapes.McpUninstallInput>;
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
}) satisfies Codec<runtimeShapes.McpServerEntry>;
export const McpServerListInput = z.object({
  host: McpHostId,
}) satisfies Codec<runtimeShapes.McpServerListInput>;
export const McpServerListResult = z.object({
  host: McpHostId,
  configPath: z.exactOptional(z.string()),
  servers: z.array(McpServerEntry),
}) satisfies Codec<runtimeShapes.McpServerListResult>;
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
}) satisfies Codec<runtimeShapes.McpServerSaveInput>;
export const McpServerToggleInput = z.object({
  host: McpHostId,
  name: z.string(),
  enabled: z.boolean(),
}) satisfies Codec<runtimeShapes.McpServerToggleInput>;
export const McpServerRemoveInput = z.object({
  host: McpHostId,
  name: z.string(),
}) satisfies Codec<runtimeShapes.McpServerRemoveInput>;
export const SessionPermissionDecision = z.enum(sessionShapes.SessionPermissionDecisionValues) satisfies Codec<sessionShapes.SessionPermissionDecision>;
export const RunTriggerKind = z.enum(sessionShapes.RunTriggerKindValues) satisfies Codec<sessionShapes.RunTriggerKind>;
export const RunTrigger = z.object({
  kind: RunTriggerKind,
  message: z.exactOptional(z.string()),
  channel: z.exactOptional(z.string()),
  cron: z.exactOptional(z.string()),
  missed: z.exactOptional(z.boolean()),
}) satisfies Codec<sessionShapes.RunTrigger>;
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
}) satisfies Codec<sessionShapes.Run>;
export const SessionStopInput = z.object({
  id: z.string(),
}) satisfies Codec<sessionShapes.SessionStopInput>;
export const SessionListInput = z.object({
  profile: z.exactOptional(z.string()),
  controller: z.exactOptional(SessionController),
}) satisfies Codec<sessionShapes.SessionListInput>;
export const SessionGetInput = z.object({
  id: z.string(),
}) satisfies Codec<sessionShapes.SessionGetInput>;
export const SessionEventListInput = z.object({
  id: z.string(),
  run: z.exactOptional(z.string()),
  beforeSeq: z.exactOptional(z.number()),
  afterSeq: z.exactOptional(z.number()),
  limit: z.exactOptional(z.number()),
}) satisfies Codec<sessionShapes.SessionEventListInput>;
export const TrajectoryRunView = z.object({
  run: z.exactOptional(z.string()),
  asked: z.exactOptional(SessionEvent),
  steps: z.array(SessionEvent),
}) satisfies Codec<sessionShapes.TrajectoryRunView>;
export const TrajectoryWaterfallLane = z.enum(sessionShapes.TrajectoryWaterfallLaneValues) satisfies Codec<sessionShapes.TrajectoryWaterfallLane>;
export const TrajectoryLaneSpan = z.object({
  lane: TrajectoryWaterfallLane,
  start: z.number(),
  end: z.number(),
  seq: z.number(),
}) satisfies Codec<sessionShapes.TrajectoryLaneSpan>;
export const TrajectoryWaterfall = z.object({
  runs: z.array(z.tuple([z.number(), z.number()])),
  spans: z.array(TrajectoryLaneSpan),
}) satisfies Codec<sessionShapes.TrajectoryWaterfall>;
export const TrajectorySummary = z.object({
  runs: z.number(),
  steps: z.number(),
  modelMs: z.number(),
  toolMs: z.number(),
  input: z.number(),
  cacheRead: z.number(),
  output: z.number(),
}) satisfies Codec<sessionShapes.TrajectorySummary>;
export const TrajectoryStepDuration = z.object({
  seq: z.number(),
  durationMs: z.number(),
}) satisfies Codec<sessionShapes.TrajectoryStepDuration>;
export const TrajectoryStepMeta = z.object({
  seq: z.number(),
  durationMs: z.number(),
  readableInput: z.exactOptional(z.string()),
  collapsedSummary: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.TrajectoryStepMeta>;
export const SessionTrajectoryProjection = z.object({
  shown: z.array(SessionEvent),
  runs: z.array(TrajectoryRunView),
  waterfall: TrajectoryWaterfall,
  summary: TrajectorySummary,
  stepDurations: z.array(TrajectoryStepDuration),
  stepMeta: z.array(TrajectoryStepMeta),
  telemetry: SessionTelemetry,
}) satisfies Codec<sessionShapes.SessionTrajectoryProjection>;
export const ActivityStep = z.object({
  step: SessionEvent,
  durationMs: z.exactOptional(z.number()),
}) satisfies Codec<sessionShapes.ActivityStep>;
export const ActivityEditedFile = z.object({
  path: z.string(),
  line: z.exactOptional(z.number()),
  canDiff: z.boolean(),
}) satisfies Codec<sessionShapes.ActivityEditedFile>;
export const ActivityCommandPreview = z.object({
  seq: z.number(),
  command: z.string(),
  running: z.boolean(),
  failed: z.boolean(),
}) satisfies Codec<sessionShapes.ActivityCommandPreview>;
export const TodoStepStatus = z.enum(sessionShapes.TodoStepStatusValues) satisfies Codec<sessionShapes.TodoStepStatus>;
export const TodoStep = z.object({
  title: z.string(),
  status: TodoStepStatus,
}) satisfies Codec<sessionShapes.TodoStep>;
export const TodoChecklist = z.object({
  seq: z.number(),
  steps: z.array(TodoStep),
  doneCount: z.number(),
  inProgressCount: z.number(),
  failedCount: z.number(),
  totalCount: z.number(),
  activeStep: z.exactOptional(TodoStep),
}) satisfies Codec<sessionShapes.TodoChecklist>;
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
}) satisfies Codec<sessionShapes.ActivitySummary>;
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
})]) satisfies Codec<sessionShapes.ChatFeedItem>;
export const ToolTarget = z.object({
  path: z.string(),
  line: z.exactOptional(z.number()),
  canDiff: z.boolean(),
}) satisfies Codec<sessionShapes.ToolTarget>;
export const ToolDetails = z.object({
  headline: z.string(),
  formattedInput: z.string(),
  outputLines: z.number(),
}) satisfies Codec<sessionShapes.ToolDetails>;
export const ChatToolStepProjection = z.object({
  seq: z.number(),
  target: z.exactOptional(ToolTarget),
  details: ToolDetails,
  todo: z.exactOptional(TodoChecklist),
}) satisfies Codec<sessionShapes.ChatToolStepProjection>;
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
}) satisfies Codec<sessionShapes.ChatTelemetry>;
export const BoardTextTokenKind = z.enum(sessionShapes.BoardTextTokenKindValues) satisfies Codec<sessionShapes.BoardTextTokenKind>;
export const BoardTextToken = z.object({
  kind: BoardTextTokenKind,
  value: z.string(),
}) satisfies Codec<sessionShapes.BoardTextToken>;
export const ChatSessionProjection = z.object({
  visibleSteps: z.array(SessionEvent),
  feedItems: z.array(ChatFeedItem),
  latestTodos: z.exactOptional(TodoChecklist),
  telemetry: ChatTelemetry,
  toolEntries: z.array(ChatToolStepProjection),
}) satisfies Codec<sessionShapes.ChatSessionProjection>;
export const SessionEventPage = z.object({
  events: z.array(SessionEvent),
  hasMore: z.boolean(),
  oldestSeq: z.exactOptional(z.number()),
  newestSeq: z.exactOptional(z.number()),
  trajectory: z.exactOptional(SessionTrajectoryProjection),
}) satisfies Codec<sessionShapes.SessionEventPage>;
export const SessionBindingInput = z.object({
  id: z.string(),
  binding: ContextRef,
}) satisfies Codec<sessionShapes.SessionBindingInput>;
export const SessionContextFile = z.object({
  path: z.string(),
  startLine: z.exactOptional(z.number()),
  endLine: z.exactOptional(z.number()),
}) satisfies Codec<sessionShapes.SessionContextFile>;
export const SessionOpenWorkspaceInput = z.object({
  sessionId: z.exactOptional(z.string()),
  runtime: z.string(),
  cwd: z.exactOptional(z.string()),
  repo: z.exactOptional(z.string()),
  model: z.exactOptional(z.string()),
  effort: z.exactOptional(z.string()),
  permissionMode: z.exactOptional(SessionPermissionMode),
  title: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.SessionOpenWorkspaceInput>;
export const SessionCloseWorkspaceInput = z.object({
  id: z.string(),
}) satisfies Codec<sessionShapes.SessionCloseWorkspaceInput>;
export const SessionWorkspace = z.object({
  id: SessionId,
  session: Session,
  title: z.exactOptional(z.string()),
  model: z.exactOptional(z.string()),
  effort: z.exactOptional(z.string()),
  permissionMode: SessionPermissionMode,
}) satisfies Codec<sessionShapes.SessionWorkspace>;
export const SessionSendInput = z.object({
  id: z.string(),
  text: z.string(),
  attachments: z.exactOptional(z.array(z.string())),
  contextFiles: z.exactOptional(z.array(SessionContextFile)),
}) satisfies Codec<sessionShapes.SessionSendInput>;
export const SessionRespondPermissionInput = z.object({
  id: z.string(),
  requestId: z.string(),
  decision: SessionPermissionDecision,
  message: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.SessionRespondPermissionInput>;
export const SessionRespondInteractionInput = z.object({
  id: z.string(),
  requestId: z.string(),
  optionId: z.exactOptional(z.string()),
  text: z.exactOptional(z.string()),
  cancelled: z.exactOptional(z.boolean()),
}) satisfies Codec<sessionShapes.SessionRespondInteractionInput>;
export const SessionSetConfigInput = z.object({
  id: z.string(),
  model: z.exactOptional(z.string()),
  effort: z.exactOptional(z.string()),
  permissionMode: z.exactOptional(SessionPermissionMode),
}) satisfies Codec<sessionShapes.SessionSetConfigInput>;
export const SessionSwarmRole = z.enum(sessionShapes.SessionSwarmRoleValues) satisfies Codec<sessionShapes.SessionSwarmRole>;
export const SessionSwarmMemberState = z.enum(sessionShapes.SessionSwarmMemberStateValues) satisfies Codec<sessionShapes.SessionSwarmMemberState>;
export const SessionSwarmMember = z.object({
  name: z.string(),
  conversationId: z.string(),
  role: SessionSwarmRole,
  state: SessionSwarmMemberState,
  wakeMode: z.exactOptional(z.string()),
  waitSince: z.exactOptional(z.number()),
  model: z.exactOptional(z.string()),
  workspaceMode: z.exactOptional(z.string()),
  task: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.SessionSwarmMember>;
export const SessionSwarmThread = z.object({
  id: z.string(),
  title: z.string(),
  goal: z.exactOptional(z.string()),
  members: z.array(z.string()),
}) satisfies Codec<sessionShapes.SessionSwarmThread>;
export const SessionSwarmOverview = z.object({
  goalTitle: z.exactOptional(z.string()),
  goalLine: z.exactOptional(z.string()),
  threads: z.array(SessionSwarmThread),
  tasks: z.record(z.string(), z.string()),
}) satisfies Codec<sessionShapes.SessionSwarmOverview>;
export const SessionSwarmMessage = z.object({
  seq: z.number(),
  agent: z.string(),
  text: z.string(),
  time: z.string(),
  kind: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.SessionSwarmMessage>;
export const SessionSwarmState = z.object({
  swarmId: z.string(),
  title: z.exactOptional(z.string()),
  workingCount: z.number(),
  activeCount: z.number(),
  members: z.array(SessionSwarmMember),
  overview: z.exactOptional(SessionSwarmOverview),
  messages: z.array(SessionSwarmMessage),
  totalMessages: z.number(),
}) satisfies Codec<sessionShapes.SessionSwarmState>;
export const SessionChildToolCall = z.object({
  name: z.string(),
  args: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.SessionChildToolCall>;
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
}) satisfies Codec<sessionShapes.SessionChildStep>;
export const SessionChildTranscriptInput = z.object({
  id: z.string(),
  conversationId: z.string(),
  limit: z.exactOptional(z.number()),
}) satisfies Codec<sessionShapes.SessionChildTranscriptInput>;
export const SessionChildTranscript = z.object({
  conversationId: z.string(),
  steps: z.array(SessionChildStep),
}) satisfies Codec<sessionShapes.SessionChildTranscript>;
export const SessionCompactInput = z.object({
  id: z.string(),
}) satisfies Codec<sessionShapes.SessionCompactInput>;
export const SessionCompactResult = z.object({
  id: z.string(),
  compacted: z.boolean(),
  summary: z.exactOptional(z.string()),
  reason: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.SessionCompactResult>;
export const SessionRunCodeInput = z.object({
  id: z.string(),
  script: z.string(),
  seed: z.exactOptional(z.number()),
  timeoutMs: z.exactOptional(z.number()),
  maxSteps: z.exactOptional(z.number()),
}) satisfies Codec<sessionShapes.SessionRunCodeInput>;
export const SessionRunCodeResult = z.object({
  id: z.string(),
  taskId: z.string(),
  outputJson: z.string(),
  executedSteps: z.number(),
  replayedCalls: z.number(),
  replayedSleeps: z.number(),
  virtualNowMs: z.number(),
}) satisfies Codec<sessionShapes.SessionRunCodeResult>;
export const SessionEvalRequest = z.object({
  id: z.exactOptional(z.string()),
  on: z.number(),
  want: z.string(),
}) satisfies Codec<sessionShapes.SessionEvalRequest>;
export const SessionEval = z.object({
  id: z.string(),
  file: z.string(),
}) satisfies Codec<sessionShapes.SessionEval>;
export const SessionApprovalListInput = z.object({
  id: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.SessionApprovalListInput>;
export const SessionApproval = z.object({
  id: z.string(),
  taskId: z.string(),
  toolCallId: z.string(),
  toolName: z.string(),
  argumentsJson: z.string(),
  reason: z.string(),
  requestedAtMs: z.number(),
}) satisfies Codec<sessionShapes.SessionApproval>;
export const SessionApprovalResolveInput = z.object({
  id: z.string(),
  taskId: z.string(),
  toolCallId: z.string(),
  approved: z.boolean(),
  reason: z.exactOptional(z.string()),
}) satisfies Codec<sessionShapes.SessionApprovalResolveInput>;
export const SessionWatchPayload = z.object({
  id: z.string(),
  afterSeq: z.exactOptional(z.number()),
}) satisfies Codec<sessionShapes.SessionWatchPayload>;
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
}), z.object({
  kind: z.literal("history"),
  session: SessionId,
  events: z.array(SessionEvent),
  projection: z.exactOptional(ChatSessionProjection),
}), z.object({
  kind: z.literal("event"),
  session: SessionId,
  event: SessionEvent,
  projection: z.exactOptional(ChatSessionProjection),
}), z.object({
  kind: z.literal("missing"),
  session: SessionId,
})]) satisfies Codec<sessionShapes.SessionWatchEvent>;
export const MemorySourceKind = z.enum(settingShapes.MemorySourceKindValues) satisfies Codec<settingShapes.MemorySourceKind>;
export const MemorySource = z.object({
  kind: MemorySourceKind,
  url: z.string(),
  enabled: z.boolean(),
  read: z.boolean(),
  write: z.boolean(),
  everything: z.boolean(),
  user: z.exactOptional(z.string()),
  key: KeyStatus,
}) satisfies Codec<settingShapes.MemorySource>;
export const SpacePaths = z.object({
  repos: z.string(),
}) satisfies Codec<settingShapes.SpacePaths>;
export const Missing = z.enum(settingShapes.MissingValues) satisfies Codec<settingShapes.Missing>;
export const Readiness = z.union([z.object({
  ready: z.literal(true),
}), z.object({
  ready: z.literal(false),
  missing: Missing,
})]) satisfies Codec<settingShapes.Readiness>;
export const Feature = z.enum(settingShapes.FeatureValues) satisfies Codec<settingShapes.Feature>;
export const UserProfile = z.object({
  displayName: z.exactOptional(z.string()),
  avatarAttachmentId: z.exactOptional(z.string()),
  avatarPreset: z.exactOptional(z.string()),
  tagline: z.exactOptional(z.string()),
}) satisfies Codec<settingShapes.UserProfile>;
export const VoiceSettings = z.object({
  persona: z.string(),
  greeting: z.string(),
}) satisfies Codec<voiceShapes.VoiceSettings>;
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
}) satisfies Codec<settingShapes.SettingsStatus>;
export const MemorySourceUpdate = z.object({
  kind: MemorySourceKind,
  url: z.string(),
  enabled: z.boolean(),
  read: z.boolean(),
  write: z.boolean(),
  everything: z.exactOptional(z.boolean()),
  user: z.exactOptional(z.string()),
  key: z.exactOptional(z.string()),
}) satisfies Codec<settingShapes.MemorySourceUpdate>;
export const SettingsUpdateVoice = z.object({
  persona: z.exactOptional(z.string()),
  greeting: z.exactOptional(z.string()),
}) satisfies Codec<voiceShapes.SettingsUpdateVoice>;
export const SettingsUpdate = z.object({
  locale: z.exactOptional(Locale),
  deepseekApiKey: z.exactOptional(z.string()),
  githubToken: z.exactOptional(z.string()),
  voice: z.exactOptional(SettingsUpdateVoice),
  memorySources: z.exactOptional(z.array(MemorySourceUpdate)),
  profile: z.exactOptional(UserProfile),
}) satisfies Codec<settingShapes.SettingsUpdate>;
export const VoiceCall = z.object({
  agentId: z.string(),
}) satisfies Codec<voiceShapes.VoiceCall>;
export const VoiceGrant = z.object({
  channel: z.string(),
  uid: z.string(),
}) satisfies Codec<voiceShapes.VoiceGrant>;
