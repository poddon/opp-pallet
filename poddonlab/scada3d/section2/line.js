// Coordinates follow the Unity cell (metres, Y up). Only the viewer mirrors Z.
export const home=[-3.98,2.52,2.8], pick=[-2.65,2.30,2.555];
export const rack=[null,[8.75,1.2,5.27],[8.75,1.2,4.17]];
export const travelTime=18, boardInterval=1.35;
export const feedPath=[[2.05,-5.13],[2.17,-4.99],[2.10,-4.86],[1.93,-4.72],[1.77,-4.60],
 [1.77,-2.52],[1.25,-2],[1.83,-1.76],[2.05,-1.60],[2.16,-1.40],[2.15,-1.20],[2.05,-1.04],
 [1.38,-.34],[1.99,-.06],[2.21,.1],[2.31,.30],[2.31,1.955],[2.289,2.555]];
export const clamp=x=>Math.min(1,Math.max(0,x));
const smooth=x=>x*x*(3-2*x);
export const lerp=(a,b,t)=>a.map((v,i)=>v+(b[i]-v)*t);
const above=(p,y)=>[p[0],y,p[2]];
export const faults={
 es:['Аварийный стоп','Отпустить грибок'],
 curtain:['Перекрыта световая завеса','Освободить проём'],
 vacuum:['Потеря вакуума','Восстановить вакуум'],
 supply:['Нет входного пакета','Подать пакет'],
 strips:['Тара прокладок пуста','Заменить тару']
};
export class Line {
 constructor(width=150){
  this.width=width;this.per=width===150?14:19;
  this.total=this.per*2+3;this.left=161;this.done=0;this.spread=0;this.packs=0;
  this.tcp=home.slice();this.tool=1;this.carry='';this.strips=0;this.turn=0;
  this.running=false;this.active=false;this.faults={};this.log=[];this.queue=[];
  this.phase='Ожидание пуска';this.time=0;this.motion=0;this.barriers=true;
  this.feed=0;this.batch=0;this.input=60;this.inLine=0;this.pickReady=false;
  this.record('Участок 2 · Симуляция готова');
 }
 get top(){return this.total%this.per}
 get layers(){return Math.floor(this.total/this.per)}
 get e1(){return 11.2*clamp((this.tcp[0]+3.98)/11.2)}
 get blocked(){return Object.keys(this.faults).length>0||!this.barriers}
 get program(){return this.width===150?2:1}
 record(text){this.log.unshift([new Date().toLocaleTimeString('ru-RU'),text]);this.log.length=Math.min(60,this.log.length)}
 alarm(id){
  if(this.faults[id])return;
  this.faults[id]='active';this.running=false;this.record(faults[id][0]);
 }
 clear(id){
  if(this.faults[id]!=='active')return;
  if(id==='supply'){this.input=60;this.batch=0;this.feed=0}
  if(id==='strips')this.left=161;
  this.faults[id]='ack';this.record('Устранено · '+faults[id][0]);
 }
 ack(){
  for(const id in this.faults)if(this.faults[id]==='ack'){
   delete this.faults[id];this.record('Квитировано · '+faults[id][0]);
  }
 }
 start(){
  if(this.blocked||this.running)return;
  this.active=true;this.running=true;this.record('Пуск · программа '+this.program);
 }
 stop(){if(this.running){this.running=false;this.record('Стоп оператора')}}
 slot(i){
  return [5.138,.68+Math.floor(i/this.per)*.034+.022,2.9975+((this.per-1)/2-i%this.per)*(this.width/1000+.005)];
 }
 strip(i,layer){return [2.438+.9*i,.68+layer*.034,2.9975]}
 move(phase,to,seconds,then,turn,wait){
  this.queue.push({phase,to,seconds,then,turn,wait});
 }
 change(n){
  const put=rack[this.tool],get=rack[n];
  this.move('К магазину инструментов',above(put,2.15),1.25);
  this.move('Возврат захвата',put,.7,()=>this.tool=0);
  this.move('Смена инструмента',above(put,1.92),.5);
  this.move('Выбор захвата',above(get,1.92),.75);
  this.move('Стыковка захвата',get,.5,()=>{this.tool=n;this.record(n===1?'Вакуумный захват':'Кулачковый захват')});
  this.move('Выход из магазина',above(get,2.15),.6);
 }
 plan(){
  if(this.layers===24){
   this.move('Пакет в сушку · замена рамы',home,2,()=>{
    this.packs++;this.total=0;this.spread=0;this.record('Готов пакет из 24 слоёв');
   });return;
  }
  if(!this.top && this.layers && this.spread<7){
   if(this.left<7-this.spread){this.alarm('strips');return}
   if(this.tool!==2)this.change(2);
   const count=7-this.spread>3?4:3;
   const source=[6.024,.517+.045*Math.floor((this.left-1)/7),7.484+.14*((this.left-1)%7-(count-1)/2-3)];
   this.move('К таре прокладок',[8.3,1.98,6.35],.8);
   this.move('Подвод кулачков',above(source,1.85),1.1,null,Math.PI/2);
   this.move('Захват прокладок',source,.65,()=>{this.left-=count;this.strips=count});
   this.move('Подъём прокладок',above(source,1.85),.55);
   this.move('Поворот захвата',[7.99,2.05,4.72],1.2,null,0);
   for(let j=0;j<count;j++){
    const p=this.strip(this.spread+j,this.layers);
    p[0]-=(j-(count-1)/2)*.14;
    this.move('Позиционирование',above(p,j===0?1.92:p[1]+.17),j===0?1.7:.6);
    this.move('Укладка прокладки '+(this.spread+j+1)+' / 7',p,j===0?.85:.25,()=>{
     this.strips--;this.spread++;if(this.spread===7)this.record('Прослойка готова · 7 шт.');
    });
    this.move('Отвод губок',above(p,p[1]+.17),.25);
   }
   this.move('Выход от рамы',[6.8,2,3.3],1);
   return;
  }
  if(this.tool!==1)this.change(1);
  const target=this.slot(this.total);
  this.move('К выходу линии',above(pick,2.68),1.9);
  this.move('Вакуумный захват',pick,.6,()=>{
   this.carry='board';this.inLine--;this.pickReady=false;
   if(!this.inLine){this.feed=0;this.batch++}
  },0,()=>this.pickReady);
  this.move('Подъём доски',above(pick,2.68),.6);
  this.move('Перенос по E1',[5.138,2.68,2.68],2.1);
  this.move('Подвод к раме',above(target,1.72),.8);
  this.move('Укладка доски',target,.85,()=>{
   this.carry='';this.total++;this.done++;this.spread=0;
   if(!this.top)this.record('Уложен слой '+this.layers);
  });
  this.move('Отвод захвата',above(target,1.72),.55);
  this.move('Подъём к треку',[5.138,2.68,2.68],.75);
 }
 feedStep(dt){
  if(this.pickReady)return;
  if(!this.inLine&&this.input===0){if(!this.carry&&this.tool===1)this.alarm('supply');return}
  const start=this.batch===0?3.4:0;
  this.feed+=dt*(this.feed>=start&&!this.inLine ? .5 : 1);
  const lift=this.batch===0?5:1.6;
  if(!this.inLine&&this.feed>=lift){this.input-=5;this.inLine=5}
  const arrival=lift+travelTime+(5-this.inLine)*boardInterval;
  if(this.inLine&&this.feed>=arrival){this.feed=arrival;this.pickReady=true}
 }
 tick(dt,speed=1){
  if(!this.running||this.blocked)return;
  this.time+=dt;
  // Keep the incoming truck visible for at least six seconds at fast playback.
  this.feedStep(!this.batch&&this.feed<1.65 ? dt/(4*speed) : dt);
  if(!this.running)return;
  if(!this.queue.length)this.plan();
  const step=this.queue[0];
  if(!step||!this.running)return;
  if(step.wait&&!step.wait()){this.phase=this.inLine?'Подача по конвейеру':'Подъём пакета';return}
  if(!step.from){step.from=this.tcp;step.angle=this.turn;this.motion=0}
  this.phase=step.phase;this.motion+=dt;
  const t=smooth(clamp(this.motion/step.seconds));
  this.tcp=lerp(step.from,step.to,t);
  this.turn=step.angle+((step.turn??step.angle)-step.angle)*t;
  if(t===1){this.queue.shift();step.then?.()}
 }
}
