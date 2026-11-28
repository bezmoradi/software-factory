export const INVISIBLE = /[\u0000-\u0008\u000b-\u001f\u007f-\u009f\u00ad\u061c\u180e\u200b-\u200f\u2028-\u202e\u2060-\u2069\ufe00-\ufe0f\ufeff\u{e0000}-\u{e007f}￹-￻\p{Cf}\p{Default_Ignorable_Code_Point}]/gu

export function visible(text: string): string {
  return String(text).replace(INVISIBLE, c => `\\u{${c.codePointAt(0)!.toString(16).padStart(4, '0')}}`)
}

export interface EngineAnswer {
  ok: boolean
  status: number
  error: string
  field: string
  message: string
  body: Record<string, unknown>
}

export interface SessionInfo {
  sid: string
  cwd: string
  project?: string
  agent?: string
  live: boolean
  startedAt?: number
  name?: string
  id?: string
  kind?: string
  state?: string
  status?: string
  waitingFor?: string
  queued?: number
  verified?: boolean
  running?: boolean
  disputed?: boolean
  outdated?: boolean
  controlled?: boolean
  mode?: string
  modeLabel?: string
  modeChanged?: boolean
  checkpointSaved?: boolean
  step?: string
  busy?: boolean
  needs?: number
  epoch?: string
  lastSeq?: number
  login?: boolean
  claims?: string[]
  review?: SessionReview
  push?: SessionPush
  forge?: SessionForge[]
  access?: AccessCard[]
  accessMarker?: string
  accessNotes?: AccessNote[]
  signIn?: SignIn
  unbacked?: TurnMarks[]
  stopReason?: string
  uncommitted?: Uncommitted
  overlaps?: Overlap[]
  checks?: AgentCheck[]
  lineage?: Lineage
  follow?: PullFollow
  splits?: SplitCard[]
  splitGoal?: SplitGoal
  copies?: CopyCard[]
  box?: string
  commands?: { container?: string; attach?: string; logs?: string; signIn: string }
  filters?: string[]
  startPoint?: boolean
  signInWait?: boolean
  homeHeld?: boolean
  branch?: string
  docker?: boolean
  doubled?: boolean
  summary?: { word: string; tone: string }
  warnings?: string[]
  control?: SessionControl
  actions?: Partial<Record<SessionAction, string>>
  readOnly?: string
  stalled?: boolean
  stalledSince?: number
  subagents?: SubagentRow[]
  tasks?: TaskRow[]
}

export interface TaskRow {
  id: string
  kind: string
  what: string
  state: 'running' | 'done' | 'failed' | 'stopped'
  label: string
  start: number
  end?: number
}

export interface SubagentRow {
  id: string
  type: string
  task: string
  state: 'running' | 'done' | 'failed' | 'stopped'
  label: string
  start: number
  end?: number
  tool?: string
  line?: string
  tokens?: number
}

export type SessionAction = 'control' | 'steps' | 'stop' | 'wake' | 'manage' | 'model' | 'bringMain' | 'fork' | 'copy' | 'restore' | 'checkpoint' | 'review' | 'rules' | 'ask' | 'bringMainNow' | 'deleteNow' | 'pullOpen' | 'preview'

export interface SessionControl {
  text: string
  action: '' | 'release' | 'wake' | 'control' | 'read-only'
  label?: string
  confirm?: string
  confirmText?: string
  tone?: string
  alert?: boolean
}

export interface SplitProject {
  url: string
  added: boolean
  name?: string
  said: string
}

export interface SplitCard {
  card: string
  title: string
  message: string
  project?: SplitProject
  state: 'waiting' | 'queued' | 'starting' | 'adding' | 'started' | 'dismissed'
  sid?: string
  edited: boolean
  asked: number
  at: number
  secretAt?: string
  said?: { label: string; tone: string }
  place?: number
  note?: string
  needs?: Needs
  actions?: Partial<Record<SplitAction, string>>
}

export type SplitAction = 'start' | 'unqueue' | 'edit' | 'dismiss'

export type CopyAction = 'approve' | 'decline' | 'remove'

export interface CopyCard {
  card: string
  url: string
  ref?: string
  host: string
  path: string
  token: boolean
  tokenSaid: string
  risk: string
  state: 'waiting' | 'fetching' | 'ready' | 'failed'
  said?: { label: string; tone: string }
  note: string
  commit?: string
  asked: number
  at: number
  actions?: Partial<Record<CopyAction, string>>
}

export interface SplitGoal {
  running: number
  limit: number
  queue: string[]
}

export interface Lineage {
  branch: string
  origin?: string
  from: string
  group?: string
  groupKind?: 'goal'
}

export interface StartFrom {
  branch?: string
  pull?: number
  sid?: string
  commit?: string
}

export interface StartPointsView {
  main: string
  branches: { name: string; commit: string }[]
  pulls: { number: number; title: string; branch: string; commit: string }[]
  pullsWhy: string
}

export interface PullCheck {
  name: string
  result: string
  url: string
  failed: boolean
}

export interface PullComment {
  kind: string
  author: string
  body: string
  created: number
  url: string
  state?: string
  path?: string
  line?: number
  outdated?: boolean
}

export interface PullFollow {
  number: number
  url: string
  state: 'looking' | 'open' | 'merged' | 'closed' | ''
  draft: boolean
  opened: boolean
  head: string
  conflict: boolean
  mergeable: string
  mergeState: string
  checks: PullCheck[]
  failing: number
  passing: number
  running: number
  checksNew: boolean
  comments: PullComment[]
  more: number
  dropped: number
  rounds: number
  auto: boolean
  autoStop: string
  polled: number
  note: string
  issue: number
  issueSent: boolean
  sent: number
  done: boolean
}

export interface PullFollowView {
  sid: string
  follow: PullFollow | null
  review: SessionReview | null
  running: boolean
  disabled: string
  connected: boolean
  ask: string
  main: string
  deleteOff: string
  openOff: string
}

export interface Uncommitted {
  commit: string
  count: number
  paths: string[]
  cut: boolean
}

export interface Overlap {
  sid: string
  name: string
  paths: string[]
  more: number
}

export interface AgentCheck {
  kind: string
  command: string
  ok: boolean
  at: number
  editedAt?: number
  hidden?: string
  label?: string
  result?: string
}

export interface ChangeNote {
  path: string
  what: string
}

export interface FileKind {
  path: string
  kind: string
  target?: string
}

export interface DependencyChange {
  ecosystem: string
  ecosystemLabel?: string
  name: string
  from: string
  to: string
  change: 'added' | 'removed' | 'changed'
  file: string
  lockfile: boolean
  looked: boolean
  found: boolean
  published: number
  young: boolean
  note?: string
}

export interface WorkflowRun {
  path: string
  name: string
  when: string
  secrets: string[]
  idToken: boolean
  trusted: string[]
  new: boolean
  changed: boolean
  problem?: string
}

export interface PushExtra {
  commit: string
  problems: string[]
  tests: ChangeNote[]
  dependencies: DependencyChange[]
  moreDependencies: number
  kinds: FileKind[]
  workflows: WorkflowRun[]
  workflowsProblem?: string
  lookup: string
  locked?: LockedTests | null
}

export interface TypeFile {
  path: string
  what: string
}

export interface TypeLine {
  what: string
  files: TypeFile[]
  more: number
}

export interface TypeChange {
  type: string
  lines: TypeLine[]
}

export interface HistoryLine {
  time: number
  text: string
  tone: string
}

export type SettingsSection = 'model' | 'queue' | 'setup' | 'check' | 'caps' | 'ports' | 'docker' | 'backup'

export interface Attention {
  section: SettingsSection
  rank: number
  title: string
  text: string
  alert: boolean
}

export interface LockedTests {
  commit: string
  count: number
  paths: string[]
  problem?: string
}

export interface TestLockView {
  offered: boolean
  why?: string
  commit?: string
  at?: number
  files: number
  paths: string[]
  cut: boolean
  branchLeft: number
  changed: LockedTests | null
}

export interface SubagentsView {
  sid: string
  rows: SubagentRow[]
}

export interface TasksView {
  sid: string
  rows: TaskRow[]
}

export interface SessionFactsView {
  uncommitted: Uncommitted | null
  overlaps: Overlap[]
  disabled: string
}

export interface ClaimMark {
  kind: 'tests' | 'build' | 'file'
  quote: string
  file?: string
  why: string
}

export interface TurnMarks {
  turnId: string
  epoch: string
  marks: ClaimMark[]
  notes: string[]
}

export type SignInMethod = 'subscription' | 'api-key' | 'gateway' | 'bedrock' | 'vertex' | 'not-signed-in' | 'unknown'
export type Expect = 'any' | 'subscription' | 'api-key'

export interface SignIn {
  method: SignInMethod
  words: string
  endpoint?: string
  costs: boolean
  checkedAt?: number
  busy?: boolean
  stale?: boolean
}

export interface StartupFile {
  path: string
  place: 'worktree' | 'clone' | 'above' | 'pack'
  link: boolean
  target?: string
  size: number
  hash: string
  content: string
  clipped: boolean
  uncommitted: boolean
  hidden?: boolean
  marks?: StartupMark[]
}

export interface StartupMark {
  line: number
  what: string
  text: string
}

export interface StartupApproval {
  agent: string
  repo: string
  commit: string
  hash: string
  files: StartupFile[]
  instructions?: StartupFile[]
  unchanged?: number
  walk?: string[]
  notes?: string[]
  skipped?: string[]
}

export interface HomeApproval {
  box: string
  digest: string
  changed: string[]
  more: number
  first: boolean
  problem?: string
}

export interface Needs {
  approval?: StartupApproval
  home?: HomeApproval
  signIn?: SignIn
  expected?: Expect
  step?: string
  cost?: boolean
  trust?: string
  box?: string
  agent?: string
  code?: boolean
  next?: '' | 'home' | 'sign-in' | 'trust' | 'approve' | 'cost'
  tries?: number
}

export interface Consent {
  approve?: string
  home?: string
  costOk?: boolean
  box?: string
}

export interface ReviewerView {
  signIn?: SignIn
  expect: Expect
}

export type PushResult = '' | 'pushed' | 'up-to-date' | 'held' | 'denied' | 'refused' | 'unclear'

export interface PushAudit {
  time: number
  by: string
  result: PushResult
  reason: string
  commit: string
  branch: string
  remote: string
  missing: string[]
  personReason: string
}

export interface SessionPush {
  running: boolean
  result: PushResult
  reason: string
  card: string
  commit: string
  branch: string
  remote: string
  missing: string[]
  version: string
  needsReason: boolean
  allowAsk: string
  expires: number
  at: number
  audit: PushAudit | null
  handoff?: boolean
  passed?: number
  overridden?: number
  findings?: boolean
  findingsSent?: number
  extra?: PushExtra
  checks?: AgentCheck[]
  notReported?: string
  checkedBy?: PushCheckedBy
  resultSaid?: { label: string; tone: string }
  missingItems?: { text: string; agent?: string; since?: string }[]
  look?: { icon: string; tone: string; label: string; lead: string }
  decision?: string
  outcome?: string
  flow?: FlowModel
}

export interface PushCheckedReviewer {
  agent: string
  name: string
  required: boolean
  advisory: boolean
  state: string
  overridden: boolean
  counted: boolean
  setAside: string
  unchecked: boolean
  runs: number
  blocking: number
  requirements: number
  verified: number
  violated: number
  notVerified: number
  line?: CheckedLine
}

export interface PushCheckedRun {
  kind: string
  state: string
  code: number
  line?: CheckedLine
}

export interface PushCheckedBy {
  reviewers: PushCheckedReviewer[]
  runs: PushCheckedRun[]
  unreadable: boolean
}

export interface SessionForge {
  card: string
  kind: 'issue' | 'pull-request' | 'comment'
  state: 'waiting' | 'sending' | 'opened' | 'exists' | 'denied' | 'failed' | 'unclear' | 'posting' | 'commented'
  title: string
  body: string
  head: string
  base: string
  host: string
  repo: string
  number: number
  url: string
  reason: string
  draft?: boolean
  asked: number
  at: number
  matches?: ForgeMatch[]
  secretAt?: string
  secretLine?: string
  from?: string
  said?: { label: string; tone: string }
  kindLabel?: string
  note?: string
}

export interface ForgeMatch {
  number: number
  url: string
  title: string
  created: number
  exact: boolean
}

export interface ForgePanelView {
  forge: SessionForge[]
  disabled: string
  answering: boolean
}

export interface FlaggedFile {
  path: string
  shown: string
  commit?: string
  field?: string
  label?: string
  why: string
  allowed: boolean
  kind?: string
  size?: number
  full?: boolean
  link?: boolean
  spec?: boolean
  digest?: string
}

export interface PushPanelView {
  sid?: string
  push: SessionPush | null
  disabled: string
  ask?: string
  answering: boolean
  flagged?: FlaggedFile[]
  flagsRead?: boolean
  checks?: AgentCheck[]
  typeChange?: TypeChange | null
  coverage?: CoverageRole[]
}

export interface CoverageRole {
  name: string
  reqIds: string[]
  lines: CoverageRow[]
  dropped: number
  cut: boolean
}

export type ReviewRoleState = 'running' | 'pass' | 'block' | 'unknown' | 'failed'

export interface ReviewRole {
  role: string
  name: string
  agent: string
  state: ReviewRoleState
  verdict: string
  message: string
  hasFull?: boolean
  unchecked?: boolean
  reason: string
  costUsd?: number
  why?: string
  round?: number
  limit?: number
  since?: string
  incremental?: boolean
  previous?: boolean
  override?: string
  pluginCommit?: string
  pack?: string
  packVersion?: string
  packDigest?: string
  claudeCode?: string
  models?: string[]
  progress?: ReviewProgress
  given?: ReviewGiven
  said?: { label: string; tone: string }
  stateLabel?: string
  run?: number
  runs?: number
  advisory?: boolean
  cited?: CitedIDs
  findings?: FindingRef[]
  reqIds?: string[]
  coverage?: CoverageRow[]
  coverageDropped?: number
  coverageCut?: boolean
}

export interface CoverageRow {
  id: string
  status: string
  evidence?: string
  path?: string
  line?: number
  endLine?: number
  note?: string
  said?: { label: string; tone: string }
}

export interface FindingRef {
  severity: string
  title: string
  where?: string
  path?: string
  line?: number
}

export interface CitedIDs {
  looked: string[]
  notInOsv: string[]
  failed?: string
  more?: number
}

export interface ReviewProgress {
  elapsedMs: number
  toolCalls: number
  done: boolean
}

export interface ReviewGiven {
  prompt: string
  flags: string[]
  files: string[]
}

export interface SessionReview {
  commit: string
  base: string
  branch: string
  running: boolean
  note: string
  roles: ReviewRole[]
  signIn?: SignIn
  costUsd?: number
  sessionCostUsd?: number
  testList?: TestList
  planReview?: AsideRun
  explain?: AsideRun
  req?: string
}

export interface AsideRun {
  commit: string
  branch: string
  state: 'running' | 'done' | 'failed' | 'withheld'
  text: string
  reason: string
  costUsd?: number
  at: number
  planHash?: string
  planPath?: string
}

export interface TestList {
  commit: string
  branch: string
  state: 'running' | 'done' | 'failed' | 'withheld'
  text: string
  reason: string
  costUsd?: number
  at: number
  steps?: WalkStep[]
}

export interface WalkStep {
  do: string
  expect: string
  input: string
  done: boolean
}

export interface ReviewsView {
  sid?: string
  review: SessionReview | null
  disabled: string
  explainOff?: string
  asking: boolean
  reviewer: ReviewerView | null
  pushing: boolean
  pushed?: boolean
  pushSaid?: { text: string; tone: string } | null
  planned?: { name: string; agent: string; why: string; summary: string }[]
  gate?: Reviewer[]
  allowed?: boolean
  missing?: string[]
  linked?: { commit: string; paths: string[] }
  catalog?: { state: string; why: string }
  head?: string
  overriding?: string
  testList?: TestList | null
  testAsking?: boolean
  readOnly?: string
  flow?: FlowModel | null
  reviewWait?: string
  reviewPrimary?: boolean
  pushWait?: string
  typeOff?: string
}

export type ChangeFrom = 'fork' | 'reviewed' | 'turn' | 'commit'

export interface ChangeFile {
  status: 'added' | 'changed' | 'deleted'
  path: string
  blob?: string
  viewed?: boolean
  stale?: boolean
  size?: number
  notDiffed?: 'large' | 'budget' | 'binary' | 'unreadable'
  notDiffedWhy?: string
}

export interface Changes {
  branch: string
  head: string
  worktree: 'main' | 'linked'
  base: string
  baseRef: string
  noBase: boolean
  commits: { sha: string; parents: string[]; time: number; subject: string }[]
  files: ChangeFile[]
  more: boolean
  note: string
  diff?: string
  clipped?: boolean
  from?: ChangeFrom | ''
  points?: { reviewed: string; reviewedAt: number; turn: string }
}

export type OverviewSession = SessionInfo & { waiting: CardEvent[] }

export interface Project {
  path: string
  name: string
  url?: string
  branch?: string
  addedAt?: number
  agents: string[]
  rounds?: number
  roundsMax?: number
  type?: string
  instructions?: string[]
  autoFindings?: boolean
  prComment?: boolean
  hold?: HoldSetting
  removeOff?: string
}

export interface HoldSetting {
  afterBlock: boolean
  maxFiles: number
  maxLines: number
}

export interface HoldTyped {
  afterBlock: boolean
  maxFiles: string
  maxLines: string
}

export interface Starter {
  id: string
  name: string
  method: string
  enabled: boolean
  off?: string
  install?: boolean
  expect?: Expect
  default?: boolean
  models: { id: string; name: string }[]
  efforts: string[]
  defaultModel?: string
  defaultEffort?: string
  fields?: { model: boolean; effort: boolean; expect: boolean }
  command?: string
}

export interface CloneProgress {
  phase: 'waiting' | 'downloading' | 'preparing'
  percent?: number
  said: string
}

export interface Cloning {
  url: string
  name: string
  startedAt: number
  progress?: CloneProgress
}

export interface TokenHost {
  host: string
  savedAt: number
}

export interface ProjectsView {
  projects: Project[]
  cloning: Cloning[]
  hosts: TokenHost[]
  repos?: boolean
  starters?: Starter[]
  reviewer?: ReviewerView | null
  helper?: string
  offerHosts?: string[]
  hostNotes?: Record<string, string>
  readiness?: ReadinessNotice[]
}

export interface ReadinessNotice {
  id: string
  text: string
  action: string
}

export interface Dispatch extends Consent {
  path: string
  agent: string
  name: string
  model: string
  mode: string
  from?: StartFrom
  issue?: number
  issueHash?: string
  effort?: string
}

export interface HelloEvent {
  type: 'hello'
  stream: string
  sessions: SessionInfo[]
  supervisor?: string
  compose?: string
  imageTypes?: unknown[]
}

export interface SessionsEvent {
  type: 'sessions'
  sessions: SessionInfo[]
  supervisor?: string
}

export interface ResetEvent {
  type: 'reset'
  sid: string
  epoch: string
}

export interface DroppedEvent {
  type: 'dropped'
  sid: string
  why?: 'timeout' | 'read-only'
  count?: number
}

export interface VersionsEvent {
  type: 'versions'
  sid: string
  text: string
}

export interface AsideEvent {
  type: 'worktree-aside'
  sid: string
  text: string
}

export interface SupervisorEvent {
  type: 'supervisor'
  state: string
}

interface Stamped {
  sid: string
  epoch: string
  seq: number
  ts: number
}

export interface PromptEvent extends Stamped {
  type: 'prompt'
  text: string
  from: 'page' | 'history' | 'terminal' | 'task'
  step?: string
  started?: string
  images?: number
  lost?: number
  files?: string[]
  reported?: boolean
}

export interface ContextView {
  model: string
  total: number
  max: number
  percent: number
  categories: { name: string; tokens: number; color: string; kind: string }[]
  grid: [number, number][][]
}

export interface CommandEvent extends Stamped {
  type: 'command'
  name: string
  text: string
  failed?: boolean
  approval?: 'requirements' | 'plan'
  context?: ContextView
}

export interface TextEvent extends Stamped {
  type: 'text'
  turnId: string
  text: string
}

export interface ToolEvent extends Stamped {
  type: 'tool'
  id: string
  tool: string
  summary: string
  agentId?: string
  agentName?: string
  fold?: FoldCount
  line?: CallLine
}

export interface FoldCount {
  verb: string
  one: string
  many: string
}

export interface CallLine {
  path?: string
  outside?: boolean
  edit?: boolean
  kept?: string
  command?: string
  said?: string
  programs?: string[]
  more?: number
}

export interface EndLine {
  result?: string
  tail?: string[]
  added?: number
  removed?: number
}

export interface ToolDoneEvent extends Stamped {
  type: 'tool_done'
  id: string
  ok: boolean
  outcome: string
  unfold?: boolean
  line?: EndLine
}

export interface BusyEvent extends Stamped {
  type: 'busy'
  turnId: string
}

export interface IdleEvent extends Stamped {
  type: 'idle'
  turnId: string
  reason?: string
  tokens?: number
}

export interface Option {
  label: string
  description: string
}

export interface Question {
  question: string
  header: string
  kind?: 'choice' | 'text' | 'number'
  description?: string
  multiSelect: boolean
  options: Option[]
  placeholder?: string
  min?: number
  max?: number
  step?: number
  unit?: string
  defaultValue?: number
}

interface CardBase extends Stamped {
  id: string
  agentId?: string
  agentName?: string
  readOnly?: boolean
  who?: string
  attach?: string
}

export interface AskEvent extends CardBase {
  type: 'ask'
  questions: Question[]
}

export interface PermissionEvent extends CardBase {
  type: 'permission'
  tool: string
  summary: string
  detail: string
  complete: boolean
  always: string
  auto?: boolean
  irreversible?: boolean
  away?: boolean
  guarded?: boolean
}

export interface PlanEvent extends CardBase {
  type: 'plan'
  plan: string
}

export type CardEvent = AskEvent | PermissionEvent | PlanEvent

export interface ResolvedEvent extends Stamped {
  type: 'resolved'
  id: string
}

export interface EndedEvent extends Stamped {
  type: 'ended'
}

export type ReviewState = 'none' | 'running' | 'stale' | 'pass' | 'block' | 'overridden' | 'unknown' | 'failed' | 'unclean' | 'untrusted' | 'not-installed'

export interface Reviewer {
  type: string
  role?: string
  name: string
  why?: string
  state: ReviewState
  verdict: string
  round?: number
  limit?: number
  capped?: boolean
  override?: string
  since?: string
  incremental?: boolean
  setAside?: string
  summary?: string
}

export interface GateEvent {
  head: string
  branch: string
  adapter: string
  define: boolean
  plan: string
  planHash?: string
  planDoc?: WorkflowDoc | null
  research: string
  reviewers: Reviewer[]
  allowed: boolean
  missing: string[]
  size?: Size
  chosen?: boolean
  uploadWarning?: string
  sizeNote?: string
  approved?: boolean
  uncommitted?: { complete: boolean; count: number; note: string; files: { status: string; path: string; flag?: string; allowed?: boolean }[] } | null
  requirements?: WorkflowDoc | null
  implemented?: boolean
  waiting?: string
  holds?: { define: string; plan: string; reviewer?: string; approveRequirements?: string; approvePlan?: string; ignore?: string }
  flagged?: FlaggedFile[]
  flagsRead?: boolean
  lfs?: string[]
  handoff?: boolean
  catalog?: string
  catalogWhy?: string
  testLock?: TestLockView
  typeChange?: TypeChange
  workType?: string
  types?: { id: string; name: string; steps: string[]; builtin: boolean }[]
  team?: { approved: boolean; note: string }
  commands?: { define?: string; plan?: string }
  rounds?: number
  docsFolder?: string
  docsNote?: string
  started?: boolean | 'nobase' | null
  review?: { available: boolean; reason: string; typeOff?: string; wait?: string; primary?: boolean; planned: { name: string; agent: string; why: string; summary: string }[]; explainOff?: string }
  pushOffer?: { available: boolean; reason: string }
  planReview?: { offered: boolean }
  pushed?: boolean
  path?: GatePath
  flow?: FlowModel | null
  typeAsk?: TypeAsk | null
}

export interface GrantChoice {
  value: string
  label: string
}

export interface AccessRisk {
  scope: string
  expires: string
  level: string
  label: string
  says: string[]
  accept?: string
  off?: string
}

export interface AccessNote {
  id: string
  text: string
}

export interface AccessCard {
  id?: string
  kind: string
  host: string
  port?: number
  credential: string
  title: string
  why?: string
  reason?: string
  asked: number
  risks: AccessRisk[]
  scopes: GrantChoice[]
  expiries: GrantChoice[]
  action?: string
  command?: string
  target?: string
  files?: boolean
  minutes?: number
}

export interface TypeAsk {
  text: string
  suggests?: string
  type?: string
  reason?: string
  use?: string
}

export interface FlowLook {
  icon: string
  tone: string
  word: string
}

export interface FlowNode {
  name: string
  phase: string
  look: FlowLook
  aside: boolean
  tags: { label: string; tone: string }[]
}

export interface FlowRoute {
  label: string
  look: FlowLook
  taken: boolean
  decided: boolean
  note: string
}

export interface FlowWire {
  label: string
  phase: string
  tone: string
}

export interface FlowZone {
  kind: string
  name: string
  note: string
  untrusted: boolean
}

export interface FlowModel {
  commit: string
  reviews: FlowNode[]
  runs: FlowNode[]
  gate: FlowNode
  routes: FlowRoute[]
  routesLabel: string
  wires: FlowWire[]
  zones: FlowZone[]
  key: { swatch: string; words: string }[]
  status: FlowLook
  detail: string
  expires?: number
  expiredNote?: string
  expiredStatus?: FlowLook
}

export interface CheckedLine {
  icon: string
  tone: string
  name: string
  said: string
  details?: string
  tags: { label: string; tone: string }[]
}

export interface PathAction { ask: string; label: string; title: string }

export interface GatePath {
  stages: { id: string; name: string; state: string; status: string; active: boolean; detail: string; actions: PathAction[] }[]
  line: { text: string; actions: PathAction[] } | null
  notice: { text: string; actions: PathAction[]; tone?: string } | null
  card: { step: string; count: string; detail: string; bar: number[] }
  missing: string[]
  reviewsActive: boolean
  required: string[]
  asks: PathAction[]
  busy: boolean
}

export interface WorkflowDoc {
  path: string
  text: string
  hash: string
  approved?: boolean
  changed?: boolean
  clipped?: boolean
  previous?: string
  unread?: boolean
  note?: string
  kind?: string
  status?: string
}

export interface WorkflowEvent extends Stamped {
  type: 'workflow'
  knackpack: boolean
  plan: WorkflowDoc | null
  research: { path: string } | null
  requirements: WorkflowDoc | null
  intent: { path: string; title: string; status: string; agreed: string[]; assumed: string[]; open: string[]; built: string[]; files: string[] } | null
}

export interface TeamSetup {
  adapter: string
  types: { id: string; name: string; steps: string[]; edits: string; push: boolean; roles: string[]; builtin: boolean }[]
  defaultType: string
  roles: Record<string, string>
  agents: string[]
  fileRules: { pattern: string; agent: string; instruction?: string }[]
  rounds: number
  protect?: string[]
}

export interface TeamView {
  path: string
  head: string
  text: string | null
  sha: string
  problems: string[]
  approved: { sha: string; at: number; same: boolean } | null
  note: string
  setup: TeamSetup | null
  setupProblems: string[]
  remote: { branch: string; present: boolean; same: boolean }[]
}

export type Size = 'change' | 'direct' | 'incident' | 'explore' | 'review'

export interface PlanFileEvent extends Stamped {
  type: 'planfile'
  path: string
  hash: string
  text: string
}

export interface LineCommentBody {
  file: string
  line: number
  removed: boolean
  text: string
}

export interface PlanApproval {
  kind?: 'plan' | 'requirements' | 'root-cause'
  path: string
  text: string
  hash: string
  approved: boolean
  changed: boolean
  draft?: boolean
  disabled: boolean
  hold?: string
  refused?: string
  note?: string
  previous?: string
  status: string
}

export interface ProjectAgents {
  project: string
  disabled: boolean
  rounds: number
  roundsMax: number
  prComment: boolean
  type: string
  types: [string, string][]
  autoFindings: boolean
  hold?: HoldSetting
}

export interface AgentInfo {
  id: string
  type: string
  description: string
  status: string
}

export interface AgentsEvent extends Stamped {
  type: 'agents'
  agents: AgentInfo[]
}

export interface IntentRecord {
  found: boolean
  title?: string
  status?: string
  agreed?: string[]
  assumed?: string[]
  open?: string[]
  built?: string[]
}

export interface IntentEvent extends Stamped {
  type: 'intent'
  record: IntentRecord
}

export interface CatalogEntry {
  name: string
  description: string
}

export interface Catalog {
  commands: CatalogEntry[]
  agents: CatalogEntry[]
}

export interface CatalogEvent extends Stamped {
  type: 'catalog'
  commands: CatalogEntry[]
  agents: CatalogEntry[]
}

export interface ControlEvent extends Stamped {
  type: 'control'
  on: boolean
}

export interface ModeEvent extends Stamped {
  type: 'mode'
  mode: string
  label?: string
}

export interface ContextEvent extends Stamped {
  type: 'context'
  tokens: number
  level: '' | 'warn' | 'stop'
  checkpoint?: { level: string; text: string; said: string; stop: boolean }
}

export interface CompactEvent extends Stamped {
  type: 'compact'
  state: 'start' | 'done' | 'skipped' | 'failed'
  trigger: string
  before?: number
  after?: number
  reason?: string
}

export interface UsageEvent extends Stamped {
  type: 'usage'
  total?: number
  costUsd?: number
  estimate?: boolean
}

export interface AuditEvent extends Stamped {
  type: 'audit' | 'refusal'
  kind: string
}

export interface LoginEvent extends Stamped {
  type: 'login'
  failed: boolean
}

export type SessionEvent =
  | ContextEvent
  | PromptEvent
  | CommandEvent
  | TextEvent
  | ToolEvent
  | ToolDoneEvent
  | BusyEvent
  | IdleEvent
  | CardEvent
  | ResolvedEvent
  | EndedEvent
  | WorkflowEvent
  | PlanFileEvent
  | AgentsEvent
  | IntentEvent
  | CatalogEvent
  | ControlEvent
  | ModeEvent
  | LoginEvent
  | UsageEvent
  | CompactEvent
  | AuditEvent

export interface RepoEvent {
  type: 'repo'
  state: 'cloning' | 'progress' | 'added' | 'failed'
  url: string
  name: string
  message?: string
  progress?: CloneProgress
}

export interface ReviewerEvent extends SignIn {
  type: 'reviewer'
}

export type StreamEvent = HelloEvent | SessionsEvent | ResetEvent | DroppedEvent | VersionsEvent | AsideEvent | SupervisorEvent | RepoEvent | ReviewerEvent | SessionEvent

export interface SessionGrant {
  token: string
}

export type AskAnswer = Record<string, string | string[]>
export type PermissionAnswer = { choice: 'yes' | 'always' | 'auto' } | { choice: 'no'; note?: string }
export type PlanAnswer = { choice: 'revise'; note: string } | { choice: 'terminal' }
export type Answer = AskAnswer | PermissionAnswer | PlanAnswer

export interface CardHost extends HTMLElement {
  source: CardEvent | null
  set card(value: CardEvent)
  set error(message: string)
}

export interface Check {
  type: string
  name: string
  why?: string
}

export interface CheckStatus {
  running?: boolean
  ran?: boolean
  disabled?: boolean
  reason?: string
  armed?: boolean
  gate?: Reviewer | null
  error?: string
  asked?: number
  sid?: string
  outdated?: boolean
}

export interface Tab {
  id: string
  label: string
  description?: string
  short?: string
  title?: string
  closable: boolean
  need: boolean
}

export interface TabsState {
  tabs: Tab[]
  active: string
}

export interface FileView {
  path: string
  text?: string
  note?: string
  commit?: string
  line?: number
}

export interface Prefs {
  theme?: string
  scale?: number
  bar?: string
  keys?: 'on' | 'off'
}

declare global {
  interface HTMLElementEventMap {
    'sf-open': CustomEvent<{ id: string }>
    'sf-close': CustomEvent<{ id: string }>
    'sf-move': CustomEvent<{ id: string; index: number }>
    'sf-approve': CustomEvent<{ hash: string }>
    'sf-revise': CustomEvent<{ note: string }>
    'sf-read-document': Event
    'sf-project-setting': CustomEvent<{ path: string; op: 'rounds'; rounds: number } | { path: string; op: 'type'; type: string } | { path: string; op: 'findings'; findings: boolean } | { path: string; op: 'prComment'; on: boolean } | { path: string; op: 'hold'; hold: HoldTyped }>
    'sf-answer': CustomEvent<{ id: string; answer: Answer }>
    'sf-counts': CustomEvent<{ waiting: number; working: number; stopped: number }>
    'sf-subagent-open': CustomEvent<{ id: string }>
    'sf-markdown-painted': Event
    'sf-tool-path': Event
    'sf-repo': CustomEvent<{ op: 'add'; url: string } | { op: 'remove'; name: string }>
    'sf-project-page': CustomEvent<{ name: string }>
    'sf-project-jump': CustomEvent<{ part: string }>
    'sf-token': CustomEvent<{ op: 'save'; host: string; token: string } | { op: 'remove'; host: string }>
    'sf-dispatch': CustomEvent<Dispatch>
    'sf-session-action': CustomEvent<{ sid: string; action: 'stop' | 'remove' }>
    'sf-session-ask': CustomEvent<{ sid: string; action: '' | 'stop' | 'remove' }>
    'sf-open-session': CustomEvent<{ sid: string }>
    'sf-file': CustomEvent<{ path: string; commit?: string; line?: number }>
    'sf-diff-file': CustomEvent<{ path: string }>
    'sf-reload': Event
    'sf-settled': Event
    'sf-review': CustomEvent<{ all: boolean }>
    'sf-expect': CustomEvent<{ agent: string; expect: Expect }>
    'sf-push-request': Event
    'sf-push-answer': CustomEvent<{ card: string; commit: string; version: string; allow: boolean; reason: string }>
    'sf-handoff': CustomEvent<{ card: string; commit: string }>
    'sf-send-findings': CustomEvent<{ card: string; commit: string }>
    'sf-forge-answer': CustomEvent<{ card: string; approve: boolean; draft?: boolean; confirmed?: boolean; refused?: (a: EngineAnswer) => boolean }>
    'sf-test-list': Event
    'sf-explain': Event
    'sf-plan-review': CustomEvent<{ hash: string }>
    'sf-insert-prompt': CustomEvent<{ text: string }>
    'sf-walkthrough-check': CustomEvent<{ commit: string; step: number; done: boolean; settle: (ok: boolean) => void }>
    'sf-allow-file': CustomEvent<{ path: string; digest: string; reason: string }>
    'sf-remove-file': CustomEvent<{ path: string; revert: boolean }>
    'sf-allow-commit': CustomEvent<{ commit: string; field: string; reason: string }>
    'sf-rewrite-commit': CustomEvent<{ commit: string; field: string }>
    'sf-override': CustomEvent<{ agent: string; commit: string; reason: string }>
    'sf-commit-ask': Event
    'sf-session-deleted': CustomEvent<{ sid: string }>
    'sf-packs-changed': Event
    'sf-work-type': CustomEvent<{ type: string; done: (refusal: string) => void }>
    'sf-attention': Event
  }
}
