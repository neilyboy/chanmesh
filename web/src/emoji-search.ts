import data from 'emojibase-data/en/compact.json' with { type: 'json' }

type EmojiData = {unicode:string;label:string;order:number;tags?:string[];skins?:EmojiData[]}
type Emoji = {unicode:string;label:string;terms:string[];order:number}

function words(text:string) {
  return text.normalize('NFD').replace(/\p{M}/gu,'').toLowerCase().match(/[\p{L}\p{N}]+/gu)??[]
}

function emojiEntry(item:EmojiData,tags:string[] = []):Emoji {
  return {unicode:item.unicode,label:item.label,order:item.order,terms:words([item.label,...tags].join(' '))}
}

export const emojis = (data as EmojiData[]).flatMap(item=>[
  emojiEntry(item,item.tags),...(item.skins??[]).map(skin=>emojiEntry(skin,item.tags)),
]).sort((a,b)=>a.order-b.order)

const byUnicode = new Map(emojis.map(item=>[item.unicode,item]))

export function searchEmoji(query:string) {
  const glyph = byUnicode.get(query.trim())
  if(glyph)return [glyph]
  const terms = words(query)
  if(!terms.length)return query.trim()?[]:emojis
  const phrase = terms.join(' ')
  return emojis.flatMap(item=>{
    const label = item.label.toLowerCase()
    const scores = terms.map(term=>item.terms.includes(term)?2:item.terms.some(word=>word.startsWith(term))?1:0)
    if(scores.includes(0))return []
    const score = scores.reduce<number>((sum,value)=>sum+value,0)+(label===phrase?4:label.startsWith(phrase)?2:0)
    return [{item,score}]
  }).sort((a,b)=>b.score-a.score).map(({item})=>item)
}

const suggestions:[RegExp,string[]][] = [
  [/\b(a league|soccer|futbol|premier league|uefa|mls)\b/,['⚽']],
  [/\b(hockey|nhl|ahl)\b/,['🏒']],
  [/\b(football|nfl|ncaa football)\b/,['🏈','⚽']],
  [/\b(basketball|nba|wnba)\b/,['🏀']],
  [/\b(baseball|mlb)\b/,['⚾']],
  [/\b(movie|movies|cinema|film|films)\b/,['🎬','🍿','🎥']],
  [/\b(music|radio)\b/,['🎵','🎧','📻']],
  [/\b(news|weather)\b/,['📰','🌦️']],
  [/\b(kids|children|cartoons)\b/,['🧸']],
  [/\b(sport|sports)\b/,['🏆']],
]

export function suggestEmoji(name:string) {
  const tokens = words(name)
  const title = tokens.join(' ')
  const suggested = suggestions.flatMap(([pattern,glyphs])=>pattern.test(title)?glyphs:[])
  if(!suggested.length) {
    for(const token of tokens.filter(word=>word.length>=4)) {
      const match = searchEmoji(token).find(item=>item.terms.includes(token))
      if(match)suggested.push(match.unicode)
    }
  }
  return [...new Set(suggested)].filter(glyph=>!name.includes(glyph)).slice(0,6).flatMap(glyph=>byUnicode.get(glyph)??[])
}

const recentLimit = 12

export function readRecentEmoji(raw:string|null) {
  try {
    const values:unknown = JSON.parse(raw??'[]')
    if(Array.isArray(values)) {
      const unique = new Set(values.filter((value):value is string=>typeof value==='string'&&byUnicode.has(value)))
      return [...unique].slice(0,recentLimit)
    }
  } catch {
    return []
  }
  return []
}

export function rememberEmoji(glyph:string, recents:string[]) {
  return [glyph,...recents.filter(item=>item!==glyph)].slice(0,recentLimit)
}

export function recentEmojiEntries(recents:string[]) {
  return recents.flatMap(glyph=>byUnicode.get(glyph)??[])
}
