import { exchange, request, trade, type EngineAnswer } from './api.ts'
import { claudeLogin, signInState } from './components/login.ts'
import { editIdentity, identityState, type CommitIdentity } from './components/identity.ts'
import { GATEWAY_WARNING, openEgress } from './components/egress-panel.ts'
import { busy, button, byId, copyText, el, emit, fileLink, repoPath, shown, visible, visibleCommand, whileBusy } from './lib/dom.ts'
import { startComposer } from './composer.ts'
import { initPrefs } from './lib/prefs.ts'
import { field, form } from './lib/form.ts'
import { option } from './lib/controls.ts'
import { agentWord, baseName, isClaude, label, plural, setAgentNames, shortSha } from './lib/format.ts'
import { paintPath, paintSteps } from './lib/path.ts'
import { placeMenu } from './lib/menu.ts'
import { offered, tooltip } from './lib/tooltip.ts'
import { isRecord } from './lib/json.ts'
import { CHEAP_EVERY_MS, whileOpen } from './lib/refresh.ts'
import { isDialog } from './lib/dialog-docs.ts'
import type { CardHost, Changes, Check, Expect, GateEvent, HistoryLine, Project, ProjectsView, PushPanelView, ForgePanelView, Reviewer, ReviewerView, ReviewsView, SessionInfo, SessionReview, SettingsSection, StreamEvent, TeamView } from './types.ts'
import './components/changes.ts'
import './components/overview.ts'
import './components/work-type-card.ts'
import './components/background-tasks.ts'
import './components/subagents.ts'
import './components/docs.ts'
import './components/file.ts'
import './components/check.ts'
import './components/gate.ts'
import './components/conversation.ts'
import './components/intent.ts'
import './components/history.ts'
import './components/projects.ts'
import './components/project-page.ts'
import './components/reviews.ts'
import './components/saved-prompts.ts'
import './components/reviewer-agents.ts'
import './components/packs.ts'
import './components/push-panel.ts'
import { typeChangeOf } from './components/push-facts.ts'
import { reviewCoverage } from './components/push-coverage.ts'
import './components/session-facts.ts'
import './components/session-work.ts'
import './components/screenshots.ts'
import './components/keep.ts'
import './components/verify.ts'
import './components/review-models.ts'
import './components/forge-panel.ts'
import { pullFollowOf } from './components/pull-follow.ts'
import './components/tabs.ts'
import './components/toasts.ts'
import type { Toast } from './components/toasts.ts'
import { money } from './components/consent.ts'
import { openAway, setHalt, setHaltSession } from './components/halt.ts'
import './components/rules.ts'
import { notify, onNotifyOpen, watchNotify } from './components/notify.ts'
import './components/recap.ts'
import { openWorkspace } from './components/workspace.ts'
import { openExceptions } from './components/exceptions.ts'
import { loadLimits, setLimits, setLimitsSession, watchLimits } from './components/usage.ts'
import { capsAttention } from './components/caps.ts'
import { openSessionSettings } from './components/session-settings.ts'
import { openTerminal } from './components/terminal.ts'
import './components/access-card.ts'
import { openAccess } from './components/access.ts'
import { openPreview } from './components/preview.ts'
import { agentName, setBranchStarters } from './components/lineage.ts'
import './components/split.ts'
import './components/copies.ts'
import { openBackup, stateNotices } from './components/backup.ts'
import { openDiagnostics } from './components/diagnostics.ts'
import { initUpdates } from './components/update.ts'
import { sendState } from './api.ts'
import { allowed, armed, changesSession, current, inTurn, offWhy, schedulePaint, sessions, setPainter, state, toast, waitingOf, waking, working, type AuditEntry, type Session } from './app-state.ts'
import { barStatus, paintSide, queueBarFit, setSide, startLayout, startTopBar } from './layout.ts'
import { fileLabel, files, keepTab, moveTab, openTabs, recent, reloadFile, restoreTabs, saveTabs, startNavigation } from './navigation.ts'
import { ensure, requestReplay, showGone, startStream, updateSessions } from './stream.ts'
import { answerAsking, askToManage, busyManage, confirmed, controlBusy, controlBusyWhile, explainAsking, footAsk, forgeAsking, forkable, once, planAsking, pushAsking, pushedHead, pushOutcome, pushSaid, removals, reviewAsking, startSessionActions, stepping, testAsking, waiting, whilePressed } from './session-actions.ts'
import { startPalette } from './palette-items.ts'
import { crumbTrail, emptyState, pageHead, welcomeCrumb } from './lib/page.ts'

const sessionCrumbs = crumbTrail()
sessionCrumbs.id = 'crumbs'
sessionCrumbs.querySelector('ol')!.id = 'crumbs-list'
byId('warnings').before(...pageHead({ title: sessionCrumbs, docs: { doc: 'working-in-a-session', id: 'session-docs' } }))
const issuesTip = tooltip(byId('menu-issues'), '')[1]!
byId('menu-issues').after(issuesTip)
const bringMainOff = offered(byId<HTMLButtonElement>('menu-bring-main'))
const previewOff = offered(byId<HTMLButtonElement>('menu-preview'))
const checkpointOff = offered(byId<HTMLButtonElement>('checkpoint-button'))
const stopName = byId('stop').getAttribute('aria-label') ?? ''
const stopTip = tooltip(byId('stop'), stopName)[1]!
byId('stop').after(stopTip)

setPainter(paint)


function checkOf(r: Reviewer): Check {
  return { type: r.type, name: r.name, why: r.why ?? '' }
}
const RESET_NOTE = 'The session restarted, so what came before this point is shown only as far as the agent kept it.'

const sessionWork = el('sf-session-work')
const keepPanel = el('sf-keep')
const settingsAbout = el('p', 'small muted')
const verifyPanel = byId<HTMLElementTagNameMap['sf-verify']>('verify')
const reviewModels = el('sf-review-models')
reviewModels.hidden = true
byId('reviewer-agents').after(reviewModels)
let reviewer: ReviewerView | null = null
let landedOn = ''
let askIdentity = false
let starterNames = new Map<string, string>()
let projectsAt = 0

const checks = new Map<string, { check: Check; node: HTMLElementTagNameMap['sf-check']; li: HTMLLIElement }>()

function syncChecks(list: Reviewer[]): { check: Check; node: HTMLElementTagNameMap['sf-check'] }[] {
  const out = list.map(r => {
    const check = checkOf(r)
    let hit = checks.get(r.type)
    if (!hit) {
      const node = el('sf-check')
      const li = el('li')
      li.append(node)
      hit = { check, node, li }
      checks.set(r.type, hit)
      node.check = check
    } else if (JSON.stringify(hit.check) !== JSON.stringify(check)) {
      hit.check = check
      hit.node.check = check
    }
    return hit
  })
  for (const [type, hit] of checks) if (!list.some(r => r.type === type)) {
    hit.li.remove()
    checks.delete(type)
  }
  const ul = byId('checks')
  out.forEach((hit, i) => {
    if (ul.children[i] !== hit.li) ul.insertBefore(hit.li, ul.children[i] ?? null)
  })
  return out
}

function onEvent(ev: StreamEvent) {
  if ((ev as { type?: unknown }).type === 'halt') return setHalt(ev)
  if ((ev as { type?: unknown }).type === 'session-work') return void sessionWork.refresh(String((ev as { sid?: unknown }).sid ?? ''))
  if ((ev as { type?: unknown }).type === 'keep') return void keepPanel.refresh(String((ev as { sid?: unknown }).sid ?? ''))
  if ((ev as { type?: unknown }).type === 'verify' && typeof (ev as { repo?: unknown }).repo === 'string') return void byId<HTMLElementTagNameMap['sf-project-page']>('project-page').verifiedOnMain(String((ev as { repo?: unknown }).repo))
  if ((ev as { type?: unknown }).type === 'verify') return void verifyPanel.refresh(String((ev as { sid?: unknown }).sid ?? ''))
  if ((ev as { type?: unknown }).type === 'limits') return setLimits(ev)
  if (ev.type === 'supervisor') {
    state.supervisor = typeof ev.state === 'string' ? ev.state : ''
    return schedulePaint()
  }
  if (ev.type === 'hello') {
    if ('sid' in ev) return
    state.stream = ev.stream
    state.imageTypes = Array.isArray(ev.imageTypes) ? ev.imageTypes.filter((t): t is string => typeof t === 'string') : []
    projectsAt = 0
    void markSignIn()
    void markIdentity()
    void stateNotices(request, byId('state-notices'))
    void loadLimits()
    updateSessions(ev.sessions)
    for (const s of sessions.values()) requestReplay(s, true)
    pruneTabs()
    return
  }
  if (ev.type === 'sessions') {
    if ('sid' in ev) return
    return updateSessions(ev.sessions)
  }
  if ((ev as { type?: unknown }).type === 'notify') {
    const n = ev as { sid?: unknown; what?: unknown; key?: unknown }
    const known = typeof n.sid === 'string' ? sessions.get(n.sid) : undefined
    if (known && typeof n.what === 'string' && typeof n.key === 'string') notify(known.sid, label(known.info), n.what, n.key)
    return
  }
  if (ev.type === 'reviewer') {
    if (typeof ev.method === 'string' && typeof ev.words === 'string') {
      reviewer = { expect: reviewer?.expect ?? 'any', signIn: { method: ev.method, words: ev.words, endpoint: typeof ev.endpoint === 'string' ? ev.endpoint : undefined, costs: ev.costs === true, checkedAt: ev.checkedAt, stale: ev.stale === true } }
      schedulePaint()
      void loadProjects(true)
    }
    return
  }
  if (ev.type === 'repo') {
    if (ev.state === 'progress') {
      if (ev.progress && typeof ev.progress === 'object' && projects.cloneProgress(ev.url, ev.name, ev.progress)) return
      return void loadProjects()
    }
    projects.say('', '')
    if (ev.state === 'added') {
      toast({ id: `repo:${ev.url}`, title: `${visible(ev.name)} cloned`, tone: 'ok' })
    }
    if (ev.state === 'failed') {
      toast({ id: `repo:${ev.url}`, title: `${visible(ev.name)} wasn't added`, description: visible(ev.message ?? ''), tone: 'bad', timeout: 0 })
    }
    return void loadProjects(true)
  }
  if (ev.type === 'versions') {
    const known = sessions.get(ev.sid)
    toast({ id: `versions:${ev.sid}`, title: `${known ? visible(label(known.info)) : 'A session'} woke with a note on what it runs.`, description: visible(ev.text), tone: 'info', timeout: 0 })
    return
  }
  if (ev.type === 'worktree-aside') {
    const known = sessions.get(ev.sid)
    toast({ id: `aside:${ev.sid}`, title: `${known ? visible(label(known.info)) : 'A session'}'s worktree was moved aside.`, description: visible(ev.text), tone: 'warn', timeout: 0 })
    return
  }
  if (ev.type === 'dropped') {
    const known = sessions.get(ev.sid)
    const what = ev.count && ev.count > 1 ? `The ${ev.count} messages` : 'The message'
    const to = known ? visible(label(known.info)) : 'that session'
    toast(ev.why === 'timeout' ? { title: `${what} to ${to} didn't go: it didn't wake within 2 minutes.`, description: 'Wake it from the ⋯ menu, then send the message again.', tone: 'warn', timeout: 0 } : { title: `${what} to ${to} didn't go: the session woke read-only.`, description: 'Let the page control it, then send the message again.', tone: 'warn', timeout: 0 })
    return
  }
  if (typeof ev.sid !== 'string') return
  const s = ensure(ev.sid)
  if (ev.type === 'reset') {
    s.view.reset(s.epoch && ev.epoch !== s.epoch ? RESET_NOTE : '')
    Object.assign(s, { epoch: ev.epoch, seq: 0, replayAt: 0, rebase: true, gate: null, gateKey: '', workflow: null, planfile: null, agents: [], intent: null, busy: false, compacting: '', context: null, asked: {}, refused: {} })
    return schedulePaint()
  }
  if (typeof ev.seq !== 'number') return
  if (s.epoch && ev.epoch !== s.epoch) return requestReplay(s)
  if (s.rebase) {
    s.rebase = false
    s.seq = ev.seq - 1
  }
  if (ev.seq <= s.seq) return
  if (ev.seq !== s.seq + 1) return requestReplay(s)
  if (!s.epoch) s.epoch = ev.epoch
  s.seq = ev.seq
  applySession(s, ev)
}

const SAVED_KEY = 'sf-checkpoint-dismissed'
const checkpointed = new Map<string, string>()
try {
  const saved: unknown = JSON.parse(sessionStorage.getItem(SAVED_KEY) || '{}')
  if (saved && typeof saved === 'object') for (const [sid, level] of Object.entries(saved)) if (typeof level === 'string') checkpointed.set(sid, level)
} catch {}

function markCheckpoint(sid: string, level: string) {
  if (level ? checkpointed.get(sid) === level : !checkpointed.has(sid)) return
  if (level) checkpointed.set(sid, level)
  else checkpointed.delete(sid)
  saveCheckpoints()
}

function saveCheckpoints() {
  try {
    sessionStorage.setItem(SAVED_KEY, JSON.stringify(Object.fromEntries(checkpointed)))
  } catch {}
}

let opened = ''
let openSettled = false

function noteOpening() {
  if (opened === current.key) return
  opened = current.key
  openSettled = false
}

function paint() {
  noteOpening()
  const s = current()
  setHaltSession(s && !s.info.doubled ? { sid: s.sid, name: label(s.info), own: !!s.info.verified } : null)
  setLimitsSession(s?.info.verified && !s.info.doubled ? s.sid : '')
  if (current.key.startsWith('s/')) keepTab(current.key)
  const list = [...sessions.values()]
  byId<HTMLElementTagNameMap['sf-overview']>('overview').supervisor = state.supervisor
  const listed = list.map(x => ({ ...x.info, busy: working(x), waiting: waitingOf(x) }))
  byId<HTMLElementTagNameMap['sf-overview']>('overview').sessions = listed
  byId('home').hidden = !!s
  byId('welcome').hidden = current.key !== 'overview'
  byId('projects').hidden = current.key !== 'projects'
  paintProjectPage()
  if (current.key !== landedOn) {
    landedOn = current.key
    askIdentity = landedOn === 'projects'
  }
  askForSetup()
  byId('docs').hidden = current.key !== 'docs'
  byId('file').hidden = !current.key.startsWith('f:')
  paintChangesTab()
  document.body.classList.toggle('editor', current.key.startsWith('f:') || current.key.startsWith('c:'))
  document.body.dataset.view = current.key === 'projects' || current.key === 'docs' ? current.key : current.key.startsWith('p:') ? 'project-page' : ''
  byId<HTMLElementTagNameMap['sf-file']>('file').view = files.get(current.key) ?? null
  const sessionTab = (k: string) => k.startsWith('s/') && openTabs.includes(k)
  byId<HTMLElementTagNameMap['sf-docs']>('docs').session = recent.find(sessionTab) ?? [...openTabs].reverse().find(sessionTab) ?? ''
  if (current.key === 'docs') void loadDocs()
  for (const a of document.querySelectorAll<HTMLElement>('.activity a[data-view]')) {
    if (a.dataset.view === current.key) a.setAttribute('aria-current', 'page')
    else a.removeAttribute('aria-current')
  }
  byId<HTMLElementTagNameMap['sf-projects']>('projects').sessions = listed
  void loadProjects()
  byId('live-view').hidden = !s
  byId('composer').hidden = !s
  composer.paint(s, !!s && waitingOf(s).length > 0, s?.info.readOnly ?? '')
  const ask = s && state.connected ? s.gate?.typeAsk ?? null : null
  byId<HTMLElementTagNameMap['sf-work-type-card']>('work-type-card').view = s && ask ? { sid: s.sid, ask, types: (s.gate?.types ?? []).map(t => ({ id: t.id, name: t.name })), disabled: !allowed(s, 'control') } : null
  byId<HTMLElementTagNameMap['sf-access-cards']>('access-cards').view = s && state.connected && s.info.verified && s.info.access?.length ? { sid: s.sid, cards: s.info.access, disabled: !!s.info.readOnly } : null
  byId('access-marker-text').textContent = visible(s?.info.accessMarker ?? '')
  byId('access-marker').hidden = !s || !s.info.accessMarker
  if (document.body.classList.contains('live') !== !!s) {
    document.body.classList.toggle('live', !!s)
    queueBarFit()
  }
  for (const x of list) x.view.away = x !== s
  const needs = list.some(x => waitingOf(x).length)
  const waitingCount = list.filter(x => waitingOf(x).length).length
  byId('need-badge').textContent = String(waitingCount)
  byId('need-badge').hidden = !waitingCount
  byId('need-badge').closest('a')!.setAttribute('aria-label', waitingCount ? `Welcome, ${waitingCount} waiting for you` : 'Welcome')
  byId<HTMLElementTagNameMap['sf-tabs']>('tabs').state = {
    tabs: openTabs.map(k => {
      if (k === 'overview') return { id: k, label: 'Welcome', closable: false, need: needs && !!s }
      if (k === 'projects' || k === 'docs') return { id: k, label: k === 'docs' ? 'Docs' : 'Projects', closable: true, need: false }
      if (k.startsWith('p:')) return { id: k, label: `Settings: ${visible(k.slice(2))}`, closable: true, need: false }
      if (k.startsWith('f:')) return { id: k, label: visible(fileLabel(k)), title: files.get(k)?.path ?? '', closable: true, need: false }
      if (k.startsWith('c:')) {
        const c = sessions.get(k.slice(2))
        return { id: k, label: `Changes: ${c ? visible(label(c.info)) : 'session'}`, title: c?.info.cwd || '', closable: true, need: false }
      }
      const x = sessions.get(k.slice(2))
      const twin = x ? sessionTwin(x) : { description: '', short: '' }
      return { id: k, label: x ? visible(label(x.info)) : 'Session', description: visible(twin.description), short: visible(twin.short), title: x?.info.cwd || '', closable: true, need: !!x && !!waitingOf(x).length }
    }),
    active: current.key,
  }
  if (s) {
    const bar = state.connected ? [shown(s.info.summary?.word ?? ''), s.info.modeChanged ? modeText(s) : ''].filter(Boolean).join(' · ') : state.note
    barStatus(bar)
    byId('title').title = [bar, sessionAbout(s), s.info.cwd ? visible(s.info.cwd) : ''].filter(Boolean).join('\n')
    settingsAbout.textContent = sessionAbout(s)
    paintCrumbs(s)
    byId('usage').textContent = usageText(s)
    if (s.info.signIn?.method === 'gateway') byId('usage').textContent += ` · ${GATEWAY_WARNING}`
    paintStop(s)
    const subagents = state.connected ? s.info.subagents ?? [] : []
    s.view.agentNames = subagents
    byId<HTMLElementTagNameMap['sf-subagents']>('subagents').view = { sid: s.sid, rows: subagents }
    byId<HTMLElementTagNameMap['sf-background-tasks']>('tasks').view = { sid: s.sid, rows: state.connected ? s.info.tasks ?? [] : [] }
    if (byId('strip-note').textContent !== s.compacting) byId('strip-note').textContent = s.compacting
    paintControl(s)
    paintState(s)
    paintFoot(s)
    paintNeeds()
    byId('session-foot').hidden = !byId('foot-text').textContent && byId('foot-ask').hidden && byId('session-more').hidden && byId('saved-prompts').hidden
    const notes = state.connected ? s.info.warnings ?? [] : []
    byId('warnings').replaceChildren(...notes.map(t => el('p', '', visible(t))))
    byId('warnings').hidden = !notes.length
    s.view.marks(s.info.unbacked, s.epoch)
    paintCheckpoint(s)
    paintStall(s)
    const off = !state.connected || !!offWhy(s, 'steps')
    if (inTurn(s)) for (const k of [...stepping.keys()]) if (k.startsWith(`${s.sid}:`)) stepping.delete(k)
    for (const b of byId('path-section').querySelectorAll<HTMLButtonElement>('button.stage')) b.setAttribute('aria-disabled', String(off || b.getAttribute('aria-busy') === 'true'))
    paintAgents(s)
    paintChecks(s)
    paintSide(s)
    byId<HTMLElementTagNameMap['sf-reviews']>('reviews').view = reviewsOf(s)
    byId<HTMLElementTagNameMap['sf-reviews']>('reviews').explain = { run: s.info.review?.explain ?? null, asking: explainAsking.has(s.sid) }
    byId<HTMLElementTagNameMap['sf-push-panel']>('push-panel').view = withCoverage(pushPanelOf(s), s)
    verifyPanel.view = state.connected && s.info.verified ? { sid: s.sid, disabled: '' } : null
    byId<HTMLElementTagNameMap['sf-session-facts']>('session-facts').view = state.connected ? { uncommitted: s.info.uncommitted ?? null, overlaps: s.info.overlaps ?? [], disabled: offWhy(s, 'steps') } : null
    byId<HTMLElementTagNameMap['sf-lineage']>('lineage').view = state.connected ? { info: s.info, disabled: offWhy(s, 'steps') } : null
    sessionWork.view = state.connected ? { sid: s.sid, disabled: !allowed(s, 'control'), reason: s.info.readOnly ?? '' } : null
    byId<HTMLElementTagNameMap['sf-screenshots']>('screenshots').view = state.connected ? { sid: s.sid, busy: inTurn(s) } : null
    keepPanel.view = state.connected ? { sid: s.sid, disabled: offWhy(s, 'restore') } : null
    byId<HTMLElementTagNameMap['sf-forge-panel']>('forge-panel').view = forgePanelOf(s)
    byId<HTMLElementTagNameMap['sf-pull-follow']>('pull-follow').view = pullFollowOf(s.sid, s.info, state.connected, visible(s.gate?.review?.typeOff ?? ''))
    byId<HTMLElementTagNameMap['sf-split']>('split').view = state.connected ? { sid: s.sid, info: s.info, sessions: [...sessions.values()].map(x => x.info), disabled: offWhy(s, 'steps') } : null
    byId<HTMLElementTagNameMap['sf-copies']>('copies').view = state.connected ? { sid: s.sid, cards: s.info.copies ?? [], disabled: offWhy(s, 'steps') } : null
    byId<HTMLElementTagNameMap['sf-intent']>('intent').record = s.gate?.adapter === 'knackpack' ? s.intent : null
    const rulesProject = projectFor(s)
    byId<HTMLElementTagNameMap['sf-rules']>('rules').view = state.connected && s.info.verified ? { sid: s.sid, name: label(s.info), claude: isClaude(s.info), repo: rulesProject?.name ?? s.info.project ?? '', path: rulesProject?.path ?? '', box: s.info.box ?? '' } : null
    paintChangesCard(s)
    void loadChanges(s)
    void loadGate(s)
  } else {
    byId('changes-card').hidden = true
    byId<HTMLElementTagNameMap['sf-rules']>('rules').view = null
    byId<HTMLElementTagNameMap['sf-reviews']>('reviews').view = null
    byId<HTMLElementTagNameMap['sf-push-panel']>('push-panel').view = null
    verifyPanel.view = null
    byId<HTMLElementTagNameMap['sf-session-facts']>('session-facts').view = null
    byId<HTMLElementTagNameMap['sf-lineage']>('lineage').view = null
    sessionWork.view = null
    byId<HTMLElementTagNameMap['sf-screenshots']>('screenshots').view = null
    keepPanel.view = null
    byId<HTMLElementTagNameMap['sf-forge-panel']>('forge-panel').view = null
    byId<HTMLElementTagNameMap['sf-pull-follow']>('pull-follow').view = null
    byId<HTMLElementTagNameMap['sf-split']>('split').view = null
    byId<HTMLElementTagNameMap['sf-copies']>('copies').view = null
    barStatus(state.connected ? '' : state.note)
    byId('usage').textContent = ''
    paintStop(null)
    byId<HTMLElementTagNameMap['sf-subagents']>('subagents').view = null
    byId<HTMLElementTagNameMap['sf-background-tasks']>('tasks').view = null
    paintSide(null)
  }
  for (const x of list) for (const n of x.info.accessNotes ?? []) notify(x.sid, label(x.info), n.text, `access-note:${x.sid}:${n.id}`)
  watchNotify(list.map(x => ({ sid: x.sid, name: label(x.info), cards: [...waitingOf(x).map(c => c.id).filter(id => typeof id === 'string'), ...(x.info.access ?? []).flatMap(c => (c.id ? [c.id] : []))], pushHeld: x.info.push?.result === 'held' && !x.info.push.running ? x.info.push.at || 0 : 0 })))
  byId<HTMLElementTagNameMap['sf-recap']>('recap').show(state.connected && s?.info.verified ? s.sid : '', !document.hidden, !!s?.info.doubled)
  document.title = needs ? 'Needs you · Software Factory' : 'Software Factory'
  saveTabs()
}

function paintStop(s: Session | null) {
  const b = byId('stop')
  const live = !!s && state.connected
  const why = s ? offWhy(s, 'stop') : ''
  const moving = !!s && live && working(s) && !waitingOf(s).length
  b.hidden = !live || (!!why && !moving)
  b.classList.toggle('working', moving)
  if (b.getAttribute('aria-busy') !== 'true') b.setAttribute('aria-disabled', String(!!why))
  const tip = why || stopName
  if (stopTip.textContent !== tip) stopTip.textContent = tip
  const said = s && live ? shown(s.info.summary?.word ?? '') : ''
  if (byId('stop-said').textContent !== said) byId('stop-said').textContent = said
  b.setAttribute('aria-describedby', why ? stopTip.id : 'stop-said')
}

function paintChangesCard(s: Session) {
  const c = s.changes
  byId('changes-card').hidden = !c
  if (!c) return
  const more = c.more ? ' or more' : ''
  const viewed = c.files.filter(f => f.viewed).length
  byId('changes-summary').textContent = `${c.commits.length}${more} ${plural(c.commits.length, 'commit')}, ${c.files.length}${more} ${plural(c.files.length, 'file')} changed${c.files.length ? `, ${viewed} viewed` : ''}.`
}

function paintChangesTab() {
  const view = byId<HTMLElementTagNameMap['sf-changes']>('changes')
  const s = current.key.startsWith('c:') ? sessions.get(current.key.slice(2)) ?? null : null
  if (!s) {
    view.changes = null
    return
  }
  view.forkable = forkable(s)
  view.readOnly = s.info.readOnly ?? ''
  view.changes = s.changes
  void loadChanges(s)
}

function paintControl(s: Session) {
  const i = s.info
  const button = byId<HTMLButtonElement>('control-button')
  const c = i.control ?? { text: '', action: '' }
  const text = visible(c.confirmText && armed.has(`${s.sid}:control`) ? c.confirmText : c.text)
  const action = c.action
  byId('control').classList.toggle('alert', !!c.alert)
  const commands = allowed(s, 'copy') ? i.commands : undefined
  const boxed = action === 'wake'
  const notice = !!action && action !== 'read-only' && !boxed
  paintBranchMenu(s)
  byId('menu-terminal').hidden = !commands?.attach && !commands?.logs
  byId('foot-text').textContent = notice || boxed ? '' : text
  byId('foot-text').classList.toggle('bad', c.tone === 'bad')
  byId('control-text').textContent = text
  button.dataset.action = action === 'wake' || action === 'release' ? action : 'control'
  busy(button, controlBusy.has(s.sid))
  const labels = [c.label ?? '', c.confirm ?? '']
  const shown = labels[1] && armed.has(`${s.sid}:control`) ? 1 : 0
  ;[...button.children].forEach((span, n) => {
    span.textContent = labels[n] ?? ''
    span.classList.toggle('off', n !== shown)
  })
  byId('control-cancel').hidden = shown !== 1
  byId('control').hidden = !notice
}

const WAKE_WAIT = 120000
function wakeOnOpen(s: Session) {
  if (openSettled || !state.connected) return
  openSettled = true
  if (waking.has(s.sid) || !allowed(s, 'wake')) return
  setTimeout(() => void wakeSession(s, true))
}

function paintState(s: Session) {
  const box = byId('session-state')
  const started = waking.get(s.sid)
  if (started !== undefined && (s.info.live || Date.now() - started > WAKE_WAIT)) waking.delete(s.sid)
  wakeOnOpen(s)
  const now = waking.has(s.sid) ? 'waking' : state.connected && allowed(s, 'wake') ? 'stopped' : ''
  box.hidden = !now
  box.parentElement!.classList.toggle('state-only', !!now && s.view.empty)
  if (box.dataset.state === `${s.sid}:${now}`) return
  const kept = box.dataset.state?.startsWith(`${s.sid}:`) ? box.firstElementChild as HTMLElement | null : null
  box.dataset.state = `${s.sid}:${now}`
  if (!now) return void box.replaceChildren()
  const panel = kept ?? statePanel(s)
  if (!kept) box.replaceChildren(panel)
  const waitingNow = now === 'waking'
  panel.querySelector('.empty-state-title')!.textContent = waitingNow ? 'Waking the session…' : 'This session is stopped'
  panel.querySelector(':scope > p')!.textContent = waitingNow ? 'Its conversation comes back once it reconnects. This takes a few seconds.' : 'Its conversation comes back when it wakes. Send a message to wake it, or wake it now.'
  busy(panel.querySelector('button')!, waitingNow)
}

function statePanel(s: Session): HTMLElement {
  const wake = button('Wake it', 'primary small', () => {
    if (!waking.has(s.sid)) void wakeSession(s)
  }, 'button', 'wake-it')
  return emptyState('', { title: ' ', icon: 'stop', action: wake })
}

function paintFoot(s: Session) {
  const i = s.info
  const managed = allowed(s, 'manage') && state.connected
  const stop = !!i.running
  let pending = busyManage.get(s.sid)
  if (pending && (Date.now() - pending.at > 30000 || (pending.action === 'stop' && !stop))) {
    busyManage.delete(s.sid)
    pending = undefined
  }
  const asked = footAsk.get(s.sid)
  if (asked && (!managed || (asked === 'stop') !== stop)) footAsk.delete(s.sid)
  const offer = managed && !stop ? removals.get(s.sid)?.offer ?? null : null
  const ask = footAsk.get(s.sid) ?? (offer ? 'force' : '')
  const manage = byId<HTMLButtonElement>('menu-manage')
  manage.hidden = !managed
  manage.disabled = !!pending
  manage.querySelector('sf-icon')!.setAttribute('name', stop ? 'stop' : 'trash')
  byId('menu-manage-text').textContent = stop ? 'Stop session' : 'Delete session'
  byId('menu-settings').hidden = !state.connected
  byId('menu-access').hidden = !state.connected || !i.verified
  byId('menu-preview').hidden = !state.connected || !i.verified
  previewOff(offWhy(s, 'preview'))
  const settings = !byId('menu-settings').hidden
  const acts = ['menu-issues', 'menu-bring-main', 'menu-fork', 'menu-access', 'menu-preview', 'menu-terminal'].some(id => !byId(id).hidden)
  byId('menu-sep-actions').hidden = !settings || !acts
  byId('menu-sep-manage').hidden = !managed || (!settings && !acts)
  const menu = byId('session-menu')
  byId('session-more').hidden = !!ask || (!settings && !acts && !managed)
  if (byId('session-more').hidden && menu.matches(':popover-open')) menu.hidePopover()
  byId('foot-ask').hidden = !ask
  const go = byId<HTMLButtonElement>('ask-confirm')
  busy(go, !!ask && !!pending)
  if (!ask) return
  const name = visible(label(i))
  const text = byId('foot-text')
  text.classList.remove('bad')
  text.textContent = ask === 'stop' ? `Stop ${name}? Wake brings it back.` : ask === 'remove' ? `Delete ${name} and its worktree?` : removals.get(s.sid)?.message ?? ''
  const words = ask === 'stop' ? 'Stop' : ask === 'remove' ? 'Delete' : offer?.flag === 'discard' ? `Discard the unpushed work (${offer.value}) and delete` : `Delete the worktree folder anyway (${offer?.value ?? ''})`
  if (go.textContent !== words) go.textContent = words
  byId<HTMLButtonElement>('ask-cancel').disabled = !!pending
}

function paintNeeds() {
  const s = current()
  const box = byId('needs-settings')
  const top = s && state.connected ? [sessionWork.attention, keepPanel.attention, capsAttention()].filter(a => a !== null).sort((a, b) => a.rank - b.rank)[0] ?? null : null
  if (!top) {
    box.hidden = true
    byId('needs-said').textContent = ''
    return
  }
  const said = `${top.title} ${top.text}`
  if (box.hidden || byId('needs-said').textContent !== said) byId('needs-said').textContent = said
  byId('needs-title').textContent = top.title
  byId('needs-text').textContent = top.text
  box.dataset.section = top.section
  box.classList.toggle('alert', top.alert)
  box.hidden = false
}

function openSettings(section: SettingsSection | '' = '') {
  const s = current()
  if (s && state.connected) openSessionSettings({ about: settingsAbout, work: sessionWork, keep: keepPanel }, s.sid, section)
}

async function stopOrDelete(s: Session, action: 'stop' | 'remove', body: Record<string, unknown> = {}, onPage = false): Promise<void> {
  const name = visible(label(s.info))
  const stop = action === 'stop'
  const problem = await manage(s, stop ? '/api/stop-session' : '/api/remove-session', body)
  if (problem && onPage && !stop && removals.get(s.sid)?.offer) return
  toast(problem ? { id: `manage:${s.sid}`, title: stop ? `${name} wasn't stopped` : `${name} wasn't deleted`, description: problem, tone: 'bad', timeout: 0 } : { id: `manage:${s.sid}`, title: stop ? `${name} is stopping.` : `${name} was deleted.`, tone: 'ok' })
}

function paintCheckpoint(s: Session) {
  const c = s.context
  const shown = !!c && !s.info.checkpointSaved && checkpointed.get(s.sid) !== c.level
  if (c && shown && byId('checkpoint').hidden) byId('checkpoint-said').textContent = c.said
  byId('checkpoint').hidden = !shown
  byId('checkpoint').classList.toggle('alert', !!c?.stop)
  if (!c) return
  byId('checkpoint-text').textContent = c.text
  checkpointOff(state.connected ? offWhy(s, 'checkpoint') : 'Works once the page is connected again.')
}

const stallDismissed = new Map<string, number>()

function paintStall(s: Session) {
  const at = s.info.stalledSince ?? 0
  const shown = state.connected && !!s.info.stalled && at > 0 && stallDismissed.get(s.sid) !== at
  const minutes = Math.floor((Date.now() - (at || Date.now())) / 60000)
  const since = at ? new Date(at).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }) : ''
  if (shown && byId('stall').hidden) byId('stall-said').textContent = `No report from the session for ${minutes} ${minutes === 1 ? 'minute' : 'minutes'}.`
  byId('stall').hidden = !shown
  if (!shown) return
  const attach = allowed(s, 'copy') ? s.info.commands?.attach ?? '' : ''
  byId('stall-text').textContent = `${agentWord(s.info.agent)} is in its turn and hasn't reported anything for ${minutes} ${minutes === 1 ? 'minute' : 'minutes'}, since ${since}. This rests on the session's own reports, so it's only a hint: it may still be working, such as on a long command. ${attach ? 'Attach to look, or stop the turn.' : 'Stop the turn if it seems stuck.'}`
  byId('stall-copy').hidden = !attach
  byId('stall-copy').dataset.command = attach
}

function forgetSession(sid: string) {
  const s = sessions.get(sid)
  if (!s) return
  sessions.delete(sid)
  removals.delete(sid)
  stallDismissed.delete(sid)
  markCheckpoint(sid, '')
  s.view.remove()
  closeTab(`s/${sid}`)
}

function reviewsOf(s: Session): ReviewsView | null {
  const i = s.info
  if (!allowed(s, 'review')) return null
  const review = i.review && Array.isArray(i.review.roles) && i.review.commit ? i.review : null
  const gate = s.gate
  const offer = gate?.review
  const disabled = !state.connected ? 'Reviews start once the page is connected again.' : offer ? offer.reason : i.readOnly ?? ''
  return { sid: s.sid, review, disabled, explainOff: visible(offer?.explainOff ?? ''), readOnly: i.readOnly ?? '', asking: reviewAsking.has(s.sid), pushing: pushAsking.has(s.sid) || !!i.push?.running, pushed: pushedHead(s), pushSaid: pushSaid.get(s.sid) ?? null, reviewer, planned: Array.isArray(offer?.planned) ? offer.planned : [], gate: gate?.reviewers ?? [], allowed: gate?.allowed, missing: gate?.missing ?? [], head: gate?.head ?? '', testList: i.review?.testList ?? null, testAsking: testAsking.has(s.sid),
    linked: findingLinks(s.sid, review), flow: gate?.flow ?? null, reviewWait: offer?.wait ?? '', reviewPrimary: !!offer?.primary, pushWait: gate?.pushOffer?.reason ?? '', typeOff: offer?.typeOff ?? '', catalog: gate?.catalog ? { state: gate.catalog, why: typeof gate.catalogWhy === 'string' ? gate.catalogWhy : '' } : undefined }
}

const findingChecks = new Map<string, { key: string; found: string[]; done: boolean }>()
const COMMIT = /^[0-9a-f]{40}$/

function findingLinks(sid: string, review: SessionReview | null): { commit: string; paths: string[] } | undefined {
  if (!review || review.running || !COMMIT.test(review.commit)) return undefined
  const paths = [...new Set(review.roles.flatMap(r => (Array.isArray(r.findings) ? r.findings : []).map(f => f?.path).filter((p): p is string => typeof p === 'string' && repoPath(p))))].slice(0, 20)
  if (!paths.length) return undefined
  const key = `${review.commit}\n${paths.join('\n')}`
  const had = findingChecks.get(sid)
  if (had?.key === key) return had.done ? { commit: review.commit, paths: had.found } : undefined
  const now = { key, found: [] as string[], done: false }
  findingChecks.set(sid, now)
  void request('/api/file-check', { sid, commit: review.commit, paths }).then(({ ok, body }) => {
    if (findingChecks.get(sid) !== now) return
    now.done = true
    if (ok && Array.isArray(body.found)) now.found = body.found.filter((p): p is string => typeof p === 'string' && paths.includes(p))
    else setTimeout(() => findingChecks.get(sid) === now && findingChecks.delete(sid), RECHECK_MS)
    paint()
  })
  return undefined
}

function pushPanelOf(s: Session): PushPanelView | null {
  const i = s.info
  if (!i.verified || !i.project) return null
  const push = i.push && Array.isArray(i.push.missing) ? i.push : null
  const gate = state.connected && s.gate?.head ? s.gate : null
  pushOutcome(s)
  return { sid: s.sid, push, disabled: i.readOnly || (state.connected ? '' : 'Answers go through once the page is connected again.'), ask: offWhy(s, 'ask'), answering: answerAsking.has(s.sid), flagged: gate?.flagged ?? [], flagsRead: gate ? gate.flagsRead !== false : true, checks: i.checks ?? [], typeChange: gate && push && gate.head === push.commit ? typeChangeOf(gate.typeChange) : null }
}

function withCoverage(view: PushPanelView | null, s: Session): PushPanelView | null {
  const commit = view?.push?.commit ?? ''
  if (!view || !commit) return view
  const coverage = reviewCoverage(s.info.review, commit)
  return coverage.length ? { ...view, coverage } : view
}

function forgePanelOf(s: Session): ForgePanelView | null {
  const i = s.info
  if (!i.verified || !Array.isArray(i.forge) || !i.forge.length) return null
  return { forge: i.forge, disabled: i.readOnly || (state.connected ? '' : 'Answers go through once the page is connected again.'), answering: forgeAsking.has(s.sid) }
}

function paintAgents(s: Session) {
  const list = byId('agents')
  list.replaceChildren()
  if (!s.agents.length) return list.append(emptyState('None yet.', { tag: 'li' }))
  for (const a of s.agents.slice(-12).reverse()) {
    const li = el('li')
    const row = el('div', 'row')
    row.append(el('span', '', a.type.replace(/^knackpack:/, '')), el('span', 'spacer'), el('span', `tag${a.status === 'failed' || a.status === 'killed' ? ' bad' : a.status === 'completed' ? ' ok' : ''}`, a.status))
    li.append(row)
    if (a.description) li.append(el('div', 'small muted', shown(a.description)))
    list.append(li)
  }
}

function paintChecks(s: Session) {
  const gate = state.connected ? s.gate : null
  const disabled = !state.connected || !allowed(s, 'control')
  const required = (gate?.reviewers ?? []).filter(r => gate?.path?.required.includes(r.type))
  for (const { check, node } of syncChecks(required)) {
    const r = gate?.reviewers?.find(x => x.type === check.type) ?? null
    node.status = { gate: r, sid: s.sid }
  }
  const drafting = (state.connected && inTurn(s)) || !!gate?.path?.busy
  paintPath(byId('path'), gate?.path ?? null, byId('path-card'), state.connected && working(s) && !waitingOf(s).length)
  byId('path-section').hidden = !s.gate
  const size = byId<HTMLSelectElement>('size')
  const types = gate?.types ?? []
  const unpicked = gate?.chosen === false
  const typesKey = JSON.stringify([unpicked, types.map(t => [t.id, t.name])])
  const focused = document.activeElement === size
  if (types.length && size.dataset.types !== typesKey && !focused) {
    size.dataset.types = typesKey
    size.replaceChildren(...(unpicked ? [option('Pick a work type', '', { disabled: true })] : []), ...types.map(t => option(visible(t.name), t.id)))
  }
  const typeNow = shownType(gate)
  if (typeNow !== null && !focused && [...size.options].some(o => o.value === typeNow)) size.value = typeNow
  paintTeam(s, gate)
  size.disabled = disabled || !gate
  byId('size-note').textContent = gate?.sizeNote ?? ''
  byId('size-note').hidden = !gate?.sizeNote
  byId('docs-note').textContent = visible(gate?.docsNote ?? '')
  byId('docs-note').hidden = !gate?.docsNote
  const doc = gate?.planDoc
  const plan = doc && gate?.size === 'change' ? doc : null
  byId<HTMLElementTagNameMap['sf-approval']>('approval').view = plan && { note: plan.note ?? '', path: plan.path, text: plan.text, hash: plan.hash, approved: !!plan.approved, changed: !!plan.changed, draft: drafting && !plan.approved, disabled: disabled || waiting(s.asked.plan, plan.hash), hold: gate?.holds?.approvePlan ?? '', refused: s.refused.plan?.hash === plan.hash ? s.refused.plan.text : '', status: plan.status ?? '' }
  const cause = doc && gate?.size === 'incident' ? doc : null
  byId<HTMLElementTagNameMap['sf-approval']>('cause-approval').view = cause && { kind: 'root-cause', note: cause.note ?? '', path: cause.path, text: cause.text, hash: cause.hash, approved: !!cause.approved, changed: !!cause.changed, draft: drafting && !cause.approved, disabled: disabled || waiting(s.asked.plan, cause.hash), hold: gate?.holds?.approvePlan ?? '', refused: s.refused.plan?.hash === cause.hash ? s.refused.plan.text : '', status: cause.status ?? '' }
  byId<HTMLElementTagNameMap['sf-approval']>('approval').planReview = plan ? { run: s.info.review?.planReview ?? null, asking: planAsking.has(s.sid), offered: !!gate?.planReview?.offered } : null
  const reqs = gate?.size === 'change' && gate.requirements?.hash ? gate.requirements : null
  byId<HTMLElementTagNameMap['sf-approval']>('req-approval').view = reqs && { kind: 'requirements', note: reqs.note ?? '', path: reqs.path, text: reqs.text, hash: reqs.hash, approved: !!reqs.approved, changed: !!reqs.changed, draft: drafting && !reqs.approved, disabled: disabled || waiting(s.asked.requirements, reqs.hash), hold: gate?.holds?.approveRequirements ?? '', refused: s.refused.requirements?.hash === reqs.hash ? s.refused.requirements.text : '', previous: reqs.previous ?? '', status: reqs.status ?? '' }
  paintExceptions(s)
  const project = projectFor(s)
  byId<HTMLElementTagNameMap['sf-project-agents']>('project-agents').view = gate ? { project: project?.path ?? '', rounds: project?.rounds ?? 0, roundsMax: project?.roundsMax ?? 0, prComment: !!project?.prComment, type: project?.type ?? '', types: types.map((t): [string, string] => [t.id, t.name]), autoFindings: project?.autoFindings ?? false, disabled, hold: project?.hold } : null
  byId<HTMLElementTagNameMap['sf-packs']>('packs').view = gate && project?.path ? { project: project.path, disabled } : null
  byId<HTMLElementTagNameMap['sf-reviewer-agents']>('reviewer-agents').view = gate && project?.path ? { project: project.path, disabled } : null
  reviewModels.view = gate && project?.path ? { project: project.path, disabled } : null
  paintSteps(byId('path-rail'), byId('path'), [{ title: 'Project settings', target: byId('project-agents') }])
}

function shownType(gate: GateEvent | null | undefined): string | null {
  if (gate?.chosen === false) return ''
  return gate?.workType || gate?.size || null
}

function projectFor(s: Session): Project | null {
  return projectList.find(p => p.name === s.info.project) ?? null
}

async function loadGate(s: Session, force = false) {
  const review = s.info.review
  const key = `${working(s)}:${review?.commit ?? ''}:${review?.running ?? ''}:${(review?.roles ?? []).map(r => r.state).join(',')}:${s.info.push?.at ?? ''}:${s.workflowSeq}:${s.info.running ?? ''}:${s.info.step ?? ''}:${waitingOf(s).length > 0}:${s.info.actions?.steps ?? ''}:${s.agents.map(a => a.status).join(',')}`
  if (!state.connected || !s.info.verified || !s.info.project || (!force && s.gateKey === key && Date.now() - s.gateAt < 15000)) return
  if (!force && Date.now() - s.gateAt < 3000) return void setTimeout(schedulePaint, 3100 - (Date.now() - s.gateAt))
  s.gateAt = Date.now()
  s.gateKey = key
  const a = await request('/api/gate', { sid: s.sid })
  const body = a.ok ? (a.body as { gate?: GateEvent }) : null
  if (!body?.gate || !Array.isArray(body.gate.reviewers) || !Array.isArray(body.gate.missing)) {
    if (a.status === 0 || a.status >= 500) s.gateKey = ''
    return
  }
  s.gate = body.gate
  if (current() === s) schedulePaint()
  setTimeout(() => current() === s && schedulePaint(), 15100)
}

let teamShown: TeamView | null = null
let teamFor = ''

function setupLines(v: TeamView): HTMLElement[] {
  const setup = v.setup
  if (!setup) return []
  const own = setup.types.filter(t => !t.builtin)
  const items = [
    `Workflow: ${setup.adapter === 'knackpack' ? 'knackpack' : 'the built-in steps'}`,
    `Bug hunter: ${visible(setup.roles['bug-hunter'] ?? '')}; simplicity checker: ${visible(setup.roles.simplicity ?? '')}`,
    ...own.map(t => `Work type ${visible(t.name)}: ${t.steps.join(', ')}; ${t.push ? 'pushes' : "doesn't push"}; edits ${t.edits}${t.roles.length ? `; needs ${t.roles.join(' and ')}` : ''}`),
    ...(setup.defaultType ? [`Default work type: ${visible(setup.defaultType)}`] : []),
    ...(setup.agents.length ? [`Reviewers added: ${setup.agents.map(a => visible(a)).join(', ')}`] : []),
    ...setup.fileRules.map(f => [f.agent ? `Files ${visible(f.pattern)} need ${visible(f.agent)}` : '', f.instruction ? `Reviewers of files ${visible(f.pattern)} get the team's rule: ${visible(f.instruction)}` : ''].filter(Boolean).join('; ')),
    ...(setup.protect?.length ? [`Claude Code asks you before writing: ${setup.protect.map(p => visible(p)).join(', ')}`] : []),
    `Review rounds before you decide: ${setup.rounds}`,
    ...v.setupProblems.map(p => `Problem: ${p}`),
  ]
  const list = el('ul')
  list.append(...items.map(t => el('li', '', t)))
  return [el('p', 'small muted', 'What approving it sets up, with this project’s own settings:'), list]
}

function paintTeam(s: Session, gate: GateEvent | null) {
  const note = gate?.team?.note ?? ''
  if (byId('team-note').textContent !== note) byId('team-note').textContent = note
  byId('team-note').hidden = !note
  if (teamFor !== s.sid) {
    teamFor = s.sid
    teamShown = null
  }
  byId('team-row').hidden = !note && !gate?.team?.approved && !teamShown
  byId('team-open').setAttribute('aria-expanded', String(!!teamShown))
  const view = byId('team-view')
  view.hidden = !teamShown
  if (!teamShown) return
  byId('team-path').textContent = `${teamShown.path}${teamShown.head ? ` at commit ${shortSha(teamShown.head)}` : ''}${teamShown.approved ? (teamShown.approved.same ? ', approved' : ', changed since you approved it') : ', not approved yet'}`
  const remote = teamShown.remote ?? []
  byId('team-remote').textContent = teamShown.text === null ? '' : !remote.length ? "The software factory hasn't fetched the remote's main branch yet, so it can't say whether this version is on it." : remote.map(r => (r.same ? `This version matches the remote's ${visible(r.branch)}.` : r.present ? `This version differs from the one on the remote's ${visible(r.branch)}.` : `The remote's ${visible(r.branch)} has no team file.`)).join(' ')
  byId('team-text').textContent = teamShown.text === null ? 'This commit has no team file.' : visibleCommand(teamShown.text)
  byId('team-problems').replaceChildren(...teamShown.problems.map(p => el('li', '', visible(p))))
  byId('team-setup').replaceChildren(...(teamShown.problems.length ? [] : setupLines(teamShown)))
  const approve = byId<HTMLButtonElement>('team-approve')
  approve.hidden = teamShown.text === null || !!teamShown.problems.length || !!teamShown.approved?.same
  byId<HTMLButtonElement>('team-forget').hidden = !teamShown.approved
}

async function teamOp(op: 'read' | 'approve' | 'forget') {
  const s = current()
  const project = s ? projectFor(s) : null
  if (!s || !project) return void toast({ title: 'Add this project first.', description: 'The team file is read for projects in your list, under Projects.', tone: 'bad' })
  const a = await request('/api/team', { path: project.path, op, ...(op === 'approve' ? { sha: teamShown?.sha ?? '' } : {}) })
  if (current()?.sid !== s.sid) return
  if (!a.ok) return void toast({ title: op === 'approve' ? "The team file wasn't approved." : op === 'forget' ? 'The team file is still in use.' : "The team file couldn't be read.", description: a.message, tone: 'bad' })
  teamShown = a.body as unknown as TeamView
  if (op !== 'read') toast({ title: op === 'approve' ? 'You approved the team file.' : 'This project uses the built-in setup now.', tone: 'ok' })
  if (op !== 'read') void loadGate(s, true)
  paintTeam(s, s.gate ?? null)
  if (op !== 'read') byId('team-text').focus()
}

async function openTeam() {
  if (teamShown) {
    teamShown = null
    const s = current()
    if (s) paintTeam(s, s.gate ?? null)
    return
  }
  await whileBusy(byId<HTMLButtonElement>('team-open'), () => teamOp('read'))
}

function paintExceptions(s: Session) {
  const gate = s.gate
  const key = gate ? `${s.sid}:${gate.branch}:${gate.head}:${s.auditSeen}` : ''
  if (key && s.audit?.key !== key && state.connected && (allowed(s, 'control') || !!s.info.doubled)) {
    s.audit = { key, entries: s.audit?.entries ?? [], refusals: s.audit?.refusals ?? {}, history: s.audit?.history ?? [], friction: s.audit?.friction ?? [] }
    void request('/api/audit', { sid: s.sid, branch: gate?.branch ?? '' }).then(a => {
      const v = a.body as { entries?: AuditEntry[]; refusals?: Record<string, number>; history?: unknown[]; friction?: unknown[] }
      if (!a.ok || s.audit?.key !== key) return
      s.audit = { key, entries: Array.isArray(v.entries) ? v.entries : [], refusals: v.refusals && typeof v.refusals === 'object' ? v.refusals : {}, history: Array.isArray(v.history) ? v.history.filter(isHistoryLine) : [], friction: Array.isArray(v.friction) ? v.friction.filter((t): t is string => typeof t === 'string') : [] }
      if (current() === s) paint()
    })
  }
  const lines = s.audit?.history ?? []
  const tips = s.audit?.friction ?? []
  const path = gate?.path
  const inPush = !path || (!path.line && path.stages.some(st => st.id === 'push'))
  byId<HTMLElementTagNameMap['sf-history']>('exceptions').view = inPush ? { lines, tips, label: 'History on this branch, newest first' } : null
  byId<HTMLElementTagNameMap['sf-history']>('session-history').view = gate && !inPush ? { lines, tips, heading: 'History', label: "What happened on this session's branch and in its project, newest first." } : null
}

function isHistoryLine(v: unknown): v is HistoryLine {
  return isRecord(v) && typeof v.text === 'string' && typeof v.tone === 'string' && typeof v.time === 'number'
}

function labelOfSid(sid: string): string {
  const x = sessions.get(sid)
  return x ? label(x.info) : ''
}

function projectOf(info: SessionInfo): Project | null {
  if (info.project) return projectList.find(p => p.name === info.project) ?? null
  const cwd = info.cwd || ''
  return projectList.filter(p => cwd === p.path || cwd.startsWith(`${p.path}/`)).sort((a, b) => b.path.length - a.path.length)[0] ?? null
}


let projectList: Project[] = []
let projectsKnown = false

function paintProjectPage() {
  const page = byId<HTMLElementTagNameMap['sf-project-page']>('project-page')
  const name = current.key.startsWith('p:') ? current.key.slice(2) : ''
  page.hidden = !name
  page.view = name ? { name, project: projectList.find(p => p.name === name) ?? null, known: projectsKnown } : null
}
let commitIdentity: CommitIdentity | null | undefined

function paintCrumbs(s: Session) {
  const cwd = s.info.cwd || ''
  const project = projectOf(s.info)
  const crumb = (text: string, view = '', reveal = '') => {
    const li = el('li')
    if (!view) {
      li.append(el('span', '', text))
      return li
    }
    const a = el('a', '', text)
    a.href = './'
    a.dataset.view = view
    if (reveal) a.dataset.reveal = reveal
    li.append(a)
    return li
  }
  const list = byId('crumbs-list')
  const key = JSON.stringify([cwd, project?.name, project?.path, label(s.info)])
  if (list.dataset.key === key) return
  list.dataset.key = key
  const here = el('li')
  here.append(el('h1', '', visible(label(s.info))))
  here.setAttribute('aria-current', 'page')
  const folder = cwd.replace(/\/+$/, '')
  const parts = project ? [welcomeCrumb(), crumb('Projects', 'projects'), crumb(project.name, 'projects', project.path)] : [welcomeCrumb(), ...(folder ? [crumb(baseName(folder))] : [])]
  if (!project && folder) parts[parts.length - 1]!.title = folder
  list.replaceChildren(...parts, here)
}

async function loadProjects(force = false) {
  if (!state.connected || (!force && Date.now() - projectsAt < 10000)) return
  projectsAt = Date.now()
  const a = await request('/api/projects')
  const body = a.ok && Array.isArray(a.body.projects) ? (a.body as unknown as ProjectsView) : null
  if (body) {
    byId<HTMLElementTagNameMap['sf-projects']>('projects').view = body
    askForSetup()
  }
  if (body) {
    reviewer = body.reviewer ?? null
    starterNames = new Map((body.starters ?? []).map(a => [a.id, a.name]))
    setAgentNames(body.starters ?? [])
    setBranchStarters(body.starters)
    schedulePaint()
  }
  if (body) projectList = body.projects.map(p => ({ ...p, agents: Array.isArray(p.agents) ? p.agents.filter(a => typeof a === 'string') : [] }))
  if (body) {
    projectsKnown = true
    paintProjectPage()
  }
}

function twinWords(i: SessionInfo): string {
  return i.agent ? agentName(i.agent) : ''
}

function sessionTwin(x: Session): { description: string; short: string } {
  const name = label(x.info)
  const twins = openTabs.flatMap(k => {
    const y = k.startsWith('s/') && k !== `s/${x.sid}` ? sessions.get(k.slice(2)) : undefined
    return y && label(y.info) === name ? [y] : []
  })
  if (!twins.length) return { description: '', short: '' }
  const words = twinWords(x.info)
  const sid = x.sid.slice(0, 8)
  if (twins.some(y => twinWords(y.info) === words)) return { description: [words, sid].filter(Boolean).join(', '), short: sid }
  return { description: words, short: words }
}

async function loadChanges(s: Session, force = false) {
  const key = `${s.gate?.head ?? ''}:${s.gate?.branch ?? ''}:${working(s)}:${s.info.review?.commit ?? ''}:${s.info.review?.running ?? ''}:${s.info.push?.at ?? ''}:${s.compare.from}:${s.compare.commit}`
  if (!state.connected || (s.changesKey === key && !force)) return
  if (!force && Date.now() - s.changesAt < 5000) return void setTimeout(schedulePaint, 5100 - (Date.now() - s.changesAt))
  s.changesAt = Date.now()
  const asked = { ...s.compare }
  const a = await request('/api/changes', asked.from === 'fork' ? { sid: s.sid } : asked.from === 'commit' ? { sid: s.sid, from: 'commit', commit: asked.commit } : { sid: s.sid, from: asked.from })
  if (asked.from !== s.compare.from || asked.commit !== s.compare.commit) return
  if (a.status === 409 && asked.from !== 'fork') {
    toast({ id: `changes:${s.sid}`, title: 'That comparison isn’t available.', description: a.message, tone: 'warn' })
    s.compare = { from: 'fork', commit: '' }
    s.changesKey = ''
    return loadChanges(s, true)
  }
  const body = a.ok ? (a.body as { changes?: Changes | null }) : null
  if (body) s.changesKey = key
  else setTimeout(schedulePaint, 5100)
  s.changes = body?.changes ?? null
  if (changesSession() === s) schedulePaint()
}

async function markViewed(s: Session | null, d: { path: string; blob: string; viewed: boolean }) {
  if (!s) return
  const flip = (on: boolean) => {
    if (!s.changes) return
    s.changes = { ...s.changes, files: s.changes.files.map(f => (f.path === d.path && f.blob === d.blob ? { ...f, viewed: on, stale: on ? false : f.stale } : f)) }
    if (changesSession() === s) byId<HTMLElementTagNameMap['sf-changes']>('changes').changes = s.changes
  }
  flip(d.viewed)
  const { ok, message } = await request('/api/viewed', { sid: s.sid, ...d })
  if (ok) return
  flip(!d.viewed)
  toast({ id: `viewed:${s.sid}`, title: d.viewed ? 'The file wasn’t marked viewed.' : 'The viewed mark wasn’t cleared.', description: message, tone: 'bad' })
}

async function markSignIn() {
  if (await signInState(request)) void loadProjects(true)
}

function askForSetup() {
  if (current.key !== 'projects' || document.querySelector('dialog[open]')) return
  const view = byId<HTMLElementTagNameMap['sf-projects']>('projects')
  if (askIdentity && view.needsIdentity) {
    askIdentity = false
    openIdentity()
  }
}

function openSignIn() {
  void claudeLogin(request, title => toast({ title, tone: 'ok' }), () => void markSignIn(), reviewer?.signIn ?? null)
}

function openIdentity() {
  editIdentity(request, commitIdentity ?? null, (id, said, tone) => {
    commitIdentity = id
    toast({ id: 'identity', title: said, description: `${visible(id.name)} <${visible(id.email)}>`, tone })
    void loadProjects(true)
  })
}

function identityAction(a: EngineAnswer): Toast['action'] {
  return a.error === 'no commit identity' ? { label: 'Set Git name and email', run: openIdentity } : undefined
}

function signInAction(a: EngineAnswer): Toast['action'] {
  return a.error === 'not signed in' || a.error === 'sign-in' ? { label: 'Reviewers’ sign-in', run: openSignIn } : undefined
}

async function markIdentity() {
  commitIdentity = await identityState(request)
  schedulePaint()
}

byId('conversations').addEventListener('sf-answer', async e => {
  const sid = (e.target as Element).closest('sf-conversation')?.dataset.sid
  schedulePaint()
  const a = sid ? await request('/api/answer', { sid, ...e.detail }) : null
  if (!a?.ok) {
    ;(e.target as CardHost).error = a ? a.message : 'The page lost track of this question. Reload the page.'
    return schedulePaint()
  }
})
byId('conversations').addEventListener('sf-settled', () => {
  if (!byId<HTMLTextAreaElement>('text').disabled) byId('text').focus()
})
byId('packs').addEventListener('sf-packs-changed', () => {
  const s = current()
  if (s) void loadGate(s, true)
})
byId('reviews').addEventListener('sf-review', e => void startReview(current(), e.detail.all))
byId('reviews').addEventListener('sf-test-list', () => void startTestList(current()))
byId('reviews').addEventListener('sf-explain', () => {
  const s = current()
  void startAside(s, '/api/explain', explainAsking, s?.info.review?.explain?.state === 'running', 'the explanation of the change', {})
})
byId('approval').addEventListener('sf-plan-review', e => {
  const s = current()
  void startAside(s, '/api/plan-review', planAsking, s?.info.review?.planReview?.state === 'running', 'the plan review', { hash: e.detail.hash })
})
byId('reviews').addEventListener('sf-walkthrough-check', e => void checkStep(current(), e.detail))
async function setExpect(agent: string, expect: Expect) {
  const { ok, message } = await request('/api/sign-in-expect', { agent, expect })
  if (!ok) toast({ id: `expect:${agent}`, title: "What you expect wasn't saved.", description: message, tone: 'bad' })
  await loadProjects(true)
}
byId('reviews').addEventListener('sf-push-request', () => void startPush(current()))
const pushPanel = () => byId<HTMLElementTagNameMap['sf-push-panel']>('push-panel')
const reasonRefused = (refuse: (message: string) => boolean) => (a: EngineAnswer) => a.field === 'reason' && !!a.message && refuse(a.message)
byId('push-panel').addEventListener('sf-push-answer', e => void answerPush(current(), e.detail, reasonRefused(m => pushPanel().refuse('reason', m))))
byId('session-facts').addEventListener('sf-commit-ask', () => once(current(), 'commit', () => whilePressed(() => ask('commit'))))
byId('forge-panel').addEventListener('sf-forge-answer', e => void answerForge(current(), e.detail))
byId('pull-follow').addEventListener('sf-session-deleted', e => forgetSession(e.detail.sid))
byId('push-panel').addEventListener('sf-send-findings', e => void sessionAsk(current(), '/api/send-findings', e.detail, "The findings weren't sent.", 'The blocking findings were sent to the session. The push stays held.'))
byId('push-panel').addEventListener('sf-handoff', e => void sessionAsk(current(), '/api/handoff', e.detail, "The push wasn't handed off.", 'The push was denied, and the session was asked for a handoff.'))
byId('push-panel').addEventListener('sf-allow-file', e => void sessionAsk(current(), '/api/allow-file', e.detail, "The file wasn't allowed.", 'You allowed that version of the file. A later change to it is flagged again.', reasonRefused(m => pushPanel().refuse(`flag:${e.detail.path}`, m))))
byId('push-panel').addEventListener('sf-remove-file', e => void sessionAsk(current(), '/api/flag-remove', { path: e.detail.path }, "The message wasn't sent.", e.detail.revert ? 'The session was asked to revert the change to the file.' : 'The session was asked to remove the file from the branch.'))
byId('push-panel').addEventListener('sf-allow-commit', e => void sessionAsk(current(), '/api/allow-commit', e.detail, "The commit wasn't allowed.", 'You allowed that field of that commit. Another commit with the same text is flagged again.', reasonRefused(m => pushPanel().refuse(`flag:${e.detail.commit}:${e.detail.field}`, m))))
byId('push-panel').addEventListener('sf-rewrite-commit', e => void sessionAsk(current(), '/api/commit-rewrite', e.detail, "The message wasn't sent.", 'The session was asked to rewrite the commit.'))
byId('changes').addEventListener('sf-line-comments', e => void send('', [], changesSession(), false, [], { part: { comments: e.detail.comments }, refused: e.detail.refused }).then(ok => e.detail.done(ok), () => e.detail.done(false)))
byId('changes').addEventListener('sf-compare-point', e => {
  const s = changesSession()
  if (!s) return
  s.compare = { from: e.detail.from, commit: e.detail.from === 'commit' ? e.detail.commit : '' }
  void loadChanges(s, true)
})
byId('changes').addEventListener('sf-viewed', e => void markViewed(changesSession(), e.detail))
byId('changes-open').addEventListener('click', () => {
  const s = current()
  if (s) openChanges(s)
})
byId('reviews').addEventListener('sf-override', e => void sessionAsk(current(), '/api/override', e.detail, "The verdict wasn't overridden.", 'You overrode the verdict for this commit. Press Push to push it.', reasonRefused(m => byId<HTMLElementTagNameMap['sf-reviews']>('reviews').refuse(`override-${e.detail.agent.replace(/[^A-Za-z0-9-]/g, '-')}`, m))))
byId('path-section').addEventListener('click', e => {
  const b =(e.target as HTMLElement).closest<HTMLButtonElement>('button.stage')
  if (!b || b.getAttribute('aria-disabled') === 'true') return
  const step = b.dataset.ask || ''
  return once(current(), step, () => whileBusy(b, () => ask(step)).finally(schedulePaint))
})
byId('work-type-card').addEventListener('sf-work-type', async e => {
  const s = current()
  if (!s) return e.detail.done('')
  const picked = e.detail.type
  const res = await request('/api/size', { sid: s.sid, size: picked })
  if (!res.ok) return e.detail.done(res.message)
  if (s.gate) s.gate = { ...s.gate, workType: picked, chosen: true, typeAsk: null }
  e.detail.done('')
  void loadGate(s, true)
  paint()
  byId('text').focus()
})
byId('size-row').replaceWith(form({ inline: true, cls: 'size-row', children: [field('Work type', byId('size'), { kind: 'inline', cls: 'field-row' })] }))
byId('size').addEventListener('change', async () => {
  const s = current()
  const size = byId<HTMLSelectElement>('size')
  const res = s ? await request('/api/size', { sid: s.sid, size: size.value }) : null
  if (!res || !res.ok) {
    toast({ title: 'The work type did not change.', description: 'Check that the session is still running.', tone: 'bad' })
    const typeNow = shownType(s?.gate)
    if (typeNow !== null) size.value = typeNow
    return
  }
  if (s) void loadGate(s, true)
})
byId('team-open').addEventListener('click', () => void openTeam())
byId('team-approve').addEventListener('click', () => void whileBusy(byId<HTMLButtonElement>('team-approve'), () => teamOp('approve')))
byId('team-forget').addEventListener('click', () => void whileBusy(byId<HTMLButtonElement>('team-forget'), () => teamOp('forget')))
byId('req-approval').addEventListener('sf-approve', e => void whilePressed(() => approve('requirements', e.detail.hash)))
byId('req-approval').addEventListener('sf-revise', e => revise('req-approval', 'requirements', e.detail.note))
byId('approval').addEventListener('sf-approve', e => void whilePressed(() => approve('plan', e.detail.hash)))
byId('cause-approval').addEventListener('sf-approve', e => void whilePressed(() => approve('plan', e.detail.hash)))
byId('cause-approval').addEventListener('sf-revise', e => revise('cause-approval', 'root-cause', e.detail.note))
byId('approval').addEventListener('sf-revise', e => revise('approval', 'plan', e.detail.note))
for (const id of ['req-approval', 'approval', 'cause-approval']) {
  const card = byId<HTMLElementTagNameMap['sf-approval']>(id)
  card.addEventListener('sf-read-document', () => {
    setSide(true)
    requestAnimationFrame(() => card.openDocument())
  })
}
function ask(step: string): Promise<boolean> {
  return send('', [], current(), false, [], { part: { ask: step } })
}

function revise(id: string, kind: 'requirements' | 'plan' | 'root-cause', note: string) {
  const s = current()
  if (!s) return
  const card = byId<HTMLElementTagNameMap['sf-approval']>(id)
  once(s, `revise-${kind}:${note}`, () => whilePressed(() => send('', [], s, false, [], { part: { revise: { kind, note } }, refused: (why, field) => card.refuse(why, field) }).then(ok => {
    if (ok) card.sent(note)
    return ok
  })))
}
byId('project-agents').addEventListener('sf-project-setting', async e => {
  const a = await request('/api/project', e.detail)
  if (!byId<HTMLElementTagNameMap['sf-project-agents']>('project-agents').answered(a)) return
  await loadProjects(true)
  paint()
})
byId('checkpoint-button').addEventListener('click', () => {
  if (byId('checkpoint-button').getAttribute('aria-disabled') !== 'true') once(current(), 'checkpoint', () => whileBusy(byId<HTMLButtonElement>('checkpoint-button'), () => ask('checkpoint')))
})
byId('stall-stop').addEventListener('click', () => {
  const s = current()
  if (s) void whileBusy(byId<HTMLButtonElement>('stall-stop'), () => request('/api/interrupt', { sid: s.sid }))
})
byId('stall-copy').addEventListener('click', () => {
  const command = byId('stall-copy').dataset.command
  if (command) void copy(command)
})
byId('stall-dismiss').addEventListener('click', () => {
  const s = current()
  if (!s) return
  stallDismissed.set(s.sid, s.info.stalledSince ?? 0)
  paint()
  const text = byId<HTMLTextAreaElement>('text')
  ;(text.disabled ? byId('composer') : text).focus()
})
setInterval(() => {
  const s = current()
  if (s && inTurn(s)) schedulePaint()
}, 30000)
byId('checkpoint-cancel').addEventListener('click', () => {
  const s = current()
  if (!s?.context) return
  markCheckpoint(s.sid, s.context.level)
  paint()
  const text = byId<HTMLTextAreaElement>('text')
  ;(text.disabled ? byId('composer') : text).focus()
})
byId('session-menu').addEventListener('toggle', e => {
  if ((e as ToggleEvent).newState !== 'open') return
  const menu = byId('session-menu')
  placeMenu(byId('session-more'), menu)
  menu.querySelector<HTMLButtonElement>('button:not([hidden], :disabled)')?.focus()
})
byId('session-menu').addEventListener('keydown', e => {
  if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return
  const items = [...byId('session-menu').querySelectorAll<HTMLButtonElement>('button:not([hidden], :disabled)')]
  if (!items.length) return
  e.preventDefault()
  const at = items.indexOf(document.activeElement as HTMLButtonElement)
  const down = e.key === 'ArrowDown'
  const next = e.key === 'Home' ? 0 : e.key === 'End' ? items.length - 1 : at < 0 ? (down ? 0 : items.length - 1) : (at + (down ? 1 : items.length - 1)) % items.length
  items[next]!.focus()
})
function modeText(s: Session): string {
  return s.info.mode ? `${shown(s.info.modeLabel || s.info.mode)} mode` : ''
}
function sessionAbout(s: Session): string {
  return [`Session ${visible(s.sid)}`, modeText(s)].filter(Boolean).join(' · ')
}
function usageText(s: Session): string {
  const parts: string[] = []
  if (s.total) parts.push(`${s.total.toLocaleString()} tokens`)
  const cost = money(s.cost)
  if (cost) parts.push(`≈ ${cost} (the agent's estimate)`)
  const si = s.info.signIn
  const text = parts.length ? `This session: ${parts.join(', ')}` : ''
  return si ? [text, si.method === 'not-signed-in' ? 'not signed in' : `signed in with ${visible(si.words)}`].filter(Boolean).join(' · ') : text
}
function paintBranchMenu(s: Session) {
  byId('menu-bring-main').hidden = !(state.connected && allowed(s, 'bringMain'))
  bringMainOff(offWhy(s, 'bringMainNow'))
  byId('menu-fork').hidden = !forkable(s)
  const item = byId<HTMLButtonElement>('menu-issues')
  const offered = state.connected ? s.gate?.path?.asks?.find(a => a.ask === item.dataset.ask) ?? null : null
  item.hidden = !offered
  if (!offered) return
  if (byId('menu-issues-text').textContent !== offered.label) byId('menu-issues-text').textContent = offered.label
  if (issuesTip.textContent !== offered.title) issuesTip.textContent = offered.title
  item.disabled = !!offWhy(s, 'steps')
}

byId('menu-issues').addEventListener('click', () => {
  const s = current()
  const step = byId('menu-issues').dataset.ask ?? ''
  byId('session-menu').hidePopover()
  byId('session-more').focus()
  once(s, step, () => ask(step).finally(schedulePaint))
})

byId('menu-bring-main').addEventListener('click', () => {
  if (byId('menu-bring-main').getAttribute('aria-disabled') === 'true') return
  const s = current()
  byId('session-menu').hidePopover()
  byId('session-more').focus()
  if (s) void bringMain(s)
})
byId('menu-fork').addEventListener('click', () => {
  const s = current()
  byId('session-menu').hidePopover()
  const p = s && projectFor(s)
  if (!s || !p) return
  go('projects')
  projects.fork(p.path, s.sid)
})
byId('changes').addEventListener('sf-fork-commit', e => {
  const s = changesSession()
  const p = s && forkable(s) && projectFor(s)
  if (!s || !p) return
  go('projects')
  projects.fork(p.path, s.sid, e.detail.sha)
})
byId('split').addEventListener('sf-open-session', e => {
  if (sessions.has(e.detail.sid)) go(`s/${e.detail.sid}`)
})
byId<HTMLElementTagNameMap['sf-split']>('split').start = (sid, card) => {
  const goal = sessions.get(sid)
  const name = starterNames.get(goal?.info.agent || 'claude') ?? 'The agent'
  return withConsent(name, 'the session', consent => request('/api/split', { op: 'start', sid, card, ...consent }))
}
byId('menu-settings').addEventListener('click', () => {
  byId('session-menu').hidePopover()
  byId('session-more').focus()
  openSettings()
})
byId('needs-open').addEventListener('click', () => openSettings((byId('needs-settings').dataset.section ?? '') as SettingsSection | ''))
byId('menu-access').addEventListener('click', () => {
  byId('session-menu').hidePopover()
  byId('session-more').focus()
  const s = current()
  if (s && state.connected) openAccess(request, s.sid, () => openDialog('egress'), () => openDialog('credentials'))
})
byId('menu-preview').addEventListener('click', () => {
  if (byId('menu-preview').getAttribute('aria-disabled') === 'true') return
  byId('session-menu').hidePopover()
  byId('session-more').focus()
  const s = current()
  if (s && state.connected) openPreview(request, s.sid)
})
byId('access-marker-open').addEventListener('click', () => {
  const s = current()
  if (s && state.connected) openAccess(request, s.sid, () => openDialog('egress'), () => openDialog('credentials'))
})
byId('menu-terminal').addEventListener('click', async () => {
  byId('session-menu').hidePopover()
  byId('session-more').focus()
  const s = current()
  const commands = s && allowed(s, 'copy') ? s.info.commands : undefined
  if (!s || !commands) return
  const woke = allowed(s, 'wake')
  if (woke && !(await wakeSession(s, true))) return
  openTerminal(commands, woke || s.info.control?.action === 'read-only' ? () => readOnly(s.sid) : undefined)
})
async function readOnly(sid: string): Promise<string> {
  if (sessions.get(sid)?.info.control?.action === 'control') return ''
  const res = await request('/api/control', { sid, on: false, confirm: true })
  return res.ok ? '' : res.message
}
byId('menu-manage').addEventListener('click', () => {
  const s = current()
  byId('session-menu').hidePopover()
  if (s) askToManage(s)
})
sessionWork.addEventListener('sf-attention', paintNeeds)
keepPanel.addEventListener('sf-attention', paintNeeds)
watchLimits({ paint: paintNeeds })

async function copy(command: string) {
  const ok = await copyText(command)
  toast(ok ? { id: 'copy', title: `Copied ${command}`, description: 'Run it in a terminal on this computer.', tone: 'ok' } : { id: 'copy', title: 'The browser did not allow copying.', description: `Type ${command} in a terminal on this computer.`, tone: 'bad' })
}
byId('ask-confirm').addEventListener('click', async () => {
  const s = current()
  const go = byId<HTMLButtonElement>('ask-confirm')
  if (!s || go.getAttribute('aria-busy') === 'true') return
  const asked = footAsk.get(s.sid)
  const offer = !asked && !s.info.running ? removals.get(s.sid)?.offer : null
  if (!asked && !offer) return
  await stopOrDelete(s, asked ?? 'remove', offer ? { flag: offer.flag, value: offer.value } : {}, true)
  footAsk.delete(s.sid)
  paint()
  if (document.activeElement === go || document.activeElement === document.body) {
    if (!go.closest('[hidden]') && !byId('foot-ask').hidden) go.focus()
    else if (!byId('session-more').hidden) byId('session-more').focus()
  }
})
byId('ask-cancel').addEventListener('click', () => {
  const s = current()
  if (!s) return
  if (!footAsk.delete(s.sid)) removals.delete(s.sid)
  paint()
  byId('session-more').focus()
})
byId('control-cancel').addEventListener('click', () => {
  const s = current()
  if (!s) return
  armed.delete(`${s.sid}:control`)
  paint()
  byId('control-button').focus()
})
byId('control-button').addEventListener('click', async () => {
  const s = current()
  if (!s || controlBusy.has(s.sid)) return
  if (byId('control-button').dataset.action === 'release') {
    const res = await controlBusyWhile(s, () => request('/api/release', { sid: s.sid }))
    toast(res.ok ? { title: 'Ended both connections.', description: 'The real session reconnects by itself within a few seconds. If the other one comes back too, stop the program that runs it.', tone: 'info', timeout: 10000 } : { title: 'The connections could not be ended.', description: res.message, tone: 'bad' })
    return
  }
  if (byId('control-button').dataset.action === 'wake') return void controlBusyWhile(s, () => wakeSession(s))
  if (s.info.controlled) {
    await controlBusyWhile(s, () => request('/api/control', { sid: s.sid, on: false, confirm: true }))
    return
  }
  if (!confirmed(`${s.sid}:control`)) return
  const res = await controlBusyWhile(s, () => request('/api/control', { sid: s.sid, on: true, confirm: true }))
  if (!res.ok) toast({ title: 'The page could not take control of this session.', description: res.message, tone: 'bad' })
})
byId('use-tab').addEventListener('click', async () => {
  showGone('Signing in…', '', false, true)
  await trade()
  void connect(true)
})
function followView(e: MouseEvent) {
  const link = (e.target as Element).closest<HTMLElement>('a[data-view]')
  if (!link || (e.type === 'auxclick' && e.button !== 1)) return
  e.preventDefault()
  go(link.dataset.view!)
  if (link.dataset.reveal) projects.reveal(link.dataset.reveal)
}
document.addEventListener('click', followView)
document.addEventListener('auxclick', followView)
byId('tabs').addEventListener('sf-open', e => go(e.detail.id))
document.body.addEventListener('sf-file', e => {
  const s = changesSession()
  if (s) openFile(s.sid, e.detail.path, typeof e.detail.commit === 'string' && COMMIT.test(e.detail.commit) ? e.detail.commit : '', typeof e.detail.line === 'number' && Number.isInteger(e.detail.line) && e.detail.line > 0 ? e.detail.line : 0)
})
byId('file').addEventListener('sf-reload', () => reloadFile())
const RECHECK_MS = 30000
const known = new Map<string, Map<string, number | true>>()
const scanning = new Map<string, ReturnType<typeof setTimeout>>()
const PATHLIKE = /^(?!\w+:\/\/)(?:\.\/)?[^\s`'"<>|*?]*(?:\/[^\s`'"<>|*?]*|\.[A-Za-z0-9]{1,10})$/

function fileRef(text: string): string {
  const path = text.trim().replace(/:\d+(?::\d+)?$/, '').replace(/^\.\//, '')
  return path.length <= 300 && path !== '/' && PATHLIKE.test(path) && !/^\.+$/.test(path) ? path : ''
}

function markFiles(view: HTMLElement, sid: string) {
  const seen = known.get(sid) ?? new Map<string, number | true>()
  known.set(sid, seen)
  const ask = new Set<string>()
  const now = Date.now()
  for (const code of view.querySelectorAll<HTMLElement>('.reply sf-markdown :not(pre) > code')) {
    if (code.closest('a')) continue
    const path = fileRef(code.textContent || '')
    if (!path) continue
    const hit = seen.get(path)
    if (hit === undefined || (hit !== true && now - hit > RECHECK_MS)) ask.add(path)
    else if (hit === true && !code.classList.contains('file-ref')) {
      code.classList.add('file-ref')
      code.dataset.file = path
      code.tabIndex = 0
      code.setAttribute('role', 'link')
      code.title = `Open ${path} read-only`
    }
  }
  for (const span of view.querySelectorAll<HTMLElement>('.tool .call span.tool-path[data-path]')) {
    const path = span.dataset.path || ''
    if (path.length > 1000) continue
    const hit = seen.get(path)
    if (hit === true) span.replaceWith(fileLink(path))
    else if (hit === undefined || now - hit > RECHECK_MS) ask.add(path)
  }
  const paths = [...ask].slice(0, 20)
  if (!paths.length) return
  for (const p of paths) seen.set(p, now)
  void request('/api/file-check', { sid, paths }).then(({ ok, body }) => {
    if (!ok || !Array.isArray(body.found)) {
      for (const p of paths) seen.delete(p)
      return
    }
    for (const p of body.found) if (typeof p === 'string') seen.set(p, true)
    markFiles(view, sid)
  })
}

function markFilesSoon(e: Event) {
  const view = (e.target as Element).closest<HTMLElement>('#conversations > *')
  const s = [...sessions.values()].find(x => x.view === view)
  if (!view || !s) return
  clearTimeout(scanning.get(s.sid))
  scanning.set(s.sid, setTimeout(() => markFiles(view, s.sid), 600))
}
byId('subagents').addEventListener('sf-subagent-open', e => {
  current()?.view.openGroup(e.detail.id)
})
byId('conversations').addEventListener('sf-markdown-painted', markFilesSoon)
byId('conversations').addEventListener('sf-tool-path', markFilesSoon)
byId('conversations').addEventListener('sf-diff-file', e => {
  const view = (e.target as Element).closest<HTMLElement>('#conversations > *')
  const s = [...sessions.values()].find(x => x.view === view)
  if (s) openChanges(s, e.detail.path)
})
const openRef = (e: Event) => {
  const code = (e.target as Element).closest<HTMLElement>('code.file-ref')
  if (!code?.dataset.file) return
  e.preventDefault()
  emit(code, 'sf-file', { path: code.dataset.file })
}
byId('conversations').addEventListener('click', openRef)
byId('conversations').addEventListener('keydown', e => {
  if (e.key === 'Enter') openRef(e)
})
byId('session-docs').addEventListener('click', () => {
  const s = current()
  openDocs(byId('session-docs').dataset.doc!, s ? { view: current.key, label: 'session' } : null)
})
document.addEventListener('click', e => {
  const link = (e.target as Element).closest<HTMLElement>('dialog button[data-doc]')
  if (link) openDocs(link.dataset.doc!)
})
for (const id of ['projects', 'projects-side']) byId(id).addEventListener('click', e => {
  const link = (e.target as Element).closest<HTMLElement>('button[data-doc]')
  if (link) openDocs(link.dataset.doc!, { view: 'projects', label: 'Projects' })
})
byId('project-page').addEventListener('click', e => {
  const link = (e.target as Element).closest<HTMLElement>('button[data-doc]')
  const name = byId<HTMLElementTagNameMap['sf-project-page']>('project-page').name
  if (link && name) openDocs(link.dataset.doc!, { view: `p:${name}`, label: `${visible(name)} settings` })
})
byId('welcome').addEventListener('click', e => {
  const target = e.target as Element
  const walk = target.closest<HTMLElement>('[data-doc]')
  if (walk) return openDocs(walk.dataset.doc!, { view: 'overview', label: 'Welcome' })
  const start = target.closest<HTMLElement>('[data-start]')?.dataset.start
  if (start === 'docs') openDocs('')
  if (start === 'egress') openEgress(request)
  if (start === 'credentials') openDialog('credentials')
  if (start === 'workspace') openWorkspace(request, labelOfSid, forgetSession)
  if (start === 'exceptions') openExceptions(request, labelOfSid)
  if (start === 'backup') openBackup(request, sendState)
  if (start === 'diagnostics') openDiagnostics(request)
  if (start === 'session') go('projects')
})
byId('identity-open').addEventListener('click', () => {
  byId('prefs').hidePopover()
  openIdentity()
})
const projects = byId<HTMLElementTagNameMap['sf-projects']>('projects')
async function changeRepo(detail: { op: 'add'; url: string } | { op: 'remove'; name: string }) {
  try {
    await changeRepoNow(detail)
  } finally {
    projects.settle('repo')
  }
}
async function changeRepoNow(detail: { op: 'add'; url: string } | { op: 'remove'; name: string }) {
  const a = detail.op === 'add' ? await request('/api/add-repo', { url: detail.url }) : await request('/api/remove-repo', { name: detail.name })
  if (!a.ok && detail.op === 'remove') {
    projects.say('', '')
    return void toast({ id: `repo-remove:${detail.name}`, title: `${visible(detail.name)} wasn't removed`, description: a.message, tone: 'bad', timeout: 0 })
  }
  if (!a.ok) return a.field === 'url' ? projects.addFailed(a.message) : projects.say('', a.message, true)
  if (detail.op === 'add') projects.added()
  else toast({ id: `repo-remove:${detail.name}`, title: `${visible(detail.name)} removed.`, tone: 'ok' })
  projects.say('', '')
  await loadProjects(true)
}
async function changeToken(detail: { op: 'save'; host: string; token: string } | { op: 'remove'; host: string }) {
  try {
    await changeTokenNow(detail)
  } finally {
    projects.settle('token')
  }
}
async function changeTokenNow(detail: { op: 'save'; host: string; token: string } | { op: 'remove'; host: string }) {
  const { ok, body, field, message } = detail.op === 'save' ? await request('/api/save-token', { host: detail.host, token: detail.token }) : await request('/api/remove-token', { host: detail.host })
  const where = visible(detail.host.replace(/^https:\/\//, ''))
  if (!ok && detail.op === 'save' && message && projects.tokenFailed(message, field)) return
  if (!ok) {
    return void toast({ id: `token:${detail.host}`, title: detail.op === 'save' ? `The token for ${where} wasn't saved` : `The token for ${where} wasn't removed`, description: message, tone: 'bad', timeout: 0 })
  }
  const saved = isRecord(body.host) && typeof body.host.host === 'string' ? body.host.host : detail.host
  if (typeof body.warning === 'string' && body.warning) toast({ id: `token:${saved}`, title: `Token saved for ${visible(saved)}, with a warning`, description: visible(body.warning), tone: 'warn', timeout: 0 })
  else toast({ id: `token:${detail.host}`, title: detail.op === 'save' ? 'Token saved.' : 'Token removed.', description: `For ${where}.`, tone: 'ok' })
  projects.tokenDone()
  await loadProjects(true)
}
projects.addEventListener('sf-repo', e => void changeRepo(e.detail))
projects.addEventListener('sf-project-page', e => go(`p:${e.detail.name}`))
projects.addEventListener('sf-expect', e => void setExpect(e.detail.agent, e.detail.expect))
projects.addEventListener('sf-token', e => void changeToken(e.detail))
projects.addEventListener('sf-session-action', async e => {
  const s = sessions.get(e.detail.sid)
  if (!s) {
    toast({ id: `manage:${e.detail.sid}`, title: e.detail.action === 'stop' ? "The session wasn't stopped" : "The session wasn't deleted", description: 'This page lost track of it. Reload the page and try again.', tone: 'bad', timeout: 0 })
    return
  }
  projects.acting(s.sid, true)
  await stopOrDelete(s, e.detail.action)
  projects.acting(s.sid, false)
})
projects.addEventListener('sf-dispatch', async e => {
  const detail = e.detail
  const { path } = detail
  projects.starting(path)
  const name = starterNames.get(detail.agent) ?? 'The agent'
  const a = await withConsent(name, 'the session', consent => request('/api/dispatch', { ...detail, ...consent }), true)
  const { ok, body } = a
  if (!ok) {
    projects.failed()
    if (projects.startRefused(path, a)) return
    const trust = a.error === 'not trusted'
    toast({ id: `start:${path}`, title: trust ? `Claude Code doesn't trust ${baseName(path)} yet` : `No session started in ${baseName(path)}`, description: a.message, tone: trust ? 'warn' : 'bad', timeout: 0, action: identityAction(a) })
    return void loadProjects(true)
  }
  byId<HTMLElementTagNameMap['sf-toasts']>('toasts').close(`start:${path}`)
  projects.started(path, typeof body.id === 'string' ? body.id : '')
})
byId('tabs').addEventListener('sf-close', e => closeTab(e.detail.id))
byId('tabs').addEventListener('sf-move', e => moveTab(e.detail.id, e.detail.index))
byId('overview').addEventListener('sf-counts', e => {
  const { waiting, working, stopped } = e.detail
  const box = byId('counts')
  box.replaceChildren()
  const item = (n: number, cls: string, words: string) => {
    if (!n) return
    const span = el('span', 'status-count')
    const dot = el('span', `dot ${cls}`)
    dot.setAttribute('aria-hidden', 'true')
    span.append(dot, `${n} ${words}`)
    box.append(span)
  }
  item(waiting, 'need', waiting === 1 ? 'needs you' : 'need you')
  item(working, 'busy', 'working')
  item(stopped, 'stopped', 'stopped before finishing')
})

startLayout({ jumpLatest: () => composer.jump('latest') })

const { send, manage, answerForge, sessionAsk, startPush, answerPush, startReview, startTestList, startAside, checkStep, approve, wakeSession, withConsent, bringMain } = startSessionActions({ loadGate, starterNames: () => starterNames, identityAction, signInAction, copy, forgetSession })

const composer = startComposer({ send })
const { go, closeTab, pruneTabs, openChanges, openFile, loadDocs, openDocs } = startNavigation({ composer })
const { connect, applySession } = startStream({ onEvent, markCheckpoint })
startTopBar()

byId('stop').addEventListener('click', () => {
  const s = current()
  if (byId('stop').getAttribute('aria-disabled') === 'true') return
  if (s) void whileBusy(byId<HTMLButtonElement>('stop'), () => request('/api/interrupt', { sid: s.sid }))
})
byId('rules').addEventListener('sf-rules-open', e => {
  const s = current()
  if (e.detail.to === 'egress') return openEgress(request)
  if (e.detail.to === 'away') return openAway(true)
  if (e.detail.to === 'exceptions') return openExceptions(request, labelOfSid)
  if (e.detail.to === 'team') {
    if (!s) return
    const focusTeam = () => {
      byId('team-row').hidden = false
      byId('team-open').focus()
    }
    if (teamShown && teamFor === s.sid) return focusTeam()
    void teamOp('read').then(focusTeam)
  }
})

const { openDialog } = startPalette({ reviewsOf, projectList: () => projectList, projects, labelOfSid, forgetSession, openIdentity, openSignIn, navigation: { go, openChanges, openDocs }, actions: { wakeSession, startReview, startPush, send } })
for (const host of [byId('docs'), byId('reviews'), byId('project-page')]) host.addEventListener('click', e => {
  const name = (e.target as Element).closest<HTMLElement>('button[data-dialog]')?.dataset.dialog
  if (name && isDialog(name)) openDialog(name)
})
byId('prefs').addEventListener('click', e => {
  const name = (e.target as Element).closest<HTMLElement>('button[data-dialog]')?.dataset.dialog
  if (!name || !isDialog(name)) return
  byId('prefs').hidePopover()
  openDialog(name)
})
restoreTabs()
byId<HTMLElementTagNameMap['sf-recap']>('recap').post = request
onNotifyOpen(sid => {
  if (sessions.has(sid)) go(`s/${sid}`)
})
paint()
whileOpen({ root: byId('home'), everyMs: CHEAP_EVERY_MS, open: () => state.connected && byId('home').checkVisibility(), read: () => request('/api/projects'), show: a => { if (a.ok) byId('helper-notice').hidden = a.body.helper !== 'unreachable' } })
initPrefs(body => request('/api/prefs', body))
initUpdates(request)
addEventListener('pagehide', () => {
  saveTabs()
  saveCheckpoints()
})
void exchange().then(() => connect())
