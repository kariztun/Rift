// Servers: uniform 4-column glowing fleet boxes, clickable 24h telemetry dock, host switches, backups, and exit pairing.
import {h,sv,ico,btn,ib,seg,toggle,card,small,head,kv,row,pillOf,part,live,tip,tb,menu,info,ask,toast,rate,bytes,dur,when,sum,onLeave} from './ui.js';
import {S,api,act,get,enc,tunnels,isUp,colOf,cityOf,hereName,reconnecting,newer,latest,behind,may,loadOverview,loadHosts,toastErr} from './store.js';
import {askTest,download,tokenBox} from './jobs.js';
import {unit} from './live.js';
import {viaOf,hostRate,hostRtt} from './map.js';
import {addServer,newTunnel} from './wizard.js';
import {cpuOf,hasHist,showProcs} from './hosts.js';
import {go,redraw} from './app.js';
import {t as tr} from './i18n.js';

const K=k=>'kharej/'+enc(k.host),city=k=>cityOf(k.host)||k.host,cur=k=>S.ov.kharej.find(x=>x.host===k.host)||k;
const parts=[['CPU',cpuOf],['Memory',r=>r.mem_pct],['Disk',r=>r.disk_pct]];
const why=(l,r)=>l==='CPU'?tb('CPU',cpuOf(r).toFixed(0)+' %',[{l:'Load, 1 min',v:(r.load1||0).toFixed(2)},{l:'Cores',v:r.cpus||'?'},r.rift_procs&&{l:'Tunnels use',v:(r.rift_cpu_pct||0).toFixed(1)+' %'}]):l==='Memory'?tb('Memory',r.mem_pct.toFixed(0)+' %',[r.rift_procs&&{l:'Tunnels use',v:(r.rift_mem_mb||0).toFixed(0)+' MB'},r.rift_procs&&{l:'Processes',v:r.rift_procs}]):tb('Disk',r.disk_pct.toFixed(0)+' %',[]);

export function hostBars(getFn){
  const b=h('div.hb');
  parts.forEach(([l,f])=>{
    const i=h('i'),t=h('div.trk',null,i),v=h('span.n');
    b.append(tip(h('span',null,l),()=>getFn()&&why(l,getFn())),t,v);
    live(()=>{const r=getFn();if(!r)return;const p=f(r)||0;i.style.width=p+'%';t.classList.toggle('hot',p>=90);v.textContent=p.toFixed(0)+' %'});
  });
  return b;
}

/* ---- versions ---- */
export const updateAll=()=>act('update-all',{title:'Update every server?',ok:'Update all',confirm:'Each exit server that runs an older version updates itself (its tunnels restart, and it rolls back by itself if the new version fails). Then this server updates and this page reconnects.'});
const updateHere=()=>act('update',{title:'Update this server?',ok:'Update',confirm:'Downloads the latest release, checks its signature, swaps the program and restarts the tunnels and this panel. Open connections drop for a few seconds.'});
const updateK=k=>act(K(k)+'/update',{title:'Update '+city(k)+'?',ok:'Update',confirm:'The exit server downloads the latest release, checks its signature and restarts its tunnels. It rolls back by itself if the new version fails.'}).then(r=>r&&toast(r.note||'Update started on '+city(k)));
const check=()=>act('update-check').then(r=>{if(!r)return;toast(newer(r.latest,r.here)?'Version '+r.latest+' is out':'Version '+r.latest+' is the newest, nothing to do');loadOverview()});

/* ---- backups ---- */
const askDown=(title,path,what)=>ask(title,{text:what+' Add a passphrase to encrypt the file (10 characters or more); without one it downloads as it is.',fields:[{k:'passphrase',label:'Passphrase, optional',type:'password',hint:'You need it again to restore the file. It is not stored anywhere.'}],ok:'Download'}).then(v=>v&&download(path,v));
async function restore(f){
  if(f.size>8*1024*1024)return toastErr('That file is too big for a settings backup.');
  const buf=new Uint8Array(await f.arrayBuffer());let bin='';for(let i=0;i<buf.length;i+=32768)bin+=String.fromCharCode.apply(null,buf.subarray(i,i+32768));
  const data=btoa(bin);let pass='';
  if(bin.startsWith('RIFTBK1')){const v=await ask('Encrypted backup',{fields:[{k:'p',label:'Passphrase',type:'password'}],ok:'Open'});if(!v)return;pass=v.p}
  const r=await api('restore/preview',{method:'POST',body:{data,passphrase:pass}}).catch(()=>null);
  if(!r||!r.ok)return toastErr((r&&r.j.error)||'Not a backup of this server.');
  const F=r.j.files,ch=F.filter(x=>x.status!=='same'),W={new:'new',changed:'changed',same:'same',secret:'key changes'};
  const body=h('div.rst',null,h('p.mut',null,ch.length?ch.length+' of '+F.length+' files would change. Keys and tokens are compared but not shown.':'Nothing would change: the backup matches this server.'),F.map(x=>h('details',ch.length<=3&&(x.status==='changed'||x.status==='new')?{open:true}:null,h('summary',null,h('span.tag.'+x.status,null,W[x.status]),h('span.m',null,x.file)),x.diff&&x.diff.length?h('div.log',null,x.diff.filter(l=>l.op!==' '||x.diff.length<=30).map(l=>h('div.'+(l.op==='+'?'a':l.op==='-'?'r':'c'),null,l.op+' '+l.text))):null)),r.j.kept.length?h('p.hint',null,'Not in the backup, left as they are: '+r.j.kept.join(', ')):null);
  const v=await ask('Restore '+f.name,{body,full:true,twofa:S.ov.twofa,danger:true,ok:'Restore',wide:true});
  if(v)act('restore',{body:{data,passphrase:pass,password:v.password,code:v.code}});
}

/* ---- switches & backups dock cards ---- */
const srvTool=(op,title,confirm,ok)=>act('server-tool',{body:{op},title,confirm,ok:ok||'Go ahead'}).then(r=>{if(r)setTimeout(loadOverview,3000);return r});
const engine=on=>srvTool(on?'daemon-on':'daemon-off',on?'Run every tunnel in one process?':'Give every tunnel its own service?',(on?'It uses far less memory. ':'A crash then touches one tunnel only, at the price of more memory. ')+'Open connections drop for a few seconds'+(on?', and it goes back by itself if the start fails.':'.'),'Switch').then(r=>!!r);

function switchesDock(){
  const o=S.ov.host,kh=o.role==='kharej';
  const curRole=kh?'kharej':'iran';
  const roleDesc=o.role_auto?tr('roleAutoDetected'):tr('serverRoleDesc');
  return h('section.glass.dock-card',null,
    h('div.c-head',null,h('span.c-title',null,tr('serverSwitches'))),
    h('div.sw-list',null,
      h('div.sw-row',null,
        h('div.sw-meta',null,h('b',null,tr('serverRoleTitle')),h('span',null,roleDesc)),
        seg([['iran',tr('fleetEntry')],['kharej',tr('fleetExit')]],curRole,async v=>{
          if(v===o.role)return;
          const r=await act('settings/role',{method:'PUT',body:{role:v}});
          if(r){toast(v==='kharej'?tr('roleSetExit'):tr('roleSetEntry'));await loadOverview();redraw(true)}
        },tr('serverRoleTitle'))),
      o.daemon_stale&&h('div.sw-row',null,
        h('div.sw-meta',null,h('b',null,tr('restartEngineTitle')),h('span',null,tr('restartEngineDesc'))),
        btn(tr('restart'),'pri btn-sm',()=>srvTool('daemon-restart','Restart the engine?','All tunnels load the new version. Open connections drop for a few seconds.','Restart'))),
      o.engine_mode&&h('div.sw-row',null,
        h('div.sw-meta',null,h('b',null,tr('singleEngineTitle')),h('span',null,tr('singleEngineDesc'))),
        toggle(tr('singleEngineTitle'),o.engine_mode==='single',engine)),
      h('div.sw-row',null,
        h('div.sw-meta',null,h('b',null,tr('fastNetTitle')),h('span',null,tr('fastNetDesc'))),
        h('div',{css:{display:'flex',gap:'5px'}},
          btn(tr('turnOn'),'btn-sm',()=>srvTool('boost','Turn on fast network mode?','Sets BBR, 64 MB socket buffers and FQ on this server. Safe to run again.','Turn on')),
          btn(tr('undoBtn'),'btn-sm',()=>srvTool('boost-undo','Undo fast network mode?','The system settings go back to what they were before.','Undo')))),
      !kh&&h('div.sw-row',null,
        h('div.sw-meta',null,h('b',null,tr('iranOnlyTitle')),h('span',null,tr('iranOnlyDesc'))),
        h('div',{css:{display:'flex',gap:'5px'}},
          btn(tr('turnOn'),'btn-sm',()=>srvTool('fw-on','Allow only Iranian addresses?','Only Iranian addresses may connect to the user ports of this server.','Turn on')),
          btn(tr('allowAll'),'btn-sm',()=>srvTool('fw-off','Allow every address?','The Iran-only rule is taken off the user ports.','Allow all')))),
      !kh&&h('div.sw-row',null,
        h('div.sw-meta',null,h('b',null,tr('nightlyOptTitle')),h('span',null,tr('nightlyOptDesc'))),
        btn(tr('runNow'),'btn-sm',()=>srvTool('optimize','Check the automatic tunnels now?','Every automatic tunnel is tested again and switches where a carrier is clearly better.','Run now')))));
}

function backupsDock(){
  const box=h('div.bk-list');
  const pick=h('input',{type:'file',hidden:true,accept:'.gz,.tgz,.wbk,application/gzip',onchange:()=>{if(pick.files[0])restore(pick.files[0]);pick.value=''}});
  const load=()=>get('backups').then(j=>{
    const L=(j&&j.backups)||[];
    box.replaceChildren(...(L.length?L.slice(0,4).map(x=>h('div.bk-row',null,
      h('div',null,h('b',null,when(x.t)),h('span.mono',null,(x.auto?tr('scheduledTag'):/^restore-/.test(x.name)?tr('uploadedTag'):tr('manualTag'))+' · '+bytes(x.size))),
      h('div',{css:{display:'flex',gap:'2px'}},
        ib('down','Download backup',()=>askDown('Download this backup','backups/'+enc(x.name)+'/download','It holds every tunnel key of this server.')),
        ib('trash','Delete backup',()=>act('backups/'+enc(x.name)+'/delete',{confirm:'The file is removed from this server.',danger:true,title:'Delete this backup?',ok:'Delete'}).then(r=>r&&load()))))):[h('p.mut.sm13',null,tr('noBackupsYet'))]));
  });
  load();
  const c=h('section.glass.dock-card.drop',null,
    h('div.c-head',null,h('span.c-title',null,tr('backupsTitle'),' ',h('span.dim',null,tr('backupsSub'))),
      btn(tr('backupNow'),'btn-sm',()=>act('backups').then(r=>r&&setTimeout(load,1500)),'box')),
    box,
    h('div.bk-acts',null,
      btn(tr('restoreFile'),'btn-sm',()=>pick.click(),'up'),
      btn(tr('scheduleBtn'),'btn-sm',()=>go('settings/schedules')),
      h('span.dim',{css:{'font-size':'10.5px'}},tr('dropHint'))),
    pick);
  c.addEventListener('dragover',e=>{e.preventDefault();c.classList.add('over')});
  c.addEventListener('dragleave',e=>!c.contains(e.relatedTarget)&&c.classList.remove('over'));
  c.addEventListener('drop',e=>{e.preventDefault();c.classList.remove('over');if(e.dataTransfer.files[0])restore(e.dataTransfer.files[0])});
  return c;
}

/* ---- exit server helpers ---- */
async function keyRotate(k,t){
  const r=await act(K(k)+'/keyrotate',{body:{name:t.name},title:'New key for '+t.name+'?',danger:true,ok:'Change the key',confirm:'The exit server makes a new key and restarts '+t.name+'. Its other half here switches by itself.'});
  if(!r)return;toast(r.local?r.local+' here uses the new key':'The exit server has the new key.');
  if(r.warning)toastErr(r.warning);if(r.token&&!r.local)info('New token for '+t.name,tokenBox(r.token));
}
const kDelete=(k,t)=>act(K(k)+'/delete',{full:true,danger:true,title:'Delete '+t.name+' on '+city(k)+'?',ok:'Delete',confirm:'The tunnel, its key and its settings are deleted on the exit server.',fields:[{k:'confirm',label:'Type '+t.name+' to confirm'}],body:{name:t.name}}).then(r=>{if(r){toast(t.name+' is deleted on '+city(k));loadOverview()}return r});
const kUnit=(k,t,a)=>act(K(k)+'/unit',{body:{name:t.name,action:a},confirm:a==='stop'?'Its users lose their connections until you start it again.':null,title:'Stop '+t.name+' on '+city(k)+'?',danger:a==='stop',ok:'Stop it'}).then(r=>{if(r){toast(t.name+(a==='stop'?' stopped':a==='start'?' started':' restarted')+' on '+city(k));loadOverview()}});
const fold=(t,x)=>h('details.mo',null,h('summary',null,t),h('div.log',null,x));
async function kStatus(k){
  const r=await api(K(k)+'/status').catch(()=>null);if(!r||!r.ok)return toastErr((r&&r.j.error)||'Could not read the state of '+city(k)+'.');
  const j=r.j,u=j.update,p=j.prev||{},U=j.units||[],PH={applied:['up','Installed'],started:['slow','Updating'],rolled_back:['slow','Rolled back'],failed:['down','Failed']};
  info(city(k)+', in detail',h('div',null,u&&h('div.win.sm',null,h('div',null,h('span.mut',null,'Last update'),h('b.n',null,(u.from||'?')+' → '+(u.to||'latest')),h('span.mut.sm13',null,(u.ts?when(u.ts):'')+(u.detail?', '+u.detail:''))),pillOf(...(PH[u.phase]||['off',u.phase||'?']))),h('div.two.kvs',null,h('div',null,kv('Version',j.ver||k.version||'–'),kv('System',[j.goos,j.arch].filter(Boolean).join(' ')||'–'),kv('Runs as',j.daemon?'one process':'separate services'),kv('Waiting to install',j.staged&&j.staged.bytes?bytes(j.staged.bytes):'nothing')),h('div',null,kv('Can go back to',p.present?p.ver||'yes':'nothing saved'),p.present&&kv('Saved',p.mtime?when(p.mtime):'–'),kv('Program',h('span.m',null,j.bin||'–')),kv('Settings',h('span.m',null,j.conf||'–')))),U.length?h('div.blk2',null,h('span.fl',null,'Services, '+U.filter(x=>x.active).length+' of '+U.length+' running'),h('div.chips.plain',null,U.map(x=>h('span',null,h('i.d',{css:{color:x.active?'var(--green)':'var(--dim)'}}),x.name)))):null,fold('Raw answer',JSON.stringify(j,null,2))),{wide:true});
}
const CODE={1:'bad request',2:'denied',3:'expired',4:'rate limited',5:'unknown command',6:'not found',7:'internal error',8:'too large',9:'not paired',10:'name taken',11:'port busy',12:'carrier not supported',13:'port protected'};
function parseAudit(j){
  let a=[],b=[];(j.logs||[]).forEach(s=>{try{const o=typeof s==='string'?JSON.parse(s):s;if(o.src==='audit')a=o.entries||[];else if(o.src==='journal')b=o.entries||[]}catch(e){}});if(!a.length&&Array.isArray(j.entries))a=j.entries;
  const A=a.map(l=>{const m=/^(\S+)\s+(\S+)(?:\s+(.*))?$/.exec(String(l).trim());if(!m)return{t:0,x:String(l),ok:true};const v={};(m[3]||'').split(/\s+/).forEach(q=>{const i=q.indexOf('=');if(i>0)v[q.slice(0,i)]=q.slice(i+1)});const c=+(v.code||0);return m[2]==='scepter_cmd'&&v.cmd?{t:Date.parse(m[1])/1000||0,x:v.cmd,ok:!c,c,hb:/^scepter\.(ping|hello)$/.test(v.cmd)}:{t:Date.parse(m[1])/1000||0,x:m[2].replace(/_/g,' '),s:m[3],ok:true}}).reverse();
  const B=b.map(l=>{try{const o=typeof l==='string'?JSON.parse(l):l,r=o.resp||{},c=+(r.code||0);return{t:o.ts||0,x:o.cmd||'change',ok:r.ok!==false&&!c,c,s:r.err}}catch(e){return{t:0,x:String(l),ok:true}}}).reverse();
  return{A,B,raw:[...a,...b.map(x=>typeof x==='string'?x:JSON.stringify(x))].join('\n')||'(empty)'};
}
async function kAudit(k){
  const r=await api(K(k)+'/audit').catch(()=>null);if(!r||!r.ok)return toastErr((r&&r.j.error)||'Could not read the log of '+city(k)+'.');
  const D=parseAudit(r.j),L=h('div.evl'),n=h('span.mut.n.sm13');let tab='b',hb=false;
  const put=()=>{const s=tab==='a'?D.A.filter(x=>hb||!x.hb):D.B,hid=tab==='a'&&!hb?D.A.filter(x=>x.hb).length:0;n.textContent=s.length+(hid?', '+hid+' pings hidden':'');L.replaceChildren(...(s.length?s.slice(0,200).map(x=>h('div.kv',null,h('span.fg',null,h('span.m',null,x.x),x.s?h('span.dim',null,'  '+x.s):null),h('span.n'+(x.ok?'.mut':'.badt'),null,(x.ok?'':(CODE[x.c]||'code '+x.c)+', ')+(x.t?when(x.t):'')))):[h('p.mut.pe',null,'Nothing here.')]))};put();
  info('What happened on '+city(k),h('div',null,h('div.flr.mb',null,h('div.dock-tabs',null,h('button.dock-tab.on',{type:'button',onclick:()=>{tab='b';put()}},'Changes'),h('button.dock-tab',{type:'button',onclick:()=>{tab='a';put()}},'Requests')),n,h('label.tgl',null,'Pings',toggle('Show pings',false,v=>{hb=v;tab==='a'&&put()}))),L,fold('Raw log',D.raw)),{wide:true});
}
const removeK=k=>act(K(k)+'/remove',{full:true,danger:true,ok:'Remove',title:'Remove '+city(k)+'?',confirm:'The pairing with '+k.host+' is deleted. Your tunnels to it keep running; add it again with its pairing token.'}).then(r=>r&&setTimeout(loadOverview,1500));
const kEngine=k=>{const on=k.res.engine_mode!=='single';return act(K(k)+'/daemon',{body:{mode:on?'single':'per-unit'},title:(on?'Run every tunnel on ':'Separate the tunnels on ')+city(k)+(on?' in one process?':'?'),ok:'Switch',confirm:'Open connections drop for a few seconds.'}).then(r=>r&&toast(r.note||'The switch has started'))};
const kMenu=(b,k)=>menu(b,[k.online&&may(k,'manage')&&['list','What happened there',()=>kAudit(k)],k.online&&may(k,'manage')&&['server','Version and services',()=>kStatus(k)],k.online&&may(k,'manage')&&['key','New pairing key',()=>act(K(k)+'/pair-rotate',{title:'New pairing key for '+city(k)+'?',ok:'Make a new key',confirm:'The old one keeps working for 5 minutes.'}).then(r=>r&&toast('The pairing key is changed'))],k.online&&may(k,'full')&&k.res&&k.res.engine_mode&&['stack',k.res.engine_mode==='single'?'Give each tunnel its own service':'Run all tunnels in one process',()=>kEngine(k)],k.online&&may(k,'create')&&S.ov.host.role!=='kharej'&&['plus','New tunnel here',()=>newTunnel({via:k.host})],k.link&&null,k.link&&['trash','Remove this server',()=>removeK(k),1]].filter(x=>x!==false&&x!==undefined&&x!==''));
const allOn=k=>{const L=(cur(k).tunnels||[]).filter(t=>t.state==='active');return ask('Restart every tunnel on '+city(k)+'?',{text:'Open connections drop for a few seconds.',ok:'Restart'}).then(async v=>{if(!v)return;let bad=0;for(const t of L){const r=await api(K(k)+'/unit',{method:'POST',body:{name:t.name,action:'restart'}}).catch(()=>null);if(!r||!r.ok)bad++}bad?toastErr(bad+' of '+L.length+' did not restart.'):toast(L.length+' tunnels restarted on '+city(k));loadOverview()})};

/* ---- SVG radial resource ring ---- */
function radialRing(pct,label,sub,color){
  const R=23,C=2*Math.PI*R,p=Math.max(0,Math.min(100,Number(pct)||0)),off=C*(1-p/100);
  const stroke=p>=90?'var(--red)':p>=75?'var(--amber)':color;
  const svg=sv('svg',{viewBox:'0 0 60 60',class:'ring-svg',direction:'ltr','aria-hidden':'true'},
    sv('circle',{cx:30,cy:30,r:R,fill:'none',stroke:'var(--track)','stroke-width':'5'}),
    sv('circle',{cx:30,cy:30,r:R,fill:'none',stroke:stroke,'stroke-width':'5','stroke-linecap':'round','stroke-dasharray':C.toFixed(1),'stroke-dashoffset':off.toFixed(1),transform:'rotate(-90 30 30)'}),
    sv('text',{x:30,y:34,'text-anchor':'middle',fill:'var(--fg)','font-size':'12.5','font-weight':'600','font-family':'var(--font-mono)'},pct==null?'–':Math.round(p)+'%'));
  return h('div.ring-cell',null,svg,h('span.ring-lbl',null,label),h('span.ring-sub.mono',null,sub||''));
}

/* ---- 4-column fleet box (shared builder for Entry & Exits) ---- */
let selHost='here',telMetric='cpu';

function hereBox(selected,onPick){
  const o=S.ov.host,L=latest(),old=L&&newer(L,o.version);
  const cpu=cpuOf(o),mem=o.mem_pct||0,dsk=o.disk_pct||0;
  const memSub=o.mem_mb?`${(o.mem_mb*mem/102400).toFixed(1)}G`:'';
  const cpuSub=o.cpus?`${o.cpus}c`:'';
  const roleTag=o.role==='kharej'?tr('fleetExit'):o.role==='iran'?tr('fleetEntry'):o.role==='mixed'?tr('fleetMixed'):tr('fleetAuto');
  const iso=(S.ov.geo&&o.ip&&S.ov.geo[o.ip]&&S.ov.geo[o.ip].cc)||(o.role==='kharej'?'EX':o.role==='iran'?'IR':'--');
  const spEl=h('b.mono'),cnEl=h('b.mono'),upEl=h('b.mono');
  live(()=>{
    const x=S.ov.host;
    spEl.textContent=rate(sum(tunnels(),t=>(S.live[t.name]||{}).down||0)+(sum(tunnels(),t=>(S.live[t.name]||{}).up||0)))+' MB/s';
    cnEl.textContent=String(sum(tunnels(),t=>(S.live[t.name]||{}).conns||0));
    upEl.textContent=dur(x.uptime_s);
  });
  const ts=tunnels();
  return h('article.srv-box'+(selected?'.selected':'')+(old?'.warn':''),{
    css:{'--srv-accent':'var(--violet)','--srv-glow':'rgba(139,124,255,0.28)'},
    onclick:e=>{if(!e.target.closest('button'))onPick()}},
    h('div.srv-box-top',null,
      h('div.srv-role-row',null,h('span.srv-role-tag',null,roleTag),h('span.srv-iso.mono',null,iso)),
      pillOf('up',tr('online'))),
    h('div.srv-identity',null,
      h('div.srv-city.ltr',null,hereName()),
      h('div.srv-meta-line',null,
        h('span.mono',null,o.ip||o.name||'local'),
        h('span.ver.mono',null,'v'+(o.version||'1.0.0')))),
    h('div.srv-rings',null,
      radialRing(cpu,tr('cpuLabel'),cpuSub,'var(--violet-hi)'),
      radialRing(mem,tr('memLabel'),memSub,'var(--emerald)'),
      radialRing(dsk,tr('diskLabel'),'','var(--sky)')),
    h('div.srv-subbox',null,
      o.engine_mode&&h('div.srv-stat-row',null,h('span',null,tr('engineMode')),h('b',null,o.engine_mode==='single'?tr('singleProc'):tr('perUnitProc'))),
      h('div.srv-stat-row',null,h('span',null,tr('throughputLabel')),spEl),
      h('div.srv-stat-row',null,h('span',null,tr('connsLabel')),cnEl),
      h('div.srv-stat-row',null,h('span',null,'Uptime'),upEl),
      ts.length>0&&h('div.srv-links',null,ts.slice(0,4).map(t=>
        h('button.srv-link-pill.ltr',{type:'button',onclick:e=>{e.stopPropagation();go('tunnels/'+t.name)}},
          h('i',{css:{background:isUp(t)?colOf(t.name):'var(--red)'}}),t.name)))),
    h('div.srv-acts',null,
      old?btn(tr('updateBtn'),'pri btn-sm',updateHere,'down'):btn(tr('procsBtn'),'btn-sm',()=>showProcs(hereName(),'procs'),'list'),
      btn(tr('backupBtn'),'btn-sm',()=>act('backups').then(r=>r&&setTimeout(redraw,1500)),'box'),
      btn(tr('restartAll'),'btn-sm',()=>act('bulk',{body:{action:'restart'},title:'Restart every tunnel?',confirm:'Open connections drop for a few seconds.',ok:'Restart'}),'restart'),
      h('button.btn-more',{type:'button','aria-label':'More for '+hereName(),onclick:e=>{e.stopPropagation();menu(e.currentTarget,[o.engine_mode==='single'&&['restart','Reload the settings files',()=>srvTool('daemon-reload','Reload the settings files?','Running tunnels stay connected.','Reload')],['list',tr('procsBtn'),()=>showProcs(hereName(),'procs')],['down','Install latest release',updateHere],['pulse','Activity',()=>go('activity')]].filter(Boolean))}},ico('more'))));
}

function exitBox(k,selected,onPick){
  const re=reconnecting(k),L=latest(),old=k.version&&L&&newer(L,k.version),ok=k.online&&k.res;
  const cpu=ok?cpuOf(k.res):null,mem=ok?k.res.mem_pct:null,dsk=ok?k.res.disk_pct:null;
  const memSub=ok&&k.res.mem_mb?`${(k.res.mem_mb*mem/102400).toFixed(1)}G`:'';
  const cc=(S.ov.geo&&S.ov.geo[k.host]&&S.ov.geo[k.host].cc)||'EX';
  const spEl=h('b.mono'),rtEl=h('b.mono');
  live(()=>{const x=cur(k);spEl.textContent=rate(hostRate(x))+' MB/s';const r=hostRtt(x);rtEl.textContent=r?r.toFixed(0)+' ms':'–'});
  const via=viaOf(k),stateCls=!k.online?re?'.warn':'.down':old?'.warn':'';
  const accent=!k.online?re?'#f59e0b':'#f43f5e':old?'#f59e0b':'#34d399';
  const glow=!k.online?re?'rgba(245,158,11,0.22)':'rgba(244,63,94,0.24)':old?'rgba(245,158,11,0.22)':'rgba(52,211,153,0.22)';
  return h('article.srv-box'+(selected?'.selected':'')+stateCls,{
    css:{'--srv-accent':accent,'--srv-glow':glow},
    onclick:e=>{if(!e.target.closest('button'))onPick()}},
    h('div.srv-box-top',null,
      h('div.srv-role-row',null,h('span.srv-role-tag',null,tr('fleetExit')),h('span.srv-iso.mono',null,cc)),
      pillOf(k.online?'up':re?'slow':'down',k.online?tr('online'):re?tr('reconnecting'):tr('unreachable'))),
    h('div.srv-identity',null,
      h('div.srv-city.ltr',null,city(k)),
      h('div.srv-meta-line',null,
        h('span.mono',null,k.host),
        h('span.ver.mono',null,k.version?'v'+k.version:'–'))),
    h('div.srv-rings',null,
      radialRing(cpu,tr('cpuLabel'),ok&&k.res.cpus?k.res.cpus+'c':'','var(--violet-hi)'),
      radialRing(mem,tr('memLabel'),memSub,'var(--emerald)'),
      radialRing(dsk,tr('diskLabel'),'','var(--sky)')),
    h('div.srv-subbox',null,
      ok&&k.res.engine_mode&&h('div.srv-stat-row',null,h('span',null,tr('engineMode')),h('b',null,k.res.engine_mode==='single'?tr('singleProc'):tr('perUnitProc'))),
      h('div.srv-stat-row',null,h('span',null,tr('throughputLabel')),spEl),
      h('div.srv-stat-row',null,h('span',null,tr('latencyLabel')),rtEl),
      !ok&&h('div.srv-stat-row',null,h('span.badt',null,re?tr('reconnecting'):(k.error||tr('unreachable')).slice(0,36))),
      via.length>0&&h('div.srv-links',null,via.slice(0,4).map(t=>
        h('button.srv-link-pill.ltr',{type:'button',onclick:e=>{e.stopPropagation();go('tunnels/'+t.name)}},
          h('i',{css:{background:isUp(t)?colOf(t.name):'var(--red)'}}),t.name)))),
    h('div.srv-acts',null,
      k.online&&old&&may(k,'full')?btn(tr('updateBtn'),'pri btn-sm',()=>updateK(k),'down'):btn(tr('procsBtn'),'btn-sm',()=>ok&&may(k,'manage')?showProcs(city(k),K(k)+'/procs'):kStatus(k),'list'),
      btn(tr('backupBtn'),'btn-sm',()=>k.online&&may(k,'full')?askDown('Back up '+city(k),K(k)+'/backup','It holds every tunnel key of that server.'):toastErr('Cannot back up while offline'),'box'),
      btn(tr('openBtn'),'btn-sm',()=>k.online&&may(k,'manage')?kStatus(k):kAudit(k),'server'),
      h('button.btn-more',{type:'button','aria-label':'More for '+city(k),onclick:e=>{e.stopPropagation();kMenu(e.currentTarget,k)}},ico('more'))));
}

/* ---- 24h Telemetry SVG dock ---- */
function telemetryDock(key,label){
  const colIdx={cpu:1,mem:2,disk:4,net:5}[telMetric]||1;
  const colStroke={cpu:'var(--violet-hi)',mem:'var(--emerald)',disk:'var(--sky)',net:'var(--lime)'}[telMetric]||'var(--violet-hi)';
  const J=S.hosts[24]||{},rows=(J.hosts||{})[key]||[];
  const W=520,H=152,PL=38,PR=12,PT=14,PB=22,iw=W-PL-PR,ih=H-PT-PB;
  const tabs=h('div.dock-tabs',{role:'group','aria-label':'Telemetry metric'},
    [['cpu',tr('cpuLabel')],['mem',tr('memLabel')],['disk',tr('diskLabel')],['net',tr('netLabel')]].map(([k,l])=>
      h('button.dock-tab'+(telMetric===k?'.on':''),{type:'button','aria-pressed':telMetric===k,onclick:()=>{telMetric=k;redraw(true)}},l)));

  const valid=rows.filter(r=>r[colIdx]>=0);
  const foot=h('div',{css:{display:'flex',gap:'16px','font-size':'11.5px',color:'var(--fg-2)','flex-wrap':'wrap'}});
  let body;
  if(valid.length<2){
    body=h('div',{css:{'min-height':'152px',display:'grid','place-items':'center','text-align':'center',padding:'12px',background:'var(--well)','border-radius':'13px',border:'1px dashed var(--border)'}},
      h('p.mut.sm13',null,tr('collectingSamples')));
  }else{
    const vals=valid.map(r=>telMetric==='net'?r[5]/1048576:r[colIdx]);
    const vals2=telMetric==='net'?valid.map(r=>Math.max(0,(r[6]||0)/1048576)):[];
    const peak=telMetric==='net'?Math.max(1,...vals,...vals2)*1.15:100;
    const pts=vals.map((v,i)=>[PL+i/(vals.length-1)*iw,PT+ih-(Math.max(0,v)/peak)*ih]);
    const line=pts.map((p,i)=>(i?'L':'M')+p[0].toFixed(1)+' '+p[1].toFixed(1)).join(' ');
    const area=line+` L${pts[pts.length-1][0].toFixed(1)} ${(PT+ih).toFixed(1)} L${PL} ${(PT+ih).toFixed(1)} Z`;
    const gId='thg-'+Math.abs([...(key+telMetric)].reduce((a,c)=>((a<<5)-a)+c.charCodeAt(0),0));
    const defs=sv('defs',null,sv('linearGradient',{id:gId,x1:0,y1:0,x2:0,y2:1},sv('stop',{offset:'0%','stop-color':colStroke,'stop-opacity':'0.34'}),sv('stop',{offset:'100%','stop-color':colStroke,'stop-opacity':'0.01'})));
    const grid=sv('g');
    [0,.5,1].forEach(f=>{const y=PT+ih*f;grid.append(sv('line',{x1:PL,y1:y,x2:W-PR,y2:y,stroke:'var(--line)','stroke-dasharray':f===1?null:'2 4'}))});
    const yTop=sv('text',{x:PL-6,y:PT+4,'text-anchor':'end',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},telMetric==='net'?peak.toFixed(1):'100%');
    const yMid=sv('text',{x:PL-6,y:PT+ih/2+3,'text-anchor':'end',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},telMetric==='net'?(peak/2).toFixed(1):'50%');
    const yBot=sv('text',{x:PL-6,y:PT+ih+3,'text-anchor':'end',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},'0');
    const t0=valid[0][0],t1=valid[valid.length-1][0];
    const ax=sv('g',null,
      sv('text',{x:PL,y:H-4,'text-anchor':'start',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},new Date(t0*1000).toLocaleTimeString('en-GB',{hour:'2-digit',minute:'2-digit'})),
      sv('text',{x:W-PR,y:H-4,'text-anchor':'end',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},new Date(t1*1000).toLocaleTimeString('en-GB',{hour:'2-digit',minute:'2-digit'})));
    const line2=vals2.length?sv('path',{fill:'none',stroke:'#38bdf8','stroke-width':'1.6','stroke-dasharray':'3 3',d:vals2.map((v,i)=>(i?'L':'M')+(PL+i/(vals2.length-1)*iw).toFixed(1)+' '+(PT+ih-(Math.max(0,v)/peak)*ih).toFixed(1)).join(' ')}):null;
    body=sv('svg',{viewBox:`0 0 ${W} ${H}`,class:'srv-tel-svg',direction:'ltr',role:'img','aria-label':tr('telemetry24h')},
      defs,grid,yTop,yMid,yBot,ax,sv('path',{d:area,fill:`url(#${gId})`}),line2,sv('path',{d:line,fill:'none',stroke:colStroke,'stroke-width':'2.2','stroke-linecap':'round','stroke-linejoin':'round'}));
    const avg=vals.reduce((a,b)=>a+b,0)/vals.length,hi=Math.max(...vals),lo=Math.min(...vals);
    const fmt=v=>telMetric==='net'?v.toFixed(1)+' MB/s':v.toFixed(v<10?1:0)+'%';
    foot.append(h('span',null,tr('avgLabel')+' ',h('b.mono',null,fmt(avg))),h('span',null,tr('peakLabel')+' ',h('b.mono',null,fmt(hi))),h('span',null,tr('lowestLabel')+' ',h('b.mono',null,fmt(lo))));
  }
  const iv=setInterval(()=>loadHosts(24),15000);onLeave(()=>clearInterval(iv));
  return h('section.glass.dock-card',null,
    h('div.c-head',null,h('span.c-title',null,tr('telemetry24h'),' · ',h('span.ltr',null,label)),tabs),
    body,foot);
}

/* ---- quick actions exported for Ctrl+K ---- */
export const quickHere=()=>{const o=S.ov.host,kh=o.role==='kharej',B=behind(),T=tunnels(),n=T.length;return[kh?['key','Pairing token','for the entry server',()=>go('servers')]:['plus',tr('newTunnel'),'to an exit server',()=>newTunnel()],['restart',tr('restartAll'),n+(n===1?' tunnel':' tunnels'),()=>act('bulk',{body:{action:'restart'},title:'Restart every tunnel?',confirm:'Open connections drop for a few seconds.',ok:'Restart'}),!n],['list',tr('procsBtn'),'what uses the server',()=>showProcs(hereName(),'procs')],['box',tr('backupBtn'),'settings and keys',()=>act('backups')],['down',B.length>1?tr('updateAllBtn'):tr('updateBtn'),B.length?latest()+' is out':'everything is current',()=>B.length?updateAll():check()],kh?['bolt',tr('fastNetTitle'),'BBR and big buffers',()=>srvTool('boost','Turn on fast network mode?','Sets BBR, 64 MB socket buffers and FQ on this server. Safe to run again.','Turn on')]:['server',tr('addExitServer'),'with a pairing token',addServer],['pulse',tr('activity'),'alerts and events',()=>go('activity')],['gear',tr('settings'),'of this panel',()=>go('settings')]]};
export const quickExit=k=>{const on=k.online,old=k.version&&latest()&&newer(latest(),k.version),n=(k.tunnels||[]).length;if(!on)return[['server',tr('openBtn'),'its card and history',()=>go('servers')],...viaOf(k).slice(0,1).flatMap(t=>[['route',t.name,'your tunnel to it',()=>go('tunnels/'+t.name)],['swap',tr('testCarriers'),'find a way back to it',()=>askTest(t.name)],[t.active?'restart':'play',(t.active?'Restart ':'Start ')+t.name,'the link to it',()=>unit(t.name,t.active?'restart':'start')]])];return[may(k,'create')&&['plus',tr('newTunnel'),'to '+city(k),()=>newTunnel({via:k.host})],may(k,'manage')&&['restart',tr('restartAll'),n+(n===1?' tunnel':' tunnels')+' there',()=>allOn(k),!n],may(k,'manage')&&['list',tr('procsBtn'),'what uses it',()=>showProcs(city(k),K(k)+'/procs')],may(k,'full')&&['box',tr('backupBtn'),'its settings and keys',()=>askDown('Back up '+city(k),K(k)+'/backup','It holds every tunnel key of that server.')],may(k,'full')&&['down',tr('updateBtn'),old?latest()+' is out':'it is current',()=>updateK(k),!old],may(k,'manage')&&['pulse','What happened','its own log',()=>kAudit(k)],may(k,'manage')&&['gear','Version, services',k.version||'',()=>kStatus(k)],['server',tr('openBtn'),'its card and history',()=>go('servers')]].filter(Boolean)};

/* ---- exit-only pairing card ---- */
const linked=()=>h('div.plist',null,tunnels().map(t=>{const v=h('span.n'),dot=h('i.d');live(()=>{const l=S.live[t.name]||{};dot.style.color=isUp(t)?colOf(t.name):'var(--dim)';v.textContent=!t.active?'stopped':!isUp(t)?'no link':rate((l.down||0)+(l.up||0))+' MB/s, '+(l.conns||0)+' connections'});return h('button.plr',{type:'button',onclick:()=>go('tunnels/'+t.name)},dot,h('b',null,t.name),h('span.mut',null,t.carrier),v)}));
const steps=()=>h('ol.pstep',null,[['Get the token here','Show it as text or as a QR code'],['Open the panel of the entry server','Servers, then Add an exit server'],['Paste the token there','Both servers link up in a few seconds']].map(([x,y])=>h('li',null,h('div',null,h('b',null,x),h('p.mut',null,y)))));
export function pairCard(cls){
  const st=h('span'),box=h('div'),c=card(cls+'.pairc',tr('pairingTitle'),st,h('p.mut',null,'The entry server adds this one with a pairing token. Tunnels are then made there, on both servers at once.'),box);
  const load=()=>get('pairing').then(p=>{if(!p)return box.replaceChildren(h('p.badt',null,'The pairing state could not be read.'));const on=/^paired/.test(p.state||'');st.replaceChildren(pillOf(!p.made?'off':on?'up':'slow',!p.made?'Not set up':on?'Paired':'Waiting'));
    box.replaceChildren(h('div.plink',{'aria-hidden':'true'},h('i'),h('div.ln'+(on?'':'.off')),h('i')),p.state?h('p.mut.sm13',null,p.state):'',cls==='c12'?on?linked():steps():'',h('div.wb.end',null,!p.made?btn('Make the pairing token','pri',()=>act('pairing',{body:{action:'make'},title:'Make the pairing token?',ok:'Make it',confirm:'Opens the hidden pairing link on this server, a minute at most.'}).then(r=>r&&setTimeout(load,4000)),'key'):[btn('Show the token','pri',async()=>{const x=await act('pairing',{body:{action:'show'},title:'Show the pairing token'});if(x)info('Pairing token',h('div',null,h('p.mut.mb',null,'Paste it only into your own entry server, under Servers, Add exit server.'),tokenBox(x.token,x.svg)))},'eye'),btn('Make a new one','',()=>act('pairing',{body:{action:'rotate'},danger:true,ok:'Make a new token',title:'New pairing token?',confirm:'The old token stops working.'}).then(r=>r&&setTimeout(load,4000)))]))});
  load();return c;
}

/* ---- main page ---- */
export function serversPage(){
  const X=S.ov.kharej,o=S.ov.host,kh=o.role==='kharej',B=behind(),L=latest();
  if(selHost!=='here'&&!X.some(k=>k.host===selHost))selHost='here';
  const onlineN=(1)+X.filter(k=>k.online).length;
  const totalN=1+X.length;
  const selObj=selHost==='here'?null:X.find(k=>k.host===selHost);
  const selLabel=selObj?city(selObj):hereName();
  const up=tunnels().map(t=>[t.name,isUp(t)]);
  const kK=k=>[k.host,k.online,reconnecting(k),k.version,L,k.caps,k.via,(k.tunnels||[]).length,Math.round(k.res?cpuOf(k.res):0),Math.round(k.res?k.res.mem_pct||0:0),Math.round(k.res?k.res.disk_pct||0:0),hasHist(k.host),selHost===k.host];

  const chips=h('div.fleet-chips',null,
    h('span.fleet-chip',null,tr('online'),': ',h('b.mono',null,onlineN+'/'+totalN)),
    L&&h('span.fleet-chip',null,tr('latestVer'),': ',h('b.mono',null,'v'+L)),
    B.length>0&&h('span.fleet-chip',{css:{'border-color':'color-mix(in srgb,var(--amber) 45%,transparent)',color:'var(--orangeT)'}},h('b.mono',null,B.length),' behind'));

  const boxes=[
    part('sb-here',[o.version,L,o.engine_mode,Math.round(cpuOf(o)),Math.round(o.mem_pct||0),Math.round(o.disk_pct||0),up,selHost==='here'],()=>hereBox(selHost==='here',()=>{selHost='here';redraw(true)})),
    ...(!kh?X.map(k=>part('sb-'+k.host,kK(k),()=>exitBox(k,selHost===k.host,()=>{selHost=k.host;redraw(true)}))):[]),
    ...(!kh&&totalN<4?[h('button.srv-box.srv-add-box',{type:'button',onclick:addServer},
      ico('plus'),
      h('b',null,tr('addExitServer')),
      h('p.mut.sm13',null,tr('noExitDesc')))]:[])
  ];

  return[
    head(tr('servers'),tr('serversSub',{online:onlineN,total:totalN}),
      chips,
      B.length?btn(B.length>1?tr('updateAllBtn'):tr('updateBtn'),'pri',B.length===1&&B[0]==='this server'?updateHere:updateAll,'down'):btn(tr('checkUpdates'),'on-bg',check,'restart'),
      !kh&&btn(tr('addExitServer'),B.length?'on-bg':'pri',addServer,'plus')),
    h('div.srv-grid',null,boxes),
    kh?part('s-pair',up,()=>pairCard('c12')):null,
    h('div.srv-dock',null,
      part('sd-tel',[selHost,telMetric,((S.hosts[24]||{}).hosts||{})[selHost]?.length||0],()=>telemetryDock(selHost,selLabel)),
      part('sd-sw',[o.role,o.role_auto,o.engine_mode,o.daemon_stale,kh],switchesDock),
      part('sd-bk',1,backupsDock))];
}
