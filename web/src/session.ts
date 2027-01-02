// Sign-in helpers shared by the main workspace and Guide Studio.
export function signInAgain(){
  if(location.pathname==='/login')return
  location.assign('/login?next='+encodeURIComponent(location.pathname+location.search)+location.hash)
}
export async function signOut(){
  try{await fetch('/api/session',{method:'DELETE'})}catch{}
  location.assign('/login')
}
