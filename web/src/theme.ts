import {useEffect,useState} from 'react'

// Retain the original Studio preference and share it across both entry points.
const key='studio.theme'
function readTheme(){
  try{return localStorage.getItem(key)!=='light'}catch{return true}
}
function apply(dark:boolean){
  document.documentElement.dataset.theme=dark?'dark':'light'
}
apply(readTheme())
export function useTheme(){
  const [dark,update]=useState(()=>document.documentElement.dataset.theme==='dark')
  useEffect(()=>{
    function sync(){const next=readTheme();apply(next);update(next)}
    window.addEventListener('storage',sync)
    window.addEventListener('pageshow',sync)
    return ()=>{window.removeEventListener('storage',sync);window.removeEventListener('pageshow',sync)}
  },[])
  function setDark(next:boolean){
    apply(next);update(next)
    try{localStorage.setItem(key,next?'dark':'light')}catch{}
  }
  return [dark,setDark] as const
}
