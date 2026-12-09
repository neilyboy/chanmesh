import { useMemo, useState } from 'react'
import { recentEmojiEntries, readRecentEmoji, rememberEmoji, searchEmoji, suggestEmoji } from './emoji-search'

const storageKey = 'chanmesh:recent-emoji'
const pageSize = 96

export default function EmojiPicker({id,name,onPick,onClose}:{id:string;name:string;onPick:(emoji:string)=>void;onClose:()=>void}) {
  const [query,setQuery] = useState('')
  const [limit,setLimit] = useState(pageSize)
  const [recents,setRecents] = useState(()=>{
    try {
      return readRecentEmoji(localStorage.getItem(storageKey))
    } catch {
      return []
    }
  })
  const matches = useMemo(()=>searchEmoji(query),[query])
  const suggested = useMemo(()=>suggestEmoji(name),[name])
  const recent = useMemo(()=>recentEmojiEntries(recents),[recents])
  function pick(emoji:string) {
    const next = rememberEmoji(emoji,recents)
    setRecents(next)
    try {
      localStorage.setItem(storageKey,JSON.stringify(next))
    } catch {
      // Category editing also works when browser storage is disabled.
    }
    onPick(emoji)
  }
  const grid = (items:typeof matches) => <div className="emoji-grid">
    {items.map(item=><button type="button" className="ghost" key={item.unicode} title={item.label} aria-label={item.label} onClick={()=>pick(item.unicode)}>{item.unicode}</button>)}
  </div>
  return <section id={id} className="emoji-picker" aria-label="Emoji picker" onKeyDown={e=>{
    if(e.key==='Escape'){e.stopPropagation();onClose()}
  }}>
    <input autoFocus type="search" aria-label="Search emoji" placeholder="Search emoji: soccer, hockey, movie…" value={query} onChange={e=>{
      setQuery(e.target.value);setLimit(pageSize)
    }} onKeyDown={e=>{if(e.key==='Enter')e.preventDefault()}}/>
    {!query.trim()&&suggested.length>0&&<><h4>Suggested for this category</h4>{grid(suggested)}</>}
    {!query.trim()&&recent.length>0&&<><h4>Recently used</h4>{grid(recent)}</>}
    <h4 aria-live="polite">{query.trim()?`${matches.length} matching emoji`:'All emoji'}</h4>
    {grid(matches.slice(0,limit))}
    {matches.length>limit&&<button type="button" className="ghost" onClick={()=>setLimit(limit+pageSize)}>Show more emoji</button>}
  </section>
}
