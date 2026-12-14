import '../styles/editor.css'
import { api, errText } from './api'
import { $, h, icon } from './dom'
import { createPollDialog, stardustRequestDialog, upgradeEmbeds } from './nsapp'

interface Sticker {
  code: string
  src: string
  video?: boolean
}
interface StickerGroup {
  name: string
  label: string
  items: Sticker[]
}

let stickerCache: Promise<StickerGroup[]> | null = null
const stickers = (): Promise<StickerGroup[]> => (stickerCache ??= api('/api/next/stickers').then((r) => r.groups as StickerGroup[]))

const DRAFT_PREFIX = 'ns-draft:'
const isMac = /Mac|iPhone|iPad/.test(navigator.platform)

/**
 * A markdown textarea with toolbar, preview, sticker picker, @mention
 * completion and a localStorage draft. Mounts into a [data-editor] element.
 */
export class Editor {
  readonly root: HTMLElement
  readonly input: HTMLTextAreaElement
  private preview: HTMLElement
  private pop: HTMLElement
  private mentions: HTMLUListElement
  private tabs: HTMLButtonElement[]
  private draftKey: string
  private saveTimer = 0
  private mentionTimer = 0
  private mentionStart = -1
  private mentionSel = 0

  constructor(host: HTMLElement, opts: { value?: string; draft?: string; placeholder?: string; rows?: number } = {}) {
    this.draftKey = opts.draft ? DRAFT_PREFIX + opts.draft : ''
    const kbd = isMac ? '⌘' : 'Ctrl'
    const tool = (name: string, title: string, act: string) =>
      h('button', { type: 'button', class: 'editor-tool', title, 'aria-label': title, 'data-tool': act }, icon(name))
    this.tabs = [
      h('button', { type: 'button', role: 'tab', 'aria-selected': 'true', 'data-tab': 'write' }, '编辑'),
      h('button', { type: 'button', role: 'tab', 'aria-selected': 'false', 'data-tab': 'preview' }, '预览'),
    ]
    this.input = h('textarea', {
      class: 'editor-input',
      rows: String(opts.rows ?? 6),
      placeholder: opts.placeholder ?? host.dataset.placeholder ?? '',
      'aria-label': '内容',
      spellcheck: 'false',
    })
    this.preview = h('div', { class: 'editor-preview prose', hidden: true, 'aria-live': 'polite' })
    this.pop = h('div', { class: 'editor-pop', hidden: true, role: 'dialog', 'aria-label': '表情' })
    this.mentions = h('ul', { class: 'mention-list', role: 'listbox', hidden: true })
    this.root = h(
      'div',
      { class: 'editor' },
      h(
        'div',
        { class: 'editor-bar' },
        h('div', { class: 'editor-tabs', role: 'tablist' }, ...this.tabs),
        h(
          'div',
          { class: 'editor-tools', role: 'toolbar', 'aria-label': '格式' },
          tool('bold', `粗体 (${kbd}+B)`, 'bold'),
          tool('italic', `斜体 (${kbd}+I)`, 'italic'),
          tool('code', '代码', 'code'),
          tool('quote', '引用', 'quote'),
          tool('list', '列表', 'list'),
          tool('link', '链接', 'link'),
          tool('image', '图片', 'image'),
          tool('smile', '表情', 'sticker'),
          tool('poll', '投票', 'poll'),
          tool('star', '星辰收款', 'stardust'),
        ),
      ),
      this.input,
      this.preview,
      this.pop,
      this.mentions,
      h('div', { class: 'editor-hint' }, `支持 Markdown · ${kbd}+Enter 发送`),
    )
    host.replaceChildren(this.root)

    const draft = this.draftKey ? localStorage.getItem(this.draftKey) : null
    this.input.value = opts.value ?? draft ?? ''
    this.autosize()

    this.root.addEventListener('click', (e) => this.onClick(e))
    this.input.addEventListener('input', () => {
      this.autosize()
      this.saveDraft()
      this.queueMention()
    })
    this.input.addEventListener('keydown', (e) => this.onKey(e))
    this.input.addEventListener('blur', () => setTimeout(() => this.closeMentions(), 150))
    this.mentions.addEventListener('mousedown', (e) => e.preventDefault())
    document.addEventListener('click', (e) => {
      if (!this.pop.hidden && !this.root.contains(e.target as Node)) this.pop.hidden = true
    })
  }

  get value(): string {
    return this.input.value
  }

  set value(v: string) {
    this.input.value = v
    this.autosize()
    this.saveDraft()
  }

  focus(): void {
    this.showTab('write')
    this.input.focus()
  }

  clearDraft(): void {
    if (this.draftKey) localStorage.removeItem(this.draftKey)
  }

  /** Inserts text at the caret (or replaces the selection). */
  insert(text: string, selectFrom?: number, selectTo?: number): void {
    const { selectionStart: s, selectionEnd: e } = this.input
    this.input.focus()
    this.input.setRangeText(text, s, e, 'end')
    if (selectFrom !== undefined) this.input.setSelectionRange(s + selectFrom, s + (selectTo ?? selectFrom))
    this.input.dispatchEvent(new Event('input'))
  }

  /** Appends a block on its own paragraph at the end. */
  appendBlock(text: string): void {
    const v = this.input.value.replace(/\s+$/, '')
    this.input.value = (v ? v + '\n\n' : '') + text
    this.input.setSelectionRange(this.input.value.length, this.input.value.length)
    this.input.dispatchEvent(new Event('input'))
    this.focus()
  }

  private autosize(): void {
    this.input.style.height = 'auto'
    this.input.style.height = Math.min(this.input.scrollHeight + 2, window.innerHeight * 0.7) + 'px'
  }

  private saveDraft(): void {
    if (!this.draftKey) return
    clearTimeout(this.saveTimer)
    this.saveTimer = window.setTimeout(() => {
      if (this.input.value.trim()) localStorage.setItem(this.draftKey, this.input.value)
      else localStorage.removeItem(this.draftKey)
    }, 400)
  }

  private wrap(before: string, after: string, placeholder: string): void {
    const { selectionStart: s, selectionEnd: e, value } = this.input
    const sel = value.slice(s, e) || placeholder
    this.insert(before + sel + after, before.length, before.length + sel.length)
  }

  private prefixLines(prefix: string): void {
    const { selectionStart: s, selectionEnd: e, value } = this.input
    const ls = value.lastIndexOf('\n', s - 1) + 1
    this.input.setSelectionRange(ls, e)
    const block = value.slice(ls, e) || ''
    this.insert(block.split('\n').map((l) => prefix + l).join('\n'))
  }

  private onClick(e: Event): void {
    const t = e.target as HTMLElement
    const tab = t.closest<HTMLButtonElement>('[data-tab]')
    if (tab) return void this.showTab(tab.dataset.tab as 'write' | 'preview')
    const tool = t.closest<HTMLButtonElement>('[data-tool]')
    if (tool) return void this.runTool(tool.dataset.tool!)
    const st = t.closest<HTMLButtonElement>('[data-sticker]')
    if (st) {
      this.pop.hidden = true
      this.insert(`:${st.dataset.sticker}:`)
      return
    }
    const grp = t.closest<HTMLButtonElement>('[data-group]')
    if (grp) this.showGroup(grp.dataset.group!)
    const m = t.closest<HTMLElement>('[data-mention]')
    if (m) this.pickMention(m.dataset.mention!)
  }

  private runTool(name: string): void {
    if (this.input.hidden) this.showTab('write')
    switch (name) {
      case 'bold':
        return this.wrap('**', '**', '粗体')
      case 'italic':
        return this.wrap('*', '*', '斜体')
      case 'code': {
        const { selectionStart: s, selectionEnd: e, value } = this.input
        return value.slice(s, e).includes('\n') ? this.wrap('```\n', '\n```', '') : this.wrap('`', '`', 'code')
      }
      case 'quote':
        return this.prefixLines('> ')
      case 'list':
        return this.prefixLines('- ')
      case 'link':
        return this.wrap('[', '](https://)', '链接文字')
      case 'image':
        return this.wrap('![', '](https://)', '图片说明')
      case 'sticker':
        return void this.toggleStickers()
      case 'poll':
        return createPollDialog((t) => this.insert(t))
      case 'stardust':
        return stardustRequestDialog((t) => this.insert(t))
    }
  }

  private async toggleStickers(): Promise<void> {
    if (!this.pop.hidden) {
      this.pop.hidden = true
      return
    }
    this.pop.hidden = false
    if (this.pop.childElementCount) return
    this.pop.textContent = '加载中…'
    try {
      const groups = await stickers()
      if (!groups.length) {
        this.pop.textContent = '没有可用的表情'
        return
      }
      const tabs = h('div', { class: 'sticker-tabs', role: 'tablist' })
      const panes = h('div', { class: 'sticker-panes' })
      for (const g of groups) {
        tabs.append(h('button', { type: 'button', role: 'tab', 'data-group': g.name }, g.label))
        const grid = h('div', { class: 'sticker-grid', 'data-pane': g.name, hidden: true })
        for (const s of g.items) {
          const media = s.video
            ? h('video', { src: s.src, muted: true, loop: true, playsinline: true, preload: 'metadata', 'aria-hidden': 'true' })
            : h('img', { src: s.src, alt: '', loading: 'lazy', width: '40', height: '40' })
          const b = h('button', { type: 'button', title: s.code, 'aria-label': s.code, 'data-sticker': s.code }, media)
          if (s.video) {
            b.addEventListener('mouseenter', () => (media as HTMLVideoElement).play().catch(() => {}))
            b.addEventListener('mouseleave', () => (media as HTMLVideoElement).pause())
          }
          grid.append(b)
        }
        panes.append(grid)
      }
      this.pop.replaceChildren(tabs, panes)
      this.showGroup(groups[0].name)
    } catch (e) {
      stickerCache = null
      this.pop.textContent = errText(e)
    }
  }

  private showGroup(name: string): void {
    this.pop.querySelectorAll<HTMLElement>('[data-group]').forEach((b) => b.setAttribute('aria-selected', String(b.dataset.group === name)))
    this.pop.querySelectorAll<HTMLElement>('[data-pane]').forEach((p) => (p.hidden = p.dataset.pane !== name))
  }

  private async showTab(tab: 'write' | 'preview'): Promise<void> {
    this.tabs.forEach((b) => b.setAttribute('aria-selected', String(b.dataset.tab === tab)))
    const write = tab === 'write'
    this.input.hidden = !write
    this.preview.hidden = write
    this.root.classList.toggle('is-preview', !write)
    if (write) return
    this.pop.hidden = true
    this.preview.style.minHeight = this.input.offsetHeight ? this.input.offsetHeight + 'px' : ''
    if (!this.input.value.trim()) {
      this.preview.innerHTML = '<p class="muted">没有内容可预览</p>'
      return
    }
    this.preview.innerHTML = '<p class="muted">正在生成预览…</p>'
    try {
      const r = await api('/api/next/preview', { content: this.input.value })
      this.preview.innerHTML = r.html // sanitized server-side by the same renderer as posts
      upgradeEmbeds(this.preview)
    } catch (e) {
      this.preview.replaceChildren(h('p', { class: 'muted' }, errText(e)))
    }
  }

  private onKey(e: KeyboardEvent): void {
    if (!this.mentions.hidden) {
      const items = Array.from(this.mentions.children) as HTMLElement[]
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault()
        this.mentionSel = (this.mentionSel + (e.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length
        items.forEach((li, i) => li.setAttribute('aria-selected', String(i === this.mentionSel)))
        return
      }
      if ((e.key === 'Enter' || e.key === 'Tab') && items[this.mentionSel]) {
        e.preventDefault()
        this.pickMention(items[this.mentionSel].dataset.mention!)
        return
      }
      if (e.key === 'Escape') {
        e.preventDefault()
        this.closeMentions()
        return
      }
    }
    const mod = e.ctrlKey || e.metaKey
    if (mod && e.key === 'Enter') {
      e.preventDefault()
      this.input.form?.requestSubmit()
    } else if (mod && (e.key === 'b' || e.key === 'i')) {
      e.preventDefault()
      this.runTool(e.key === 'b' ? 'bold' : 'italic')
    }
  }

  private queueMention(): void {
    clearTimeout(this.mentionTimer)
    const upto = this.input.value.slice(0, this.input.selectionStart)
    const m = /(?:^|[\s(（，。：])@([\p{L}\p{N}_-]{1,15})$/u.exec(upto)
    if (!m) return this.closeMentions()
    this.mentionStart = upto.length - m[1].length
    const q = m[1]
    this.mentionTimer = window.setTimeout(async () => {
      try {
        const r = await api(`/api/account/find/${encodeURIComponent(q)}`)
        const list = (r.memberList as { member_id: number; member_name: string }[]).slice(0, 8)
        if (!list.length) return this.closeMentions()
        this.mentionSel = 0
        this.mentions.replaceChildren(
          ...list.map((u, i) =>
            h(
              'li',
              { role: 'option', 'aria-selected': String(i === 0), 'data-mention': u.member_name },
              h('img', { class: 'avatar', src: `/avatar/${u.member_id}.png`, alt: '', width: '20', height: '20' }),
              u.member_name,
            ),
          ),
        )
        this.mentions.hidden = false
      } catch {
        this.closeMentions()
      }
    }, 250)
  }

  private pickMention(name: string): void {
    const s = this.mentionStart
    const e = this.input.selectionStart
    if (s < 0) return
    this.input.setSelectionRange(s, e)
    this.insert(name + ' ')
    this.closeMentions()
  }

  private closeMentions(): void {
    this.mentions.hidden = true
    this.mentionStart = -1
  }
}

/** Mounts an Editor into the first [data-editor] inside root. */
export function mountEditor(root: ParentNode): Editor | null {
  const host = $('[data-editor]', root)
  if (!host) return null
  const src = host.dataset.valueFrom ? (document.getElementById(host.dataset.valueFrom) as HTMLTextAreaElement | null) : null
  return new Editor(host, { draft: host.dataset.draft, value: src?.value, rows: host.closest('[data-compose=discussion]') ? 14 : 5 })
}
