import * as THREE from 'three';
import {toCreasedNormals} from '../lib/BufferGeometryUtils.js';
export async function makeRobot(scene,cyl,MAT){
/* робот KUKA KR 120 R3100-2 — модель из CAD (KR_120_R3100-2_V02.stp, проект PalletVR), оси A1–A6 */
const KIN={sh:.35,h2:.645,L1:1.35,a4:.115,L4:1.40,fl:.215};KIN.L2=Math.hypot(KIN.L4,KIN.a4);KIN.d=Math.atan2(KIN.a4,KIN.L4);
// Одна система отсчёта для кинематики, корпуса и фланца.
const PIV={A2:[0,KIN.h2,KIN.sh],A3:[0,KIN.h2+KIN.L1,KIN.sh]};
PIV.A5=[0,PIV.A3[1]+KIN.a4,PIV.A3[2]+KIN.L4];
PIV.A6=[0,PIV.A5[1],PIV.A5[2]+KIN.fl-.015];
const GRP={'Станина':'base','Карусель':'j1','Балансир':'g2','Рука':'g3','Центральная рука':'g5'};
const R={};R.root=new THREE.Group();scene.add(R.root);
R.base=new THREE.Group();R.base.rotation.y=Math.PI/2;R.root.add(R.base);
R.j1=new THREE.Group();R.root.add(R.j1);R.w1=new THREE.Group();R.w1.rotation.y=Math.PI/2;R.j1.add(R.w1);
R.g2=new THREE.Group();R.g2.position.fromArray(PIV.A2);R.w1.add(R.g2);
R.g3=new THREE.Group();R.g3.position.set(0,PIV.A3[1]-PIV.A2[1],PIV.A3[2]-PIV.A2[2]);R.g2.add(R.g3);
R.wristSeat=new THREE.Group();R.wristSeat.position.set(0,KIN.a4,KIN.L4);R.g3.add(R.wristSeat);
R.g5=new THREE.Group();R.wristSeat.add(R.g5);
R.g6=new THREE.Group();R.g6.position.set(0,0,PIV.A6[2]-PIV.A5[2]);R.g5.add(R.g6);
R.mount=new THREE.Group();R.mount.position.set(0,0,.015);R.mount.rotation.y=-Math.PI/2;R.g6.add(R.mount);
const KR=await (async()=>{try{const [man,buf]=await Promise.all([fetch('model/kr120.json').then(r=>r.json()),fetch('model/kr120.bin').then(r=>{if(!r.ok)throw 0;return r.arrayBuffer()}).catch(()=>fetch('model/kr120.b64.txt').then(r=>r.text()).then(t=>Uint8Array.from(atob(t.trim()),c=>c.charCodeAt(0)).buffer))]);return{man,buf}}catch(e){return null}})();
// Local X centres of the CAD mating rings (metres). Keep the kinematic
// frames on X=0, including the flange and TCP, and register the meshes only.
const cadCentreX={Arm:.1288,WristA4:-.045,WristA5:-.045};
const OFF={base:[0,0,0],j1:[0,0,0],g2:PIV.A2,g3:PIV.A3,seat:PIV.A5,g5:PIV.A5,g6:PIV.A6};
if(!KR) throw Error("KR120");
for(const p of KR.man.parts){
 if(p.group.startsWith("tool:")) continue;const q=new Int16Array(KR.buf,p.vo,p.vn*3),pos=new Float32Array(p.vn*3);
 let g=(GRP[p.group]||'j1');if(p.id==='FlangeA6')g='g6';if(p.id==='WristA4')g='seat';if(p.id==='WristA5')g='g5';const o=OFF[g]||[0,0,0];
 for(let k=0;k<p.vn;k++){pos[k*3]=q[k*3]*KR.man.scale-o[0];pos[k*3+1]=q[k*3+1]*KR.man.scale-o[1];pos[k*3+2]=q[k*3+2]*KR.man.scale-o[2]}
 const idx=new Uint16Array(KR.buf,p.io,p.in);const c=new THREE.Color().setRGB(...p.color,THREE.SRGBColorSpace);const orange=p.color[0]>.8&&p.color[1]<.6;
 if(orange)c.setHex(0xfafafa);
 let geo=new THREE.BufferGeometry();geo.setAttribute('position',new THREE.BufferAttribute(pos,3));geo.setIndex(new THREE.BufferAttribute(idx,1));geo=toCreasedNormals(geo,Math.PI/5);
 const m=new THREE.Mesh(geo,new THREE.MeshStandardMaterial({color:c,roughness:orange?.42:.5,metalness:orange?.05:.3}));m.castShadow=m.receiveShadow=true;m.userData.part=p.id;
 m.position.x=-(cadCentreX[p.id]??0);
 ({base:R.base,j1:R.w1,g2:R.g2,g3:R.g3,seat:R.wristSeat,g5:R.g5,g6:R.g6})[g].add(m)}
 // Кольца стыка A4/A5 центрированы по общей оси X. Корпус остаётся на предплечье.
function wristHub(group,x,r,width,material){
 const part=cyl(r,r,width,material,x,0,0,group,48);part.rotation.z=Math.PI/2
}
wristHub(R.wristSeat,0,.043,.125,MAT.steel);
wristHub(R.wristSeat,-.0505,.046,.014,MAT.dark);
wristHub(R.wristSeat,.048,.1045,.008,MAT.dark);
wristHub(R.g5,.056,.105,.008,MAT.kuka);
wristHub(R.g5,.169,.052,.006,MAT.dark);
wristHub(R.g5,.173,.039,.004,MAT.steel);
wristHub(R.g5,.176,.015,.003,MAT.dark);
function ik0(T){const len=0.44+KIN.fl;const W=new THREE.Vector3(T.x,T.y+len,T.z);const a=Math.atan2(W.z,W.x);R.j1.rotation.y=-a;
 const r=Math.hypot(W.x,W.z)-KIN.sh,h=W.y-KIN.h2;let D=(r*r+h*h-KIN.L1*KIN.L1-KIN.L2*KIN.L2)/(2*KIN.L1*KIN.L2);D=Math.max(-1,Math.min(1,D));const q3=-Math.acos(D);const q2=Math.atan2(h,r)-Math.atan2(KIN.L2*Math.sin(q3),KIN.L1+KIN.L2*Math.cos(q3));
 const fe=q2+q3-KIN.d,phi=Math.PI/2-q2,psi=-fe-phi,chi=fe+Math.PI/2;
 R.g2.rotation.x=phi;R.g3.rotation.x=psi;R.g5.rotation.x=chi;const yaw=-a;R.g6.rotation.z=yaw;return[a,phi,psi,0,chi,yaw]}
return {root:R.root,ik:ik0,mount:R.mount};
}
