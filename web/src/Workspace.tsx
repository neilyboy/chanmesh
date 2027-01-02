import {useEffect,useState,useRef} from 'react'
import {LayoutGrid,Monitor,Layers,Radio,Users,History,Inbox,ShieldCheck,Search,Settings,CalendarClock,ExternalLink} from 'lucide-react'
import './workspace.css'

export function meshOrigin(server?:string){
 try{
  const u=new URL(server||'')
  if(/^https?:$/.test(u.protocol)&&!u.username&&!u.password&&u.pathname==='/'&&!u.search&&!u.hash)return u.origin
 }catch{}
 return ''
}

// Optional sibling apps from the server's SUITE_LINKS setting; anything that is not a plain web address is dropped.
export function suiteLinks(value:unknown){
 const out:{name:string;url:string;host:string}[]=[]
 if(!Array.isArray(value))return out
 for(const row of value.slice(0,12)){
  try{
   const u=new URL(String(row?.url||'')),name=String(row?.name||'').trim().slice(0,40)
   if(name&&/^https?:$/.test(u.protocol)&&!u.username&&!u.password)out.push({name,url:u.href,host:u.host})
  }catch{}
 }
 return out
}

export default function Workspace({page,server}:{page:string;server?:string}){
 const [port,set]=useState(''),[query,search]=useState(''),[extra,more]=useState<ReturnType<typeof suiteLinks>>([])
 const ref=useRef<HTMLDialogElement>(null),field=useRef<HTMLInputElement>(null)
 const fleet=page==='Gander'
 const studio=page==='Guide Studio'
 useEffect(()=>{fetch('/api/workspace').then(r=>r.ok?r.json():{}).then((v:any)=>{
 if(!fleet&&/^\d{1,5}$/.test(v.fleetPort)&&+v.fleetPort>0&&+v.fleetPort<=65535)set(v.fleetPort)
 more(suiteLinks(v.links))
 }).catch(()=>{})},[fleet])
 function open(){
  if(document.querySelector('dialog[open]'))return
  search('');ref.current?.showModal();field.current?.focus()
 }
 useEffect(()=>{
  function key(e:KeyboardEvent){
   if(!(e.ctrlKey||e.metaKey)||e.altKey||e.shiftKey||e.key.toLowerCase()!=='k'||e.isComposing)return
   e.preventDefault()
   if(ref.current?.open)ref.current.close();else open()
  }
  window.addEventListener('keydown',key)
  return()=>window.removeEventListener('keydown',key)
 },[])
 const mesh=fleet?meshOrigin(server):location.origin
 const rooms=new URL('/',location.origin)
 if(port)rooms.port=port
 const base=fleet?location.origin:port?rooms.origin:''
 const items=[
 ['ChanMesh','Operations and streams',Radio,mesh,'dashboard'],
 ['Guide Studio','Edit the channel lineup',Layers,mesh,'studio'],
 ['Gander','Household overview',Monitor,base,'overview'],
 ['QLauncher Home','Slate layouts and household TVs',LayoutGrid,base,'home'],
 ['Guide inbox','ChanMesh · Newly discovered content',Inbox,mesh,'discovery'],
 ['Review queue','ChanMesh · Channel matching',Layers,mesh,'review'],
 ['Users & devices','ChanMesh · Accounts and limits',Users,mesh,'devices'],
 ['TV controls','Gander · TumbleTV and remotes',Settings,base,'fleet'],
 ['Update history','Gander · Rollouts and retries',History,base,'plans/history'],
 ['TV sync','Gander · Playlist and guide receipts',CalendarClock,base,'plans/sync'],
 ['Remote Boxes','Travel and guest access plans',ShieldCheck,base,'remote'],
 ['Friends & Family','Gander · Clean Start and presets',ShieldCheck,base,'family']
 ] as const
 const matches=items.filter(([n,d,,url])=>url&&(n+' '+d).toLowerCase().includes(query.trim().toLowerCase()))
 const others=extra.filter(l=>new URL(l.url).origin!==location.origin&&(l.name+' '+l.host).toLowerCase().includes(query.trim().toLowerCase()))
 const apps=['ChanMesh','Guide Studio','Gander','QLauncher Home']
 const current=studio?'studio':location.hash.slice(1)||(fleet?'overview':'dashboard')
 return <><button className="suite-switch" aria-label="Switch workspace" aria-keyshortcuts="Control+k Meta+k" title="Workspace (Ctrl / Cmd + K)" onClick={open}><LayoutGrid size={16}/><b>Workspace</b></button>
 <dialog className="suite-menu" ref={ref} aria-label="Workspace" onClick={e=>{if(e.target===ref.current)ref.current.close()}}>
 <button onClick={()=>ref.current?.close()}>Close</button><h3>Workspace</h3>
 <div className="suite-search"><Search size={16}/><input ref={field} type="search" autoComplete="off" aria-label="Find a workspace page" placeholder="Find a page or task" value={query} onChange={e=>search(e.target.value)} onKeyDown={e=>{if(e.key==='Enter'&&!e.nativeEvent.isComposing){e.preventDefault();ref.current?.querySelector<HTMLAnchorElement>('a')?.click()}}}/></div>
 <div className="suite-results" key={query}>
 {[matches.filter(m=>apps.includes(m[0])),matches.filter(m=>!apps.includes(m[0]))].map((group,part)=>[group.map(([name,desc,Icon,origin,dest])=>{
 const here=location.origin===origin&&current===dest
 const url=origin+(dest==='studio'?'/studio.html':'/#'+dest)
 return <a key={name} href={url} referrerPolicy="no-referrer" aria-current={here?'page':undefined} target={studio&&!here?'_blank':undefined} rel="noopener noreferrer" onClick={e=>{if(here)e.preventDefault();ref.current?.close()}}><Icon size={19}/><div>{name}<small>{desc}</small></div>{here&&<b>Here</b>}</a>
 }),!part&&others.map(l=><a key={l.url} href={l.url} referrerPolicy="no-referrer" target={studio?'_blank':undefined} rel="noopener noreferrer" onClick={()=>ref.current?.close()}><ExternalLink size={19}/><div>{l.name}<small>{l.host}</small></div></a>)])}
 {!matches.length&&!others.length&&<p role="status">No matching pages. Try “guide” or “TV”.</p>}</div>
 <small className="suite-tip">{studio?'Links open in a new tab to preserve edits.':'Ctrl / Cmd + K to switch · Esc to close'}</small>
 </dialog></>
}
