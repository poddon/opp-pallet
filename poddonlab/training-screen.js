(() => {
 const root=document.documentElement;
 const active=()=>document.fullscreenElement||document.webkitFullscreenElement;
 const mobile=()=>matchMedia('(pointer:coarse)').matches||navigator.maxTouchPoints>0&&Math.min(screen.width,screen.height)<=900;
 let busy=false,finished=false;
 async function enter(){
  if(busy)return;
  busy=true;
  const request=root.requestFullscreen||root.webkitRequestFullscreen;
  try{
   if(!active()&&request){
    try{await request.call(root,{navigationUI:'hide'})}
    catch{await request.call(root)}
   }
  }catch{}
  try{
   if(screen.orientation?.lock)await screen.orientation.lock('landscape');
   else if(screen.lockOrientation)screen.lockOrientation('landscape');
  }catch{}
  busy=false;
  finished=!!active()||!request;
 }
 document.addEventListener('click',e=>{
  if(finished||!e.isTrusted||!mobile()||e.target.closest('[data-screen-toggle]'))return;
  enter()
 },true);
 window.toggleTrainingScreen=()=>{
  if(!active())return enter();
  finished=true;
  try{screen.orientation?.unlock?.()}catch{}
  (document.exitFullscreen||document.webkitExitFullscreen)?.call(document)
 };
 function sync(){
  document.querySelectorAll('[data-screen-toggle]').forEach(b=>b.textContent=active()?'Выйти из полного экрана':'Во весь экран');
 }
 document.addEventListener('fullscreenchange',sync);
 document.addEventListener('webkitfullscreenchange',sync);
})();