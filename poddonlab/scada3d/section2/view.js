import * as T from 'three';
import {OrbitControls} from '../lib/OrbitControls.js';
import {makeRobot} from './robot.js?v=4';
import {clamp,lerp,travelTime,boardInterval,feedPath,rack} from './line.js?v=5';

const vec=([x,y,z])=>new T.Vector3(x,y,-z);
const positions=(mesh,p)=>mesh.position.copy(vec(p));
const mat=(color,opts)=>new T.MeshStandardMaterial({color,roughness:.68,metalness:.1,...opts});
const baked=mat(0xffffff,{flatShading:true,side:T.DoubleSide,vertexColors:true});
// Packed VC meshes: vertex/index counts, half-mm XYZ, sRGB, delta-coded indices.
async function model(name,parent){
 const response=await fetch('section2/Uchastok2'+name+'.bin');
 if(!response.ok)throw Error(response.url);
 const buf=await new Response(response.body.pipeThrough(new DecompressionStream('gzip'))).arrayBuffer();
 const [n,m]=new Uint32Array(buf,0,2);
 if(8+9*n+4*m!==buf.byteLength)throw Error('Размер модели '+name);
 const xyz=Float32Array.from(new Int16Array(buf,8,n*3),v=>v/2000);
 const rgb=Uint8Array.from(new Uint8Array(buf,8+n*6,n*3),v=>Math.round((v/255)**2.2*255));
 // Refinish the destacker only, retaining the metal rails and hardware.
 if(name.startsWith('_')){
  for(let i=0;i<xyz.length;i+=3){
   const x=xyz[i],y=xyz[i+1],z=xyz[i+2];
   if(x< -6.6||x>3.1||z< -2.72||z>9.6)continue;
   const r=rgb[i],g=rgb[i+1],b=rgb[i+2];
   const gray=Math.round(.25*r+.6*g+.15*b);
   const steel=gray>185?160:gray<8?gray:Math.round(gray*.79);
   rgb.set([steel,steel,steel],i);
  }
 }
 const ix=new Uint32Array(buf.slice(8+9*n));
 for(let i=1;i<m;i++)ix[i]+=ix[i-1];
 const g=new T.BufferGeometry();
 g.setAttribute('position',new T.BufferAttribute(xyz,3));
 g.setAttribute('color',new T.BufferAttribute(rgb,3,true));
 g.setIndex(new T.BufferAttribute(ix,1));
 const mesh=new T.Mesh(g,baked);mesh.castShadow=mesh.receiveShadow=true;
 parent.add(mesh);return mesh;
}

export async function makeView(canvas,onPick){
 const narrow=matchMedia('(pointer:coarse)').matches;
 const render=new T.WebGLRenderer({canvas,antialias:!narrow});
 render.setPixelRatio(Math.min(devicePixelRatio,narrow?1.15:1.55));
 render.shadowMap.enabled=true;render.shadowMap.type=T.PCFShadowMap;
 render.shadowMap.autoUpdate=false;render.shadowMap.needsUpdate=true;
 const scene=new T.Scene(),camera=new T.PerspectiveCamera(42,1,.08,140);
 const controls=new OrbitControls(camera,canvas);
 controls.maxPolarAngle=1.48;controls.minDistance=2;controls.maxDistance=62;
 controls.enableDamping=true;
 scene.background=new T.Color(0xc0cbd2);
 scene.fog=new T.Fog(0xc0cbd2,35,78);
 const sun=new T.DirectionalLight(0xfff7eb,2.1);
 sun.position.set(-11,21,6);sun.castShadow=true;
 sun.shadow.mapSize.setScalar(narrow?1024:2048);
 Object.assign(sun.shadow.camera,{left:-16,right:16,top:16,bottom:-16,near:1,far:55});
 sun.shadow.bias=-.00018;sun.shadow.normalBias=.018;
 scene.add(new T.HemisphereLight(0xfafcff,0xa9b1bf,1.8),sun);
 const metal=mat(0x9caab5),dark=mat(0x293740),white=mat(0xedeff0),orange=mat(0xf36d08);
 const yellow=mat(0xf6bf22),blue=mat(0x137ba9),wood=mat(0xd79c54),pine=mat(0xf3c284);
 const alu=mat(0xe2e9ee),green=mat(0x30a665);
 const group=(parent=scene)=>{const a=new T.Group();parent.add(a);return a};
 const fixed=group(),cart=group(),vac=group(),jaw=group(),curtain=group();
 const cube=new T.BoxGeometry();
 function box(size,p,material,parent=fixed){
  const mesh=new T.Mesh(cube,material);mesh.scale.set(...size);positions(mesh,p);
  mesh.castShadow=parent===fixed;mesh.receiveShadow=true;parent.add(mesh);return mesh;
 }
 function cyl(a,b,h,m,x,y,z,parent,sides=24){
  const mesh=new T.Mesh(new T.CylinderGeometry(a,b,h,sides),m);
  mesh.position.set(x,y,z);parent.add(mesh);return mesh;
 }
 let count=0;
 const loaded=()=>{document.querySelector('#load').textContent='Загрузка оборудования · '+(++count)+' / 9'};
 const tasks=Array.from({length:7},(_,i)=>model('_'+(i+1),fixed).then(loaded));
 tasks.push(model('Carriage_1',cart).then(loaded),model('Tool_1',vac).then(o=>{
  o.position.set(0,.44,.5);loaded();
 }));
 const [robot]=await Promise.all([makeRobot(cart,cyl,{kuka:white,steel:metal,dark}),...tasks]);
 robot.root.position.set(-3.98,1.036,-4.72);
 cart.traverse(o=>o.castShadow=false);
 cyl(.34,.34,.346,white,-3.98,.863,-4.72,cart,36);
 for(const tool of [vac,jaw])cyl(.075,.085,.12,metal,0,.38,0,tool);
 for(const x of [-.3,.3])box([.24,.02,.11],[x,.01,0],blue,vac);
 box([.72,.1,.14],[0,.25,0],metal,jaw);
 for(let i=0;i<4;i++){
  const x=(i-1.5)*.14;box([.105,.12,.16],[x,.155,0],blue,jaw);
  for(const s of [-1,1])box([.022,.11,.08],[x+s*.044,.052,0],green,jaw);
 }
 for(const x of [8.45,9.05]){
  for(const z of [3.52,5.92])box([.09,1.11,.09],[x,.555,z],metal);
  box([.09,.09,2.49],[x,1.065,4.72],metal);
 }
 for(const p of rack.slice(1))box([.72,.08,.23],[p[0],1.16,p[2]],dark);
 // Shop floor, protective perimeter, control cabinets and operator stations.
 box([90,.06,90],[0,-.045,0],mat(0xa6b1b8)).castShadow=false;
 const grid=new T.GridHelper(80,40,0x939fa6,0x939fa6);
 grid.position.y=-.011;scene.add(grid);
 const border=[[-7.8,-9.8],[6.13,-9.8],[6.13,-.77],[10.13,-.77],[10.13,9.73],[-7.8,9.73]];
 const beam=new T.MeshBasicMaterial({color:0xfa2222,transparent:true,opacity:.55,depthWrite:false});
 border.forEach(([x,z],i)=>{
  const [a,b]=border[(i+1)%6],w=Math.abs(a-x),d=Math.abs(b-z);
  for(const [h,m] of [[.005,yellow],[.94,beam]]){
   const t=h<.1?.115:.014;
   box([w||t,t,d||t],[(a+x)/2,h,(b+z)/2],m,h<.1?fixed:curtain);
  }
  box([.08,1.64,.08],[x,.82,z],dark);
  box([.09,.21,.09],[x,1.55,z],yellow);
 });
 for(const z of [-2.67,-5.03,-5.87]){
  box([.44,1.88,z===-2.67?1.2:.81],[-9.95,.94,z],white);
  box([.06,.22,.036],[-9.71,1,z-.26],dark);
 }
 for(const [x,z] of [[6.6,-2.85],[6.6,-1.72],[-7.68,-3.46]]){
  const side=Math.sign(x);
  box([.12,1,.12],[x,.5,z],metal);box([.52,.05,.52],[x,.025,z],dark);
  box([.18,.52,.71],[x,1.25,z],dark);box([.022,.31,.52],[x+side*.093,1.3,z],blue);
  for(const s of [-1,1])box([.06,.05,.05],[x+side*.11,1.065,z+s*.24],s>0?green:orange);
 }
 const beacon=new T.MeshBasicMaterial({color:0xffbe28});
 const lamp=cyl(.088,.088,.32,beacon,6.6,1.68,2.85,scene);
 const feeder=group(),lift=group();
 for(const x of [-5,-3.4,-1.9,-.3])box([.145,.09,.86],[x,-.045,0],metal,lift);
 box([5.1,.12,.12],[-2.65,-.1,-.38],metal,lift);
 box([1.55,.52,2.5],[0,.515,-.2],blue,feeder);
 box([1.55,.46,.74],[0,1,-1.08],blue,feeder);
 box([.55,.33,.51],[0,.94,-.44],dark,feeder);
 box([1.52,.52,.42],[0,1.28,-1.15],white,feeder);
 box([1.48,.14,1.65],[0,2.3,-.24],dark,feeder);
 box([.53,.61,.11],[0,1.4,-.72],dark,feeder);
 // PalletVR Driver_Rzai. Unity +Z faces the forks, Three.js uses -Z.
 const driver=group(feeder);driver.name='Игорь Рзай';
 const suit=mat(0x34363b),trim=mat(0xb9bec3),pants=mat(0x292b31),skin=mat(0xcd9a7d),boot=mat(0x171719);
 const part=(size,p,m)=>box(size,p,m,driver);
 const ball=(size,p,m)=>{
  const o=new T.Mesh(new T.SphereGeometry(.5,40,28),m);
  positions(o,p);o.scale.set(...size);driver.add(o);return o;
 };
 const limb=(from,to,r,m)=>{
  const a=vec(from),b=vec(to),axis=b.clone().sub(a);
  const o=new T.Mesh(new T.CapsuleGeometry(r,Math.max(.01,axis.length()-r),5,14),m);
  o.position.lerpVectors(a,b,.5);o.quaternion.setFromUnitVectors(new T.Vector3(0,1,0),axis.normalize());driver.add(o);
 };
 part([.44,.58,.27],[0,1.5,-.5],suit);
 part([.18,.44,.008],[.12,1.56,-.36],trim);
 part([.009,.5,.006],[.025,1.55,-.36],trim);
 part([.24,.07,.24],[0,1.8,-.48],suit);
 ball([.126,.169,.13],[0,1.86,-.5],skin);
 const badge=document.createElement('canvas');badge.width=384;badge.height=144;
 const ctx=badge.getContext('2d');ctx.fillStyle='#111';ctx.fillRect(0,0,384,144);
 ctx.fillStyle='white';ctx.textAlign='center';ctx.font='bold 54px Arial';ctx.fillText('РЗАЙ И.Н.',192,59);
 ctx.font='bold 30px Arial';ctx.fillText('СТ. СПЕЦИАЛИСТ',192,116);
 const patch=new T.Mesh(new T.PlaneGeometry(.17,.067),new T.MeshBasicMaterial({map:new T.CanvasTexture(badge)}));
 patch.rotation.y=Math.PI;positions(patch,[-.105,1.65,-.36]);driver.add(patch);
 const wheel=new T.Mesh(new T.TorusGeometry(.155,.016,10,36),boot);
 positions(wheel,[0,1.35,.04]);wheel.rotation.x=1.04;driver.add(wheel);
 limb([0,1.35,.04],[0,.79,.34],.035,dark);
 for(const side of [-1,1]){
  const x=side*.12;
  limb([x,1.2,-.53],[x,1.2,-.035],.083,pants);
  limb([x,1.2,-.035],[x,.83,.07],.065,pants);
  part([.135,.105,.25],[x,.83,.11],boot);
  const elbow=[side*.285,1.445,-.3],hand=[side*.15,1.35,.04];
  limb([side*.214,1.72,-.49],elbow,.079,side>0?trim:suit);
  limb(elbow,[side*.171,1.36,-.016],.057,suit);ball([.1,.089,.115],hand,skin);
  ball([.03,.055,.04],[side*.1,2,-.5],skin);
 }
 const face=await new T.TextureLoader().loadAsync('section2/driver.webp');
 face.colorSpace=T.SRGBColorSpace;
 const head=ball([.2,.25,.23],[0,2,-.49],mat(0xffffff,{map:face}));
 const {position,uv}=head.geometry.attributes;
 for(let i=0;i<position.count;i++){
  if(position.getZ(i)<0)uv.setXY(i,.5-position.getX(i),.5+position.getY(i));
  else uv.setXY(i,.5,.97);
 }
 head.rotation.y=.18;
 for(const s of [-1,1]){
  for(const z of [-.98,.56]){
   box([.075,1.1,.075],[s*.65,1.74,z],dark,feeder);
   cyl(.39,.39,.24,dark,s*.76,.39,-z,feeder).rotation.z=Math.PI/2;
   cyl(.19,.19,.255,metal,s*.76,.39,-z,feeder).rotation.z=Math.PI/2;
  }
  box([.116,2.65,.105],[s*.53,1.37,.95],dark,feeder);
  box([.15,.07,1.22],[s*.52,1.108,1.57],metal,feeder);
 }
 // Instancing keeps the number of draw calls independent of the stack height.
 const bars=[wood,pine,alu,dark].map(m=>{
  const o=new T.InstancedMesh(cube,m,640);o.frustumCulled=false;o.receiveShadow=true;scene.add(o);return o;
 });
 const tmp=new T.Object3D();
 function bar(i,p,w,h,d,angle=0){
  const b=bars[i];positions(tmp,p);tmp.scale.set(w,h,d);tmp.rotation.y=angle;
  tmp.updateMatrix();b.setMatrixAt(b.count++,tmp.matrix);
 }
 const parts=feedPath.map((p,i)=>i?Math.hypot(...p.map((x,j)=>x-feedPath[i-1][j])):0);
 const length=parts.reduce((a,b)=>a+b);
 function path(t){
  let dist=length*clamp(t);
  for(let i=1;i<parts.length;i++){
   if(dist<=parts[i])return lerp(feedPath[i-1],feedPath[i],dist/parts[i]);
   dist-=parts[i];
  }
  return feedPath.at(-1);
 }
 function product(s){
  for(const b of bars)b.count=0;
  const w=s.width/1000;
  function board(i,p){bar(i%2,[p[0],p[1]-.011,p[2]],6,.022,w)}
  for(let i=0;i<s.total;i++)board(i,s.slot(i));
  for(let l=1;l<=s.layers;l++){
   const qty=l===s.layers&&!s.top?s.spread:7;
   for(let j=0;j<qty;j++){
    const [x,y,z]=s.strip(j,l);bar(2,[x,y-.006,z],.086,.012,2.2);
   }
  }
  if(s.carry)board(s.total,s.tcp);
  for(let j=0;j<s.left;j++){
   const y=.475+Math.floor(j/7)*.045;
   if(j%7===0)for(const x of [5.15,6.02,6.89])bar(0,[x,y+.015,7.484],.055,.03,1);
   bar(2,[6.024,y+.036,7.484+(j%7-3)*.14],2.2,.012,.086);
  }
  for(let j=0;j<s.strips;j++){
   const n=s.spread<4?4:3,dx=(j+(n-s.strips)-(n-1)/2)*.14;
   bar(2,[s.tcp[0]+Math.cos(s.turn)*dx,s.tcp[1]-.006,s.tcp[2]+Math.sin(s.turn)*dx],.086,.012,2.2,s.turn);
  }
  const f=s.feed,t=s.batch?f:f-3.4;
  const dock=-6.12-2.5*(w+.005);
  const z=s.batch?dock:-11.1+2.5*clamp(f/1.5)+(dock+8.6)*clamp((f-1.65)/1.75);
  positions(feeder,[-2.65,0,-12.67+2.5*clamp(f/1.5)-8*clamp((f-1.6)/2.3)]);
  feeder.visible=s.batch===0&&f<3.9;
  const lifting=clamp(t/1.15),layers=s.input/5;
  const rise=2.3-Math.max(0,layers-1)*.047;
  const y=s.batch===0&&s.input===60?1.143+(rise-1.143)*lifting:
   2.3-(layers-(s.inLine?0:lifting))*.047;
  positions(lift,[0,y,dock]);
  for(let j=0;j<s.input;j++){
   const level=Math.floor(j/5);
   const shift=!s.inLine&&level===layers-1?clamp((t-1.15)/.45):0;
   bar(j%2,[-2.65,y+.011+level*.047,z+(j%5-2)*(w+.005)+shift*(-5.13-dock-2*(w+.005))],6,.022,w);
   if(j%5===0&&level>0)for(let k=0;k<7;k++)
    bar(0,[-5.35+k*.9,y+level*.047-.0125,z],.04,.025,5*(w+.005));
  }
  for(let j=0;j<s.inLine;j++){
   const a=t-1.6-(5-s.inLine+j)*boardInterval;
   const [Y,Z]=path(a/travelTime);
   bar(j%2,[-2.65,Y+.26*(1-clamp(a/.3)),Z+Math.min(0,a/boardInterval)*(w+.005)],6,.022,w);
  }
  for(const b of bars)b.instanceMatrix.needsUpdate=true;
 }
 // Render the fixed machinery once per camera pose. Reuse its depth buffer so
 // moving parts can pass behind the line without redrawing all the CAD faces.
 const backdrop=new T.WebGLRenderTarget(1,1,{depthTexture:new T.DepthTexture(1,1)});
 backdrop.texture.colorSpace=T.SRGBColorSpace;
 const screen=new T.Mesh(new T.PlaneGeometry(2,2),new T.ShaderMaterial({
  uniforms:{rgb:{value:backdrop.texture},zMap:{value:backdrop.depthTexture}},
  vertexShader:'varying vec2 v;void main(){v=uv;gl_Position=vec4(position.xy,0.,1.);}',
  fragmentShader:`uniform sampler2D rgb,zMap;
  varying vec2 v;
  void main(){
   gl_FragDepth=texture2D(zMap,v).x;
   gl_FragColor=texture2D(rgb,v);
   #include <colorspace_fragment>
  }`
 }));
 screen.frustumCulled=false;screen.renderOrder=-10;
 scene.add(screen);
 let refresh=true;
 const moving=[lamp,cart,feeder,lift,vac,jaw,curtain,...bars];
 function renderFrame(){
  if(refresh){
   screen.visible=false;fixed.visible=true;
   const flags=moving.map(m=>m.visible);
   moving.forEach(m=>m.visible=false);
   render.setRenderTarget(backdrop);render.render(scene,camera);render.setRenderTarget(null);
   moving.forEach((m,i)=>m.visible=flags[i]);
   fixed.visible=false;screen.visible=true;refresh=false;
  }
  render.render(scene,camera);
 }
 let cam='auto',anim,dirty=true,last='',following=false;
 // Each fly-through pans between two subjects and arcs around the moving focus.
 const flights={
  orbit:[36,t=>[[0,1,0],23,16,2*Math.PI*t+.8]],
  line:[22,t=>{const a=t*Math.PI;return [[-2.65,1.52,-3.3-5.7*Math.cos(a)],7.6,4.4+1.6*Math.sin(a),1.0+.95*Math.sin(a)]}],
  rail:[20,t=>[[1.6-5.5*Math.cos(t*Math.PI),1.8,4.35],6.9,3.8,Math.PI+.62*Math.sin(Math.PI*t)]],
  aerial:[30,t=>[[-1,1,-.4-4*Math.cos(Math.PI*t)],3.8,21,Math.PI*2*t]]
 };
 let flightStart=0;
 const cams={
  all:[[19.3,18.3,-20.3],[-.4,1,-.38]],
  feed:[[7.2,8.5,-11.2],[-2.65,1.45,-5.1]],
  stack:[[12.2,7.2,-1.7],[5.3,1.1,4.6]],
  robot:[[4.5,3.8,5.3],[0,2.1,3.9]]
 };
 // Automatic framing follows the workpiece, then gives priority to the gripper.
 function automatic(s){
  const [x,y,z]=s.tcp;
  if(s.faults.curtain)return cams.all;
  if(s.faults.supply)return cams.feed;
  if(!s.active)return cams.all;
  if(!s.batch&&s.feed<2.2){
   const f=s.feed, z=-12.67+2.5*clamp(f/1.5);
   const wide=clamp((f-.72)/.85),exit=clamp((f-1.6)/.6);
   const eye=[-4.1-3.5*wide,1.92+1.6*wide,z+.48+2.4*wide];
   const aim=[-2.65,1.76-.29*wide,z-.39+1.35*wide];
   return [lerp(eye,[-10,6,-5],exit),lerp(aim,[-2.65,1.5,-7],exit)];
  }
  if(s.tool!==1||s.strips||x>7.5||s.faults.strips){
   return [[13,7.3,1.3],[.42*x+3.75,1.6,.48*z+2.55]];
  }
  if(s.carry||x>-.5||s.pickReady||s.phase==='Вакуумный захват'){
   const mid=.5*(x+s.e1-3.98);
   return [[mid+6.6,6.1,9.3],[mid,1.9,z*.6+1.6]];
  }
  const elapsed=s.feed-(s.batch?1.6:5);
  const front=s.inLine?path((elapsed-(5-s.inLine)*boardInterval)/travelTime)[1]:
   (s.batch?-6.5:-11.1+4.6*clamp(s.feed/3.4));
  if(!s.batch&&front< -1.5){
   const u=clamp((front+5)/3.5);
   return [[-10+16.2*u,6+.4*u+6*Math.sin(Math.PI*u),-5+.3*u],[-2.65,1.5+.15*u,front+.7]];
  }
  const approach=clamp((front+.8)/3.35);
  return [[6.2,6.4,front-3.2+9*approach],[-2.65,1.65+.54*approach,front+.7]];
 }
 function target(k,s,now){
  if(k==='auto'){
   const [p,q]=automatic(s).map(vec);
   return [p.sub(q).multiplyScalar(Math.max(1,1.14/camera.aspect)).add(q),q];
  }
  if(flights[k]){
   const [duration,pose]=flights[k];
   const [center,r,h,a]=pose(Math.max(0,now-flightStart)/(1000*duration));
   const aim=vec(center);
   return [new T.Vector3(r*Math.sin(a),h,r*Math.cos(a)).multiplyScalar(Math.max(1,1.13/camera.aspect)).add(aim),aim];
  }
  const [offset,aim]=cams[k].map(vec);
  if(k==='robot'){
   aim.x=s.e1-3.98;offset.add(aim);
  }else if(k==='all'){
   offset.sub(aim).multiplyScalar(Math.max(1,1.22/camera.aspect)).add(aim);
  }
  return [offset,aim];
 }
 let current;
 function change(k,now=false){
  if(flights[k]&&cam===k){
   cam=null;anim=null;
   document.querySelectorAll('[data-cam]').forEach(e=>e.classList.remove('on'));
   return;
  }
  flightStart=performance.now()+1450;
  cam=k;following=k==='robot';dirty=true;
  document.querySelectorAll('[data-cam]').forEach(e=>e.classList.toggle('on',e.dataset.cam===k));
  anim={pos:camera.position.clone(),focus:controls.target.clone(),start:performance.now()-(now?800:0)};
 }
 function resize(){
  const {clientWidth:w,clientHeight:h}=canvas;
  camera.aspect=w/Math.max(h,1);camera.updateProjectionMatrix();render.setSize(w,h,false);backdrop.setSize(canvas.width,canvas.height);refresh=true;
  if(cam==='all'||cam==='auto')change(cam,true);dirty=true;
 }
 new ResizeObserver(resize).observe(canvas);resize();
 controls.addEventListener('change',()=>{dirty=true;refresh=true});
 controls.addEventListener('start',()=>{anim=null;following=false;cam=null;
  document.querySelectorAll('[data-cam]').forEach(e=>e.classList.remove('on'));
 });
 const ray=new T.Raycaster();let down;
 canvas.addEventListener('pointerdown',e=>down=[e.clientX,e.clientY]);
 canvas.addEventListener('pointerup',e=>{
  if(!down||Math.hypot(e.clientX-down[0],e.clientY-down[1])>5)return;
  const r=canvas.getBoundingClientRect();
  ray.setFromCamera({x:2*(e.clientX-r.left)/r.width-1,y:1-2*(e.clientY-r.top)/r.height},camera);
  const hit=ray.intersectObjects([cart,fixed,vac,jaw,...bars])[0];
  if(!hit||hit.point.y<.05)return;
  const {x,z}=hit.point;
  const name=Math.abs(x-(current.e1-3.98))<1.6&&z< -2.35&&z> -6?'robot':x>1&&z< -1.7?'stack':'feed';
  change(name);onPick(name);
 });
 let prev=0;
 function draw(s,now){
  const dt=Math.min(.14,Math.max(0,(now-prev)/1000));prev=now;
  current=s;
  const key=[...s.tcp,s.tool,s.width,s.feed,s.input,s.total,s.left,s.inLine,s.strips,s.running,s.barriers,s.blocked,s.turn,s.carry].join(',');
  if(last!==key){
   dirty=true;last=key;
   cart.position.x=s.e1;
   s.angles=robot.ik(vec(s.tcp).sub(robot.root.position).sub(cart.position)).map(a=>a*180/Math.PI);
   positions(vac,s.tool===1?s.tcp:rack[1]);vac.rotation.y=s.tool===1?0:Math.PI/2;
   positions(jaw,s.tool===2?s.tcp:rack[2]);jaw.rotation.y=s.tool===2?s.turn:Math.PI/2;
   curtain.visible=s.barriers;
   beacon.color.set(s.blocked?0xff2222:s.running?0x22ff65:0xffbe28);
   product(s);
  }
  if(anim){
   const t=clamp((now-anim.start)/(flights[cam]?1450:650)),u=t*t*(3-2*t);
   const [p,q]=target(cam,s,now);
   camera.position.lerpVectors(anim.pos,p,u);controls.target.lerpVectors(anim.focus,q,u);
   if(flights[cam])camera.position.y+=4*Math.sin(Math.PI*u);
   if(t===1)anim=null;
  }else if(flights[cam]){
   const [p,q]=target(cam,s,now);
   camera.position.copy(p);controls.target.copy(q);
  }else if(cam==='auto'){
   const [p,q]=target(cam,s,now);
   const ease=1-Math.exp(-(!s.batch&&s.feed<1.65?5:3.1)*dt);
   if(camera.position.distanceToSquared(p)>.000001||controls.target.distanceToSquared(q)>.000001){
    camera.position.lerp(p,ease);controls.target.lerp(q,ease);
   }
  }else if(following){
   const shift=s.e1-3.98-controls.target.x;
   camera.position.x+=shift;controls.target.x+=shift;
  }
  controls.update();
  if(dirty){renderFrame();dirty=false}
 }
 return {draw,change};
}
