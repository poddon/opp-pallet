import {Line,faults,home,lerp} from './line.js?v=5';
import {makeView} from './view.js?v=5';

const $=q=>document.querySelector(q);
const panel=$('#sb');
const view=await makeView($('#cv'),name=>openTab(name==='robot'?'rb':'cart'));
let s=new Line(),tab='ov',speed=2,step=0,sub=0,check=null,started=0,notice='';
const titles={ov:'Обзор',al:'Аварии',cart:'Технология',rb:'Робот'};
const guide=[
 ['ЩСР · ввод питания','Открыть шкаф','Включить QF1','Закрыть шкаф'],
 ['Шкаф управления KUKA','Включить ШУР'],
 ['Мегапак · расштабелер','Питание'],
 ['Сброс начальной аварии','Квитировать'],
 ['smartPAD · навигатор','Выбрать CELL'],
 ['Проверка в T1','Выбрать T1','Разрешение и пуск в T1'],
 ['Неправильный режим работы','Перевести в AUT EXT'],
 ['SIMATIC · участки','Выбрать участок №2'],
 ['Робот №1 · управление','Дистанционный'],
 ['Юстировка и тормоза',14],
 ['Поиск рамы пиломатериала',8],
 ['Поиск тары прокладок',9],
 ['Учёт содержимого тары','Отключить барьеры','Осмотреть обе тары','Включить барьеры','Квитировать','Ввести данные'],
 ['Расштабелер','Запрет подачи доски','Доска 78 мм','Сброс ошибки','Запустить'],
 ['Складирование доски']
];
const cams={1:'all',3:'feed',10:'robot',11:'stack',12:'stack',13:'stack',14:'feed',15:'robot'};
const btn=(a,t,c='')=>'<button class="hb '+c+'" data-action="'+a+'">'+t+'</button>';
const row=(k,v)=>'<dt>'+k+'</dt><dd>'+v+'</dd>';
const live=(id)=>'<span id="'+id+'"></span>';
const tool=()=>['Смена','Вакуумный','Кулачковый'][s.tool];
const choice=(name,values,current,suffix)=>'<span class="choice">'+values.map(v=>
 '<button data-'+name+'="'+v+'" aria-pressed="'+(v===current)+'">'+v+suffix+'</button>').join('')+'</span>';
const bar=(id,name,max)=>'<div class="lv"><span>'+name+'</span><progress id="'+id+'" max="'+max+'"></progress>'+live(id+'N')+'</div>';
function openTab(next){
 tab=next;panel.scrollTop=0;notice='';paint();
}
function reset(training=false){
 s=new Line(s.width);step=training?1:0;sub=0;check=null;started=0;
 view.change('all');openTab('ov');
}
function lesson(){
 const [name,...actions]=guide[step-1];
 const act=actions[sub]??s.program;
 let inner='';
 if(check)inner='<p>'+name+' · выполняется</p><progress id="testTime" max="1"></progress>'+btn('pauseCheck',check.pause?'Продолжить':'Пауза');
 else if(typeof act==='number'){
  inner='<p>Запусти программу №'+act+(step===15?' для доски 22 × '+s.width+' мм':'')+'.</p><label>Номер программы<input id="num" type="number" inputmode="numeric" min="1" max="14" autofocus></label>'+btn('step','Запустить','primary');
 }else if(step===13&&sub===4){
  inner='<p>Введи данные осмотра.</p>'+['Полных слоёв','Досок сверху','Прокладок'].map((t,i)=>'<label>'+t+'<input id="n'+i+'" type="number" inputmode="numeric" min="0"></label>').join('')+btn('step','Подтвердить','primary');
 }else{
  if(step===13){
   inner='<p class="note">Учебная симуляция. Движение заблокировано до завершения осмотра и квитирования.</p>';
   if(sub>=2)inner+='<p>Рама — 2 слоя и 3 доски сверху. В таре 23 ряда по 7 прокладок.</p>';
  }
  if(step===14)inner+='<p>Панель расштабелера · действие '+(sub+1)+' из 4</p>';
  inner+=btn('step',act,'primary');
 }
 return '<div class="screen"><div class="step">ОБУЧЕНИЕ · ШАГ '+step+' / 15</div><progress max="15" value="'+step+'"></progress><div class="big">'+name+'</div>'+inner+'<div role="alert" class="error" id="err"></div></div>'+
 '<dl class="kv">'+row('Световые барьеры',s.barriers?'Включены':'Отключены')+row('Режим',step>=8?'AUT EXT':step>=6?'T1':'Подготовка')+'</dl>'+btn('reset','Выйти из обучения');
}
function nextStep(){
 sub++;
 if(sub>=guide[step-1].length-1||step===15){
  s.record('Шаг '+step+' · '+guide[step-1][0]);
  step++;sub=0;
  if(step===16){step=0;started=Date.now();s.start();s.record('Запуск пройден · 15 из 15');view.change('auto')}
  else if(cams[step])view.change(cams[step]);
 }
 openTab('ov');
}
function advance(){
 if(!step||check||Object.keys(s.faults).length)return;
 const act=guide[step-1][sub+1]??s.program;
 const err=t=>$('#err').textContent=t;
 if(typeof act==='number'){
  if(Number($('#num').value)!==act)return err('Проверь номер программы. Нужна №'+act+'.');
  if(step!==15){
   check={t:0,pause:false,target:step===10?[-2.65,2.7,2.55]:step===11?[5.138,1.66,3]:[6.024,1.9,7.484]};
   paint();return;
  }
 }
 if(step===13){
  if(sub===0)s.barriers=false;
  if(sub===2)s.barriers=true;
  if(sub===4&&[s.layers,s.top,s.left].some((n,i)=>+$('#n'+i).value!==n))return err('Не совпадает с осмотром. Проверь слои, доски и число прокладок.');
 }
 nextStep();
}
function overview(){
 if(step)return lesson();
 return '<div class="state" id="state"></div><div class="screen">'+
 '<div class="step">РАСШТАБЕЛИРОВАНИЕ</div><div class="big">'+live('phase')+'</div>'+
 (!s.active?'<div class="setting">Ширина доски, мм'+choice('width',[100,150],s.width,'')+'</div>'+btn('lesson','Обучение · 15 шагов','primary'):'')+
 (started?'<p>✓ Запуск пройден · 15 из 15</p>':'')+
 '<dl class="kv">'+row('Робот','KUKA KR 120')+row('Ось E1',live('e1'))+row('Захват',live('tool'))+
 row('Уложено за смену',live('qty'))+'</dl>'+bar('layer','Текущий слой',s.per)+bar('stock','На входе',60)+bar('alum','Прокладки',161)+'</div>'+
 (s.active?'<p>Программа №'+s.program+' · Доска 22 × '+s.width+' мм</p>':'')+
 '<div class="setting">Скорость'+choice('speed',[1,2,4,8],speed,'×')+'</div>'+
 (s.active&&!s.running?btn('reset','Сбросить смену'):'');
}
function alarms(){
 let html='';
 for(const [id,status] of Object.entries(s.faults)){
  const [name,action]=faults[id];
  html+='<div class="screen grow"><strong>'+name+'</strong>'+(status==='active'?btn('clear-'+id,action,'danger'):'<p>Причина устранена. Нажми «Квитирование».</p>')+'</div>';
 }
 if(!html)html='<div class="state">Нет активных аварий</div>';
 if(s.running)html+='<h2>Учебная авария</h2>'+btn('curtain','Перекрыть световую завесу')+'<div id="vacTrial">'+btn('vacuum','Имитировать потерю вакуума')+'</div>';
 return html+'<h2>Журнал событий</h2><table class="al" id="events"></table>';
}
function technology(){
 return '<div class="screen"><div class="step">ПОДАЧА И СКЛАДИРОВАНИЕ</div><div class="big">Доска 6000 × '+s.width+' × 22</div><dl class="kv">'+
 row('Входной пакет',live('stock2'))+row('На конвейере',live('conv'))+row('Доска у упора',live('sensor'))+row('Световые барьеры',s.barriers?'Вкл.':'Выкл.')+
 '</dl>'+bar('layers','Полные слои',24)+bar('layer','Верхний ряд',s.per)+bar('alum','Прокладки',161)+
 '<dl class="kv">'+row('Всего на раме',live('stacked'))+row('Готовых пакетов',live('packs'))+row('Время цикла линии',live('time'))+'</dl><small>Пакет из 24 слоёв. Между слоями робот раскладывает по 7 алюминиевых прокладок.</small></div>'+btn('feed','К расштабелеру')+btn('stack','К таре');
}
function robot(){
 return '<div class="screen"><div class="step">РОБОТ №1</div><div class="big">KUKA KR 120 R3100-2</div><dl class="kv">'+
 row('Операция',live('phase'))+row('Инструмент',live('tool'))+row('Вакуум',live('vac'))+row('Прокладок в губках',live('held'))+
 row('E1 · ход 11,2 м',live('e1'))+'</dl><h2>Оси модели</h2><dl class="kv">'+Array.from({length:6},(_,i)=>row('A'+(i+1),live('a'+i))).join('')+'</dl></div>'+btn('robot','Следить за роботом');
}
function paint(){
 const n=Object.keys(s.faults).length;
 $('#cnt').hidden=!n;$('#cnt').textContent=n;
 $('#kes').classList.toggle('on',s.faults.es==='active');
 $('#kack').classList.toggle('hot',Object.values(s.faults).includes('ack')||step===4||step===13&&sub===3);
 $('#hh').textContent=titles[tab];
 $('#hm').textContent=step?'Обучение · '+step+'/15':'AUT EXT · Симулятор';
 document.querySelectorAll('[data-tab]').forEach(e=>e.classList.toggle('on',e.dataset.tab===tab));
 const msg=notice|| (n&&tab!=='al'?'Пуск заблокирован. Открой «Аварии».':'');
 panel.innerHTML=(msg?'<p class="note" role="status">'+msg+'</p>':'')+({ov:overview,al:alarms,cart:technology,rb:robot}[tab])();
 update();
}
function update(){
 const set=(id,v)=>{const e=document.getElementById(id);if(e&&e.textContent!==String(v))e.textContent=v};
 set('clk',new Date().toLocaleTimeString('ru-RU'));
 set('state',s.blocked?'Блокировка':s.running?'Работа':s.active?'Остановлено':'Готов к пуску');
 if($('#state'))$('#state').className='state '+(s.blocked?'al':s.running?'run':s.active?'wr':'');
 set('phase',s.blocked?'Ожидание сброса':s.active&&!s.batch&&s.feed<1.65?'Завоз · Игорь Рзай':s.phase);
 set('qty',s.done+' шт.');set('tool',tool());set('e1',s.e1.toFixed(2)+' м');
 set('vac',s.carry&&s.faults.vacuum!=='active'?'Есть':'Нет');set('held',s.strips);
 set('conv',s.inLine);set('sensor',s.pickReady?'Да':'Нет');set('stacked',s.total);set('packs',s.packs);
 set('time',Math.floor(s.time/60)+' мин '+Math.floor(s.time%60)+' с');set('stock2',s.input+' шт.');
 if(s.angles)s.angles.forEach((v,i)=>set('a'+i,v.toFixed(1)+'°'));
 for(const [id,num] of Object.entries({layer:s.top,stock:s.input,alum:s.left,layers:s.layers})){
  const p=$('#'+id);if(p){p.value=num;set(id+'N',num+'/'+p.max)}
 }
 if($('#events')){
  const t=s.log.map(([time,msg])=>'<tr><td>'+time+'</td><td>'+msg+'</td></tr>').join('');
  if($('#events').innerHTML!=='<tbody>'+t+'</tbody>')$('#events').innerHTML=t;
 }
 if($('#vacTrial'))$('#vacTrial').hidden=!s.carry;
 if($('#testTime')&&check)$('#testTime').value=check.t;
}
document.addEventListener('click',e=>{
 const button=e.target.closest('button');
 if(!button)return;
 if(button.dataset.width&&!s.active&&!step){
  s=new Line(+button.dataset.width);return paint();
 }
 if(button.dataset.speed){
  speed=+button.dataset.speed;
  panel.querySelectorAll('[data-speed]').forEach(b=>b.setAttribute('aria-pressed',String(+b.dataset.speed===speed)));
  return;
 }
 const {tab:next,cam,k,action}=button.dataset,a=k||action;
 if(next)return openTab(next);
 if(cam)return view.change(cam);
 if(!a)return;
 notice='';
 if(['robot','feed','stack'].includes(a))return view.change(a);
 if(a==='es'||a==='curtain'||a==='vacuum'){
  if(a==='vacuum'&&!s.carry)return;
  if(a==='es'&&s.faults.es==='active')s.clear('es');
  else if(a==='es'&&s.faults.es==='ack')s.faults.es='active';
  else s.alarm(a);
  if(check)check.pause=true;
  return openTab('al');
 }
 if(a.startsWith('clear-')){s.clear(a.slice(6));return paint()}
 if(a==='ack'){
  if(!Object.keys(s.faults).length&&(step===4||step===13&&sub===3))return advance();
  s.ack();if(Object.keys(s.faults).length){openTab('al');notice='Сначала устрани причину аварии.'}
  else {openTab('ov');notice=step?'Продолжи обучение.':'Квитирование выполнено. Для запуска нажми «Пуск».'}
 }else if(a==='stop'){
  s.stop();if(check)check.pause=true;
 }else if(Object.keys(s.faults).length)return openTab('al');
 else if(a==='start'){
  if(step){if(check)check.pause=false;return openTab('ov')}
  s.start();return openTab('ov');
 }else if(a==='lesson')return reset(true);
 else if(a==='reset')return reset();
 else if(a==='step')return advance();
 else if(a==='pauseCheck'&&check)check.pause=!check.pause;
 paint();
});
let last=performance.now(),display=0;
function frame(now){
 const dt=Math.max(0,Math.min(.16,(now-last)/1000));last=now;
 if(check&&!check.pause&&!s.blocked){
  check.t=clamp01(check.t+dt/3);
  const p=Math.sin(Math.PI*check.t)**2;
  s.tcp=lerp(home,check.target,p);
  if(step===12){
   const route=[home,[6.7,2.4,2.85],[8.35,2.05,4.72],check.target];
   const i=Math.min(2,Math.floor(p*3));
   s.tcp=lerp(route[i],route[i+1],p*3-i);
  }
  if(check.t===1){check=null;s.tcp=home.slice();nextStep()}
 }else if(s.running){
  let t=dt*speed;
  while(t>0&&s.running){s.tick(Math.min(t,.04),speed);t-=.04}
  if(!s.running)openTab('al');
 }
 view.draw(s,now);
 if(now-display>110){update();display=now}
 requestAnimationFrame(frame);
}
function clamp01(x){return Math.min(1,Math.max(0,x))}
paint();frame(last);$('#load').hidden=true;
