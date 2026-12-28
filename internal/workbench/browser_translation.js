// Keep references to the selected text nodes so links and event handlers
// survive both translation and restoring the original.
(key, url) => {
  const selection = window.getSelection()
  if (location.href !== new URL(url).href || !selection || selection.isCollapsed ||
      selection.rangeCount !== 1 || document.activeElement?.matches('input, textarea')) return ''
  const range = selection.getRangeAt(0)
  const text = selection.toString().trim().slice(0, 16002)
  if (!text || text.length > 16000) return text
  const chunks = []
  const root = range.commonAncestorContainer
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  for (let n = root.nodeType === Node.TEXT_NODE ? root : walker.nextNode(); n; n = walker.nextNode()) {
    if (!range.intersectsNode(n)) {
      if (chunks.length) break
      continue
    }
    const parent = n.parentElement
    if (!parent || parent.isContentEditable || parent.closest('input, textarea, select, [role="textbox"]')) return ''
    if (parent.closest('script, style, noscript')) continue
    if (!parent.getClientRects().length || getComputedStyle(parent).visibility !== 'visible') continue
    const start = n === range.startContainer ? range.startOffset : 0
    const end = n === range.endContainer ? range.endOffset : n.length
    if (end > start && n.data.slice(start, end).trim()) chunks.push({ n, start, end, original: n.data })
  }
  if (!chunks.length) return ''
  const href = location.href
  window[key] = {
    apply(value) {
      if (location.href !== href || chunks.some(c => !c.n.isConnected ||
          c.n.data !== c.original || c.n.parentElement?.isContentEditable)) return false
      for (const [i, c] of chunks.entries()) {
        c.translated = c.original.slice(0, c.start) + (i === 0 ? value : '') + c.original.slice(c.end)
        c.n.data = c.translated
      }
      return true
    },
    clear() {
      for (const c of chunks) {
        if (c.n.isConnected && c.n.data === c.translated) c.n.data = c.original
      }
      delete window[key]
    }
  }
  return text
}
