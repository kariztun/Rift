// Tunnels: Split Command Deck, single-tunnel detail & settings views, and every action on a tunnel or its ports.
import {h,sv,$$,ico,btn,ib,spin,tip,tb,card,small,row,seg,pickOne,toggle,menu,dlg,fx,info,ask,head,live,onLeave,part,pillOf,rate,mb,bytes,dur,when,ago,toast,modal,nowS} from './ui.js';
import {S,act,get,enc,tunnels,tun,placeOf,cityOf,hereName,statusOf,isUp,blockedOf,colOf,portsOf,usedPorts,loadPorts,todayOf,loadOverview,stale,toastErr,askMe,onJobs,seed} from './store.js';
import {liveCard,ribbonOf,unit,bootView,wdOf,points} from './live.js';
import {runSpeed,runTune,askTest,tool,jobsCard,jobList,tokenBox,useCarrier,lastResults} from './jobs.js';
import {newTunnel} from './wizard.js';
import {carLabel} from './carriers.js';
import {go,redraw} from './app.js';
import {t as tr,normConfirm} from './i18n.js';

const P=n=>'links/'+enc(n);
export const pill=t=>{const [c,w]=statusOf(t);return pillOf(c,w)};
export const carName=t=>(t.carrier||'–').replace(/\+/g,' + ')+(t.reverse?', '+tr('reverseLabel'):'');
const legs=t=>(t.carrier||'').split('+').length;
const iran=t=>t.role==='Iran';

/* ================= actions ================= */
export async function bulk(a){
  const all=tunnels();
  const r=await act('bulk',{body:{action:a},title:a[0].toUpperCase()+a.slice(1)+' every tunnel?',confirm:a==='stop'?'Every tunnel on this server stops and its users lose their connections.':a==='start'?all.filter(t=>!t.active).length+' stopped tunnels start.':'Every tunnel restarts, so open connections drop for a few seconds.',danger:a==='stop',ok:a[0].toUpperCase()+a.slice(1)+' all'});
  if(!r)return;
  const bad=Object.entries(r.results||{}).filter(([,v])=>v!=='ok');
  toast(bad.length?bad.map(([k,v])=>k+': '+v).join('; '):'Every tunnel: '+a+' done',bad.length>0);
  loadOverview();
}
export const bulkMenu=b=>menu(b,[['play',tr('startAll'),()=>bulk('start')],['restart',tr('restartAll'),()=>bulk('restart')],['stop',tr('stopAll'),()=>bulk('stop'),1]]);
const norm=s=>String(s).replace(/\s*(?:→|->)\s*/g,':').replace(/(\d)\s+(tcp|udp|both)\b/gi,'$1/$2');
async function savePorts(n,ports,msg){const r=await act(P(n)+'/ports',{method:'PUT',body:{ports}});if(r){toast(r.note||msg||'Saved');stale('p:'+n);await loadOverview()}return r}

/* what one typed mapping means, or why it is refused */
export function readPort(x,used){
  const m=/^(\d+)(?::(\d+))?(?:\/(tcp|udp|both))?$/i.exec(norm(x.trim()));
  if(!m||[m[1],m[2]].some(p=>p!=null&&(+p<1||+p>65535)))return{err:'Write a port like 443, or 8443:443 to reach another port on the exit server.'};
  const pr=(m[3]||'tcp').toLowerCase(),base=m[1]+(m[2]&&m[2]!==m[1]?':'+m[2]:''),out=pr==='both'?[base,base+'/udp']:pr==='udp'?[base+'/udp']:[base];
  const hit=out.find(o=>used.has(m[1]+(/udp$/.test(o)?'/udp':'')));
  return hit?{err:'Port '+m[1]+' is already used by a tunnel here.'}:{ports:out};
}
export async function addPort(t){
  const v=await askMe('Add a port to '+t.name,{text:iran(t)?'Users connect to it here. Write 8443:443 to send port 8443 here to 443 on the exit server.':'The entry server may then forward to this port here.',fields:[{k:'p',label:'Port',ph:iran(t)?'8443:443':'443'},{k:'pr',label:'Protocol',options:[['tcp','TCP'],['udp','UDP'],['both','TCP and UDP']]}],ok:'Add port'});
  if(!v)return;
  const r=readPort(v.p.includes('/')?v.p:v.p+'/'+v.pr,iran(t)?usedPorts():new Set());
  if(r.err)return toastErr(r.err);
  return savePorts(t.name,[...(t.ports||[]),...r.ports],'Port '+r.ports[0]+' is open');
}
async function removePort(t,p){
  if((t.ports||[]).length<2)return toastErr('A tunnel keeps at least one port. Add another one first, or delete the tunnel.');
  const u=p.u;
  const v=await askMe('Close port '+p.here+'?',{text:(u&&u.conns?u.conns+' connections use it right now and drop. ':'')+'You can add it again at any time.',danger:true,ok:'Close port'});
  if(v)return savePorts(t.name,t.ports.filter(x=>String(x).trim()!==p.raw),'Port '+p.here+' closed');
}
export async function editPorts(t){
  const v=await askMe('Ports of '+t.name,{fields:[{k:'ports',label:'One per line: 443, 8443:443, 53/udp, 9990/both',area:true,rows:Math.min(14,Math.max(6,(t.ports||[]).length+1)),value:(t.ports||[]).join('\n')}],ok:'Save'});
  if(v)return savePorts(t.name,norm(v.ports).split(/[\n,]+/).map(x=>x.trim()).filter(Boolean));
}
export async function movePorts(t){
  const to=tunnels().filter(x=>iran(x)&&x.name!==t.name),ps=portsOf(t);
  if(ps.length<2||!to.length)return toastErr(ps.length<2?t.name+' has one port, and a tunnel keeps at least one.':'There is no other entry tunnel to move to.');
  const v=await askMe('Move ports of '+t.name,{text:'Turn on the ports to move. The other tunnel takes them over within seconds, without a restart.',fields:[{k:'to',label:'Move to',options:to.map(x=>[x.name,x.name+', '+carName(x)])},...ps.map((p,i)=>({k:'p'+i,label:p.here+(p.exit!==p.here?' → '+p.exit:'')+(p.udp?' UDP':''),check:true}))],ok:'Move'});
  if(!v)return;
  const ports=ps.filter((p,i)=>v['p'+i]).map(p=>p.raw);
  if(!ports.length)return toastErr('Turn on at least one port.');
  const r=await act(P(t.name)+'/move-ports',{body:{to:v.to,ports}});
  if(r){toast(r.note||'Moved');stale('p:'+t.name);loadOverview()}
}
export async function limitPort(t,port){
  const ps=portsOf(t);
  const cur=u=>ps.find(p=>p.here===u)||{},c=cur(String(port||(ps[0]||{}).here)).u||{};
  const v=await askMe('Limit a port of '+t.name,{fields:[...(port?[]:[{k:'port',label:'Port',options:[...new Set(ps.map(p=>p.here))].map(p=>[p,p])}]),{k:'rate',label:'Speed limit',ph:'none, or 10mbit, 5MB',value:c.rate_limit?+(c.rate_limit*8/1e6).toFixed(1)+'mbit':''},{k:'quota',label:'Quota',ph:'none, or 50G',value:c.quota_limit?+(c.quota_limit/1073741824).toFixed(1)+'G':''},{k:'period',label:'The quota starts again every',options:[['month','month'],['week','week'],['day','day']],value:c.period||'month'}],ok:'Save'});
  if(!v)return;
  if(port)v.port=String(port);
  if(await act(P(t.name)+'/limit',{method:'PUT',body:v})){toast('Saved. Limits apply within seconds.');stale('p:'+t.name);loadPorts(t.name).then(redraw)}
}
export async function resetQuota(t,p){
  const r=await act(P(t.name)+'/quota-reset',{body:{port:+p},title:'Reset the quota of port '+p+'?',confirm:'Its counted use goes back to zero now.',ok:'Reset'});
  if(r){toast('Quota reset');stale('p:'+t.name);loadPorts(t.name).then(redraw)}
}
export async function showToken(t){
  const r=await act(P(t.name)+'/token',{title:'Show the token of '+t.name});
  if(r)info('Token of '+t.name,tokenBox(r.token,r.svg),{wide:!!r.svg});
}
export async function rename(t){
  const r=await act(P(t.name)+'/rename',{title:'Rename '+t.name,fields:[{k:'name',label:'New name',value:t.name}],confirm:'It restarts under the new name, so open connections drop for a few seconds. The other server keeps its own name.',ok:'Rename'});
  if(r&&location.hash.includes('/'))go('tunnels');
}
export async function removeT(t){
  const base=s=>String(s||'').replace(/-r$/,'').replace(/-e-.*$/,'');
  const same=S.ov.kharej.filter(x=>(x.tunnels||[]).some(r=>r.name===t.name||base(r.name)===base(t.name)));
  const k=S.ov.kharej.find(x=>x.via.includes(t.name))||(same.length===1?same[0]:null);
  const tn=(k&&k.twins&&k.twins[t.name])||t.name;
  const twin=k&&((k.tunnels||[]).find(x=>x.name===tn)||(k.tunnels||[]).find(x=>base(x.name)===base(tn)));
  const warnText=t.last_link&&k?tr('lastLinkWarn',{host:cityOf(k.host)||k.host}):'';
  const v=await askMe(tr('delete')+' '+t.name+'?',{full:true,danger:true,ok:tr('deletePermanently'),
    fields:[
      ...(twin?[{k:'alsoK',label:tr('alsoDeleteTwin',{twin:twin.name,host:cityOf(k.host)||k.host}),check:true,value:true}]:[]),
      ...(t.last_link?[{k:'confirm',label:tr('typeToConfirm',{name:t.name}),ph:t.name,hint:tr('normHint')}]:[])
    ],
    text:(warnText?warnText+' ':'')+'It stops, and its settings, key and token are removed asynchronously without freezing the panel.'+(k&&!twin?' The exit half stays: no tunnel there has this name.':'')});
  if(!v)return;
  if(t.last_link&&normConfirm(v.confirm)!==normConfirm(t.name))return toastErr(tr('typeToConfirm',{name:t.name}));
  const body={password:v.password,code:v.code};
  if(v.confirm)body.confirm=v.confirm;
  if(v.alsoK&&twin)body.kharej=twin.name;
  const r=await act(P(t.name)+'/delete',{body});
  if(r&&location.hash.includes('/'))go('tunnels');
}
const diagnose=t=>act(P(t.name)+'/diagnose');
const allowPorts=t=>act(P(t.name)+'/allow-ports').then(r=>{if(r){toast(r.note||'Allowed on the exit server');loadOverview()}});
const toolOp=(t,op,title,confirm,body)=>act(P(t.name)+'/tool',{body:{op,...body},title,confirm,ok:'Start'});
const REV=[['tls','tls','The usual choice'],['tcp','tcp','Plain TCP, fastest'],['wss','wss','WebSocket over TLS'],['ws','ws','WebSocket'],['h2','h2','HTTP/2 over TLS'],['h2c','h2c','HTTP/2 without TLS'],['grpc','grpc','gRPC'],['xhttp','xhttp','Xray XHTTP packet-up + xmux'],['vision','vision','XTLS REALITY X25519 + Vision'],['stealth','stealth','ChaCha20 full-stream'],['sudoku','sudoku','Key-derived ASCII codec'],['chameleon','chameleon','3-cover rotator']];
const addRev=t=>act(P(t.name)+'/tool',{title:'Add a reverse leg to '+t.name,fields:[{k:'carrier',label:'Carrier of the new leg',cards:REV.filter(c=>!(t.carrier||'').split('+').includes(c[0]+'-rev'))}],body:{op:'addrev'},confirm:'The exit server connects back to this server for this leg, on a random free port. Both restart, so open connections drop for a few seconds.',ok:'Add the leg'});
const SHAPES=/^(ptcp|spray|gre-tcp|ipip-tcp)/;

/* ================= helpers ================= */
const fmtRtt=r=>{const v=Number(r);return r!==''&&r!=null&&isFinite(v)&&v>0?Math.round(v)+' ms':'–'};
const LEG_COLS=['#3b82f6','#f97316','#34d399','#a78bfa','#ec4899','#38bdf8'];
const BOND_MODES=[
  {id:'balanced',col:'#34d399',nameKey:'modeBalanced',descKey:'modeBalancedDesc'},
  {id:'adaptive',col:'#3b82f6',nameKey:'modeAdaptive',descKey:'modeAdaptiveDesc'},
  {id:'active-backup',col:'#f97316',nameKey:'modeBackup',descKey:'modeBackupDesc'},
  {id:'replicate',col:'#a78bfa',nameKey:'modeReplicate',descKey:'modeReplicateDesc'},
];
const modeMeta=id=>BOND_MODES.find(x=>x.id===id)||BOND_MODES[0];

function predictShares(ps,mode){
  const out=new Map();
  const active=ps.filter(p=>p.alive&&!p.muted);
  if(!active.length){ps.forEach(p=>out.set(p.name,0));return out}
  const rttOf=p=>{const v=Number(p.rtt);return isFinite(v)&&v>0?v:9999};
  if(mode==='replicate'){
    ps.forEach(p=>out.set(p.name,p.alive&&!p.muted?100:0));
    return out;
  }
  if(mode==='active-backup'){
    const best=[...active].sort((a,b)=>rttOf(a)-rttOf(b))[0];
    ps.forEach(p=>out.set(p.name,p.name===best.name?100:0));
    return out;
  }
  if(mode==='adaptive'){
    if(active.length===1){ps.forEach(p=>out.set(p.name,p.name===active[0].name?100:0));return out}
    const sorted=[...active].sort((a,b)=>rttOf(a)-rttOf(b));
    const top=sorted[0],rest=sorted.slice(1);
    const topShare=active.length===2?82:74,rem=100-topShare;
    const invs=rest.map(p=>1/Math.max(10,rttOf(p)));
    const invSum=invs.reduce((a,b)=>a+b,0)||1;
    let used=topShare;
    ps.forEach(p=>out.set(p.name,0));
    out.set(top.name,topShare);
    rest.forEach((p,i)=>{
      const v=i===rest.length-1?Math.max(0,100-used):Math.max(1,Math.round(rem*invs[i]/invSum));
      used+=v;out.set(p.name,v);
    });
    return out;
  }
  // balanced
  const base=Math.floor(100/active.length);let rem=100-base*active.length;
  ps.forEach(p=>out.set(p.name,0));
  active.forEach(p=>{const add=rem>0?1:0;if(rem>0)rem--;out.set(p.name,base+add)});
  return out;
}

/* every tool of one tunnel, as structured data */
function toolsOf(t){
  const c=t.carrier||'',ir=iran(t),pool=/^(tcp|tls|ws|wss|h2|h2c|grpc|stealth|sudoku|xhttp|vision|chameleon)(\+(tcp|tls|ws|wss|h2|h2c|grpc|stealth|sudoku|xhttp|vision|chameleon))*$/.test(c),cdn=/^(ws|wss|h2|h2c|grpc|xhttp)$/.test(c),bl=blockedOf(t.name),far=placeOf(t);
  return[
    bl&&{id:'allow',grp:'conn',i:'check',title:tr('toolAllowTitle',{ports:bl}),desc:tr('toolAllowDesc'),fn:()=>allowPorts(t),cls:'hot'},
    ir&&!t.reverse&&t.paired&&!SHAPES.test(c)&&{id:'addrev',grp:'conn',i:'swap',title:tr('toolAddRevTitle'),desc:tr('toolAddRevDesc',{far}),fn:()=>addRev(t)},
    ir&&legs(t)>1&&{id:'bondretest',grp:'conn',i:'restart',title:tr('toolBondRetestTitle'),desc:tr('toolBondRetestDesc'),fn:()=>toolOp(t,'bondretest','Test the legs of '+t.name+' again','Every leg is tested, also the ones that failed before, and one that works again joins.')},
    ir&&!t.reverse&&pool&&{id:'acmatrix',grp:'conn',i:'eye',title:tr('toolACMatrixTitle'),desc:tr('toolACMatrixDesc'),fn:()=>toolOp(t,'acmatrix','Find the best anti-censorship for '+t.name,'Tests every fake name, desync mode and ECH mix on this route and applies the fastest. It takes a few minutes, and the tunnel restarts once at the end.')},
    ir&&!t.reverse&&cdn&&{id:'cdntune',grp:'conn',i:'bolt',title:tr('toolCDNTuneTitle'),desc:tr('toolCDNTuneDesc'),fn:()=>toolOp(t,'cdntune','Tune the Cloudflare path of '+t.name,'Finds the edges that serve this tunnel’s domain, with ECH and TLS settings, and applies the best. The tunnel needs a domain for this.')},
    {id:'diagnose',grp:'conn',i:'pulse',title:tr('toolWhySlowTitle'),desc:tr('toolWhySlowDesc'),fn:()=>diagnose(t)},
    {id:'addport',grp:'ports',i:'plus',title:tr('toolAddPortTitle'),desc:ir?tr('toolAddPortIrDesc'):tr('toolAddPortExDesc'),fn:()=>addPort(t)},
    {id:'editports',grp:'ports',i:'list',title:tr('toolEditPortsTitle'),desc:tr('toolEditPortsDesc'),fn:()=>editPorts(t)},
    ir&&{id:'ipv6',grp:'conn',i:'route',title:tr('toolIPv6Title'),desc:tr('toolIPv6Desc'),fn:()=>go('tunnels/'+t.name+'/settings')},
    ir&&{id:'moveports',grp:'ports',i:'route',title:tr('toolMovePortsTitle'),desc:tr('toolMovePortsDesc'),fn:()=>movePorts(t)},
    {id:'limitport',grp:'ports',i:'gauge',title:tr('toolLimitPortTitle'),desc:tr('toolLimitPortDesc'),fn:()=>limitPort(t)},
    {id:'token',grp:'tun',i:'key',title:tr('toolShowTokenTitle'),desc:tr('toolShowTokenDesc'),fn:()=>showToken(t)},
    {id:'rename',grp:'tun',i:'pen',title:tr('toolRenameTitle'),desc:tr('toolRenameDesc'),fn:()=>rename(t)},
    {id:'resettraffic',grp:'tun',i:'box',title:tr('toolResetTrafficTitle'),desc:tr('toolResetTrafficDesc'),fn:()=>toolOp(t,'resettraffic','Reset the traffic of '+t.name+'?','The lifetime counters go back to zero. The tunnel restarts.')},
    t.paired&&ir&&{id:'forgetpair',grp:'conn',i:'server',title:tr('toolForgetPairTitle'),desc:tr('toolForgetPairDesc'),fn:()=>act(P(t.name)+'/pair-forget',{danger:true,title:'Forget the pairing of '+t.name+'?',confirm:'This panel can then no longer change the other side of '+t.name+'. The tunnel restarts and keeps working.',ok:'Forget'}).then(r=>{if(r){toast('Pairing forgotten');loadOverview()}})},
    {id:'delete',grp:'tun',i:'trash',title:tr('toolDeleteTitle'),desc:tr('toolDeleteDesc'),fn:()=>removeT(t),cls:'bad'},
  ].filter(Boolean);
}
const GRP_META=[['conn','grpConnection'],['ports','grpPorts'],['tun','grpThisTunnel']];
const tiles=(t,after)=>h('div.xg',null,GRP_META.map(([g,lk])=>[lk,toolsOf(t).filter(x=>x.grp===g)]).filter(g=>g[1].length).map(([lk,L])=>h('div.xt',null,h('p.cgl',null,tr(lk)),L.map(x=>h('button.tool'+(x.cls?'.'+x.cls:''),{type:'button',onclick:()=>{after&&after();x.fn()}},h('span.ti2',null,ico(x.i)),h('span.tx',null,h('b',null,x.title),h('span',null,x.desc)))))));
export const quickTunnel=t=>{const n=t.name,ok=isUp(t),ir=iran(t),no=tr('noLinkSub');return[...(ir?[['gauge',tr('speedTest'),ok?'a few seconds':no,()=>runSpeed(n),!ok],['gear',tr('autoTune'),ok?'5 to 10 minutes':no,()=>runTune(n),!ok],['swap',tr('testCarriers'),'you pick which',()=>askTest(n)]]:[['gauge',tr('toolLimitPortTitle'),'speed or quota',()=>limitPort(t)],['key',tr('toolShowTokenTitle'),'for the entry server',()=>showToken(t)],['list',tr('toolEditPortsTitle'),'as text',()=>editPorts(t)]]),['pulse',tr('toolWhySlowTitle'),tr('checksBothEnds'),()=>diagnose(t)],['plus',tr('toolAddPortTitle'),ir?tr('toolAddPortIrDesc'):tr('toolAddPortExDesc'),()=>addPort(t)],['restart',tr('restart'),t.active?'drops connections':'it is stopped',()=>unit(n,'restart'),!t.active],t.active?['stop',tr('stop'),'until you start it',()=>unit(n,'stop')]:['play',tr('start'),'bring it up',()=>unit(n,'start')],['route',tr('openTunnel'),'its page',()=>go('tunnels/'+n)]]};
export const allTools=t=>{const d=dlg('w.job',h('h2.mb',null,tr('openFullTools')+' · '+t.name),tiles(t,()=>d.close()),fx(btn(tr('close'),'',()=>d.close())))};
export const tmenu=(b,t,open)=>{const ok=iran(t)&&isUp(t),T=Object.fromEntries(toolsOf(t).map(x=>[x.id,x]));const it=k=>T[k]&&[T[k].i,T[k].title,T[k].fn,k==='delete'];menu(b,[open&&['route',tr('openTunnel'),()=>go('tunnels/'+t.name)],ok&&['gauge',tr('speedTest'),()=>runSpeed(t.name)],ok&&['swap',tr('testCarriers'),()=>askTest(t.name)],ok&&open&&['gear',tr('autoTune'),()=>runTune(t.name)],it('diagnose'),it('addport'),['gear',tr('tunnelSettings'),()=>go('tunnels/'+t.name+'/settings')],it('token'),it('rename'),['bolt',tr('openFullTools'),()=>allTools(t)],null,it('delete')].filter(x=>x!==undefined&&x!==false))};
export const three=t=>{const off=!isUp(t),far=placeOf(t);return h('div.tools',null,
  tool({t:t.name,kind:'tune',icon:'gear',label:tr('autoTune'),off,desc:'Keeps '+carName(t)+' and finds its fastest settings, 5 to 10 minutes. The tunnel restarts once per try, so open connections drop for a few seconds each time.',run:()=>runTune(t.name)}),
  tool({t:t.name,kind:'retest',icon:'swap',label:tr('testCarriers'),desc:'Tries every way to '+far+' and puts the tunnel on the fastest. You pick which test.',run:()=>askTest(t.name)}),
  tool({t:t.name,kind:'speedtest',icon:'gauge',label:tr('speedTest'),off,desc:'Sends data down, then up, and shows the speed as it runs.',run:()=>runSpeed(t.name)}))};

/* ================= shared helpers ================= */
const mbit=b=>{const x=b*8;return x>=1e6?+(x/1e6).toFixed(1)+' Mbit/s':Math.round(x/1e3)+' kbit/s'};
const blocked=(p,t)=>{const b=blockedOf(t.name).split(',').map(x=>x.trim());return b.includes(p.exit)||b.includes(p.exit+'/udp')&&p.udp};
const portTip=(p,t)=>{const u=p.u;return tb('Port '+p.here+(p.udp?' UDP':''),u?rate(u.rate_down)+' MB/s now':'',[iran(t)&&{l:'Goes to',v:placeOf(t)+', '+p.exit},u&&{l:'Connections',v:u.conns},u&&{l:'Total',v:bytes(u.down+u.up)},u&&u.quota_limit>0&&{l:'Quota',v:bytes(u.quota_used)+' of '+bytes(u.quota_limit)},u&&u.rate_limit>0&&{l:'Speed limit',v:mbit(u.rate_limit)}],blocked(p,t)?'The exit server refuses this port.':'')};
export const quota=(p,t)=>{const u=p.u,x=Math.min(100,u.quota_used/u.quota_limit*100);return tip(h('div.qb',null,h('span.mut',null,'Quota of '+p.here),h('div.trk'+(x>=90?'.hot':''),null,h('i',{css:{width:x+'%'}})),h('span.n',null,bytes(u.quota_used)+' of '+bytes(u.quota_limit))),()=>tb('Port '+p.here,x.toFixed(0)+' %',[],(u.exceeded?'Used up: the port is closed. ':'')+(u.resets_at?'Starts again '+when(u.resets_at)+'.':'')))};

/* ================= Split Command Deck ================= */
let fltMode='all',find='',selName='';
const matchFilter=(t,mode)=>{
  const st=statusOf(t)[0];
  if(mode==='healthy')return st==='up';
  if(mode==='attn')return st==='slow'||st==='down'&&t.active||!!blockedOf(t.name);
  if(mode==='stopped')return !t.active;
  return true;
};
const wkey=n=>{const w=wdOf(n)||{};return[w.outages,w.ongoing_since,Math.round((w.uptime_pct||0)*10)]};
const tkey=t=>[statusOf(t),blockedOf(t.name),t.active,t.carrier,t.reverse,t.peer,t.ports,t.paired,t.uptime?1:0,placeOf(t),hereName(),wkey(t.name),portsOf(t).filter(p=>p.u&&p.u.quota_limit).map(p=>[p.here,Math.round(p.u.quota_used/p.u.quota_limit*50),p.u.exceeded])];

function liveDeckSvg(n,col){
  const W=620,H=132,PL=34,PR=10,PT=10,PB=22,iw=W-PL-PR,ih=H-PT-PB;
  const gId='tdg-'+Math.abs([...n].reduce((a,c)=>((a<<5)-a)+c.charCodeAt(0),0));
  const downG=sv('linearGradient',{id:gId+'d',x1:0,y1:0,x2:0,y2:1},sv('stop',{offset:'0%','stop-color':col,'stop-opacity':'0.34'}),sv('stop',{offset:'100%','stop-color':col,'stop-opacity':'0.01'}));
  const upG=sv('linearGradient',{id:gId+'u',x1:0,y1:0,x2:0,y2:1},sv('stop',{offset:'0%','stop-color':'#38bdf8','stop-opacity':'0.22'}),sv('stop',{offset:'100%','stop-color':'#38bdf8','stop-opacity':'0.0'}));
  const defs=sv('defs',null,downG,upG);
  const grid=sv('g');
  const yMaxLbl=sv('text',{x:PL-6,y:PT+5,'text-anchor':'end',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},'–');
  const yMidLbl=sv('text',{x:PL-6,y:PT+ih/2+3,'text-anchor':'end',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},'–');
  const yZeroLbl=sv('text',{x:PL-6,y:PT+ih+3,'text-anchor':'end',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},'0');
  [0,.5,1].forEach(f=>{const y=PT+ih*f;grid.append(sv('line',{x1:PL,y1:y,x2:W-PR,y2:y,stroke:'var(--line)','stroke-dasharray':f===1?null:'2 4'}))});
  const ax=sv('g',null,
    sv('text',{x:PL,y:H-5,'text-anchor':'start',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},'-5m'),
    sv('text',{x:PL+iw/2,y:H-5,'text-anchor':'middle',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},'-2.5m'),
    sv('text',{x:W-PR,y:H-5,'text-anchor':'end',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},tr('nowLabel')));
  const dArea=sv('path',{fill:'url(#'+gId+'d)'});
  const uArea=sv('path',{fill:'url(#'+gId+'u)'});
  const dLine=sv('path',{fill:'none',stroke:col,'stroke-width':'2','stroke-linecap':'round','stroke-linejoin':'round'});
  const uLine=sv('path',{fill:'none',stroke:'#38bdf8','stroke-width':'1.6','stroke-linecap':'round','stroke-linejoin':'round','stroke-dasharray':'3 3'});
  const dDot=sv('circle',{r:'3.5',fill:col});
  const svg=sv('svg',{viewBox:`0 0 ${W} ${H}`,class:'td-svg',direction:'ltr',role:'img','aria-label':tr('liveSpeed')},defs,grid,yMaxLbl,yMidLbl,yZeroLbl,ax,uArea,dArea,uLine,dLine,dDot);
  const meta=h('span.mono',{css:{'font-size':'11px',color:'var(--fg-2)'}},'');
  const buildPath=arr=>{
    if(arr.length<2)return['','',0,0];
    const peak=Math.max(1,...arr)*1.12;
    const pts=arr.map((v,i)=>[PL+i/(arr.length-1)*iw,PT+ih-(Math.max(0,v)/peak)*ih]);
    const line=pts.map((p,i)=>(i?'L':'M')+p[0].toFixed(1)+' '+p[1].toFixed(1)).join(' ');
    const area=line+` L${pts[pts.length-1][0].toFixed(1)} ${(PT+ih).toFixed(1)} L${PL} ${(PT+ih).toFixed(1)} Z`;
    return[line,area,peak,pts[pts.length-1][1]];
  };
  const draw=()=>{
    const dArr=points([n],'d',300,5,mb);
    const uArr=points([n],'u',300,5,mb);
    const dVals=dArr.map(q=>q[1]),uVals=uArr.map(q=>q[1]);
    const peak=Math.max(1,...dVals,...uVals)*1.14;
    const toPts=vals=>vals.map((v,i)=>[PL+(vals.length>1?i/(vals.length-1):0)*iw,PT+ih-(Math.max(0,v)/peak)*ih]);
    const mk=vals=>{
      const p=toPts(vals);
      if(p.length<2)return{l:'',a:'',y:PT+ih};
      const l=p.map((q,i)=>(i?'L':'M')+q[0].toFixed(1)+' '+q[1].toFixed(1)).join(' ');
      return{l,a:l+` L${p[p.length-1][0].toFixed(1)} ${(PT+ih).toFixed(1)} L${PL} ${(PT+ih).toFixed(1)} Z`,y:p[p.length-1][1]};
    };
    const dp=mk(dVals),up=mk(uVals);
    dLine.setAttribute('d',dp.l);dArea.setAttribute('d',dp.a);
    uLine.setAttribute('d',up.l);uArea.setAttribute('d',up.a);
    dDot.setAttribute('cx',W-PR);dDot.setAttribute('cy',dp.y.toFixed(1));
    yMaxLbl.textContent=peak>=10?peak.toFixed(0):peak.toFixed(1);
    yMidLbl.textContent=peak>=10?(peak/2).toFixed(0):(peak/2).toFixed(1);
    const avg=dVals.length?dVals.reduce((a,b)=>a+b,0)/dVals.length:0;
    const pk=dVals.length?Math.max(...dVals):0;
    meta.textContent=`${tr('avgLabel')} ${avg.toFixed(1)} · ${tr('peakLabel')} ${pk.toFixed(1)} MB/s`;
    void buildPath;
  };
  seed(n).then(()=>svg.isConnected&&draw());
  live(draw);
  return h('div.td-chart-box',null,
    h('div.td-chart-hd',null,
      h('span.c-title',null,tr('liveSpeed')),
      h('div.td-legend',null,
        meta,
        h('span',null,h('i',{css:{background:col}}),tr('downloadLabel')),
        h('span',null,h('i',{css:{background:'#38bdf8'}}),tr('uploadLabel')))),
    svg);
}

function uptimeBarDeck(t){
  const w=wdOf(t.name);
  const pct=w&&w.seen?Math.floor(w.uptime_pct*100)/100:null;
  const out=w?w.outages||0:0;
  const bars=Array.from({length:48},(_,i)=>{
    if(!t.active)return h('i.off');
    if(w&&w.ongoing_since&&i>=44)return h('i.down');
    if(out>0&&i===Math.max(4,47-(out*5)%36))return h('i.down');
    if(blockedOf(t.name)&&i>=45)return h('i.warn');
    if(out>1&&i===Math.max(8,28-(out*3)%16))return h('i.warn');
    return h('i');
  });
  const sub=w?w.ongoing_since?tr('downFor',{d:dur(nowS()-w.ongoing_since)}):out===0?tr('noOutages'):out===1?tr('outageOne'):tr('outagesCount',{n:out}):'–';
  return h('div.td-uptime-wrap',null,
    h('div.td-up-hd',null,
      h('span',null,tr('uptime24h')),
      h('span.mono',{css:{color:pct==null?'var(--fg-2)':pct>=99?'var(--greenT)':pct>=95?'var(--orangeT)':'var(--redT)'}},(pct!=null?pct.toFixed(1)+'% · ':'')+sub)),
    h('div.td-up-bars',{'aria-hidden':'true'},bars),
    h('div.td-up-ax.mono',null,h('span',null,'-24h'),h('span',null,'-12h'),h('span',null,tr('nowLabel'))));
}

function inspectorPorts(t){
  const n=t.name,ir=iran(t),box=h('div',{css:{display:'flex','flex-direction':'column',gap:'6px'}});
  const err=h('p.err',{role:'alert'});
  const inp=h('input.in.ltr',{dir:'ltr',placeholder:tr('addPortPh'),'aria-label':'New port',css:{height:'34px','font-size':'12px'},onkeydown:e=>{if(e.key==='Enter'){e.preventDefault();add()}}});
  let all=false,key='';
  const add=async()=>{
    err.textContent='';
    const out=[],used=ir?usedPorts():new Set();
    for(const x of norm(inp.value).split(/[\s,]+/).filter(Boolean)){
      const r=readPort(x,used);if(r.err){err.textContent=r.err;return}r.ports.forEach(p=>out.push(p));
    }
    if(!out.length){inp.focus();return}
    const r=await savePorts(n,[...(tun(n).ports||[]),...out],out.length>1?out.length+' ports are open':'Port '+out[0]+' is open');
    if(r)inp.value='';
  };
  const draw=()=>{
    const cur=tun(n)||t,ps=portsOf(cur).map((p,i)=>({...p,i}));
    const big=Math.max(1,...ps.map(p=>p.u?p.u.down+p.u.up:0));
    ps.sort((a,b)=>(blocked(b,cur)?1:0)-(blocked(a,cur)?1:0)||((b.u&&b.u.down+b.u.up)||0)-((a.u&&a.u.down+a.u.up)||0)||a.i-b.i);
    const L=all?ps:ps.slice(0,5);
    const k=JSON.stringify([all,ps.length,L.map(p=>[p.raw,p.u&&[Math.round(p.u.rate_down/1024),p.u.conns,p.u.quota_limit,p.u.exceeded],blocked(p,cur)])]);
    if(k===key)return;key=k;
    if(!L.length){box.replaceChildren(h('p.mut.sm13',null,tr('noPortsYet')));return}
    box.replaceChildren(...[...L.map(p=>{
      const u=p.u,qx=u&&u.quota_limit>0,pc=qx?Math.min(100,u.quota_used/u.quota_limit*100):u?Math.min(100,(u.down+u.up)/big*100):0;
      const isBad=blocked(p,cur);
      return h('div.port-row'+(isBad?'.bad':''),null,
        tip(h('span.mono',{css:{overflow:'hidden','text-overflow':'ellipsis','white-space':'nowrap'}},
          h('b',null,p.here),p.exit!==p.here?h('span.dim',null,'→'+p.exit):null,
          h('span.port-proto',null,p.udp?'UDP':'TCP')),()=>portTip(p,cur)),
        h('span.mono.dim',null,u?u.conns+' c':'–'),
        h('span.mono',null,u?rate(u.rate_down)+' MB/s':'–'),
        h('div.port-qbar',null,
          h('div.port-qtrk'+(qx&&pc>=90?'.hot':''),null,h('i',{css:{width:pc.toFixed(1)+'%'}})),
          h('span.mono.dim',{css:{'font-size':'9.5px'}},qx?bytes(u.quota_used)+' / '+bytes(u.quota_limit):u?bytes(u.down+u.up):'–')),
        ib('more','Port '+p.here,b=>menu(b.currentTarget,[
          ['gauge','Speed limit or quota',()=>limitPort(cur,p.here)],
          u&&u.quota_limit>0&&['restart','Reset the quota',()=>resetQuota(cur,p.here)],
          ir&&['route','Move to another tunnel',()=>movePorts(cur)],
          ['list','Edit all ports',()=>editPorts(cur)],
          null,['trash','Close this port',()=>removePort(cur,p),1]].filter(q=>q!==undefined&&q!==false))));
    }),ps.length>5?btn(all?tr('showTopPorts'):tr('showAllPorts',{n:ps.length}),'btn-sm',()=>{all=!all;draw()}):null].filter(Boolean));
  };
  draw();
  const tick=()=>loadPorts(n,3000).then(x=>x&&!modal()&&draw());tick();
  const iv=setInterval(tick,4000);onLeave(()=>clearInterval(iv));
  return h('div.td-panel',null,
    h('div.c-head',null,h('span.c-title',null,tr('portsLabel')+' ',h('span.n.dim',null,'('+((t.ports||[]).length)+')')),
      btn(tr('openBtn'),'btn-sm',()=>go('tunnels/'+n))),
    box,
    h('div',{css:{display:'flex',gap:'6px','margin-top':'auto'}},inp,btn(tr('addBtn'),'btn-sm',add,'plus')),
    err);
}

function inspectorRight(t){
  const n=t.name,ok=isUp(t),ir=iran(t),far=placeOf(t),rttEl=h('span.bridge-pill.mono'),lossEl=h('b.mono');
  live(()=>{const l=S.live[n]||{};rttEl.textContent=ok?(l.rtt?l.rtt.toFixed(0)+' ms':'up'):statusOf(t)[1];lossEl.textContent=ok?(l.loss||0).toFixed(1)+' %':'–'});
  return h('div.td-panel',null,
    h('div.c-head',null,h('span.c-title',null,tr('linkDetails'))),
    h('div.bridge-box',null,
      h('div.bridge-line',null,
        h('div.bridge-node',null,h('b.ltr',null,ir?hereName():far),h('span',null,ir?tr('entryLabel'):tr('exitLabel'))),
        h('div.bridge-wire',null,rttEl),
        h('div.bridge-node',{css:{'text-align':'end'}},h('b.ltr',null,ir?far:hereName()),h('span',null,ir?tr('exitLabel'):tr('entryLabel')))),
      h('div.kv-mini',null,h('span',null,tr('carrierLabel')),h('b.ltr',null,carName(t))),
      h('div.kv-mini',null,h('span',null,tr('directionLabel')),h('b',null,(t.reverse===ir?far:hereName())+' → '+(t.reverse===ir?hereName():far))),
      t.peer?h('div.kv-mini',null,h('span',null,ir?tr('exitLabel'):'Peer'),h('b.mono',null,t.peer)):null,
      h('div.kv-mini',null,h('span',null,tr('lossLabel')),lossEl)),
    h('div.ctrl-grid',null,
      ir&&btn(tr('autoTune'),'btn-sm',()=>runTune(n),'gear'),
      btn(tr('whySlow'),'btn-sm',()=>diagnose(t),'pulse'),
      btn(tr('openFullTools'),'btn-sm',()=>allTools(t),'bolt'),
      btn(tr('tunnelSettings'),'btn-sm',()=>go('tunnels/'+n+'/settings'),'gear'),
      btn('Token','btn-sm',()=>showToken(t),'key'),
      btn(tr('delete'),'btn-sm red',()=>removeT(t),'trash')));
}

function deckInspector(t){
  const n=t.name,ok=isUp(t),ir=iran(t),bl=blockedOf(n),col=colOf(n);
  const thr=h('div.td-kpi-val.mono'),thrSub=h('div.td-kpi-sub.mono');
  const lat=h('div.td-kpi-val.mono'),latSub=h('div.td-kpi-sub.mono');
  const con=h('div.td-kpi-val.mono'),conSub=h('div.td-kpi-sub.mono');
  const w=wdOf(n),upPct=w&&w.seen?Math.floor(w.uptime_pct*100)/100:null;
  live(()=>{
    const l=S.live[n]||{};
    thr.replaceChildren(mb((l.down||0)+(l.up||0)).toFixed(1),h('span',null,'MB/s'));
    thrSub.textContent=`↓ ${rate(l.down)} · ↑ ${rate(l.up)} MB/s`;
    lat.replaceChildren(...[ok&&l.rtt?l.rtt.toFixed(0):'–',ok&&l.rtt?h('span',null,'ms'):null].filter(Boolean));
    latSub.textContent=ok?`${tr('lossLabel')}: ${(l.loss||0).toFixed(1)}%`:statusOf(t)[1];
    con.textContent=ok?String(l.conns||0):'–';
    conSub.replaceChildren(...(todayOf(n)?[tr('todayLabel')+': ',h('bdi.mono',null,bytes(todayOf(n)))]:[h('bdi.mono',null,String((t.ports||[]).length)),' '+tr('portsLabel')]));
  });
  return h('section.glass.tdeck-insp',{'data-tun':n},
    bl&&h('div.note.warn',null,ico('warn'),h('div',null,h('p',null,tr('refusedBanner',{ports:bl}))),btn(tr('allowRefused',{ports:bl}),'pri btn-sm',()=>allowPorts(t))),
    h('div.ti-head',null,
      h('div',null,
        h('div.ti-title-row',null,h('h2.ti-title.ltr',null,n),pill(t)),
        h('div.ti-sub',null,
          h('span.ti-chip.vio.ltr',null,carName(t)),
          h('span.ti-chip.ltr',null,(ir?hereName():placeOf(t))+' → '+(ir?placeOf(t):hereName())),
          isUp(t)&&t.uptime?h('span.ti-chip.mono',null,'up '+t.uptime):null)),
      h('div.ti-toolbar',null,
        ir&&ok&&btn(tr('speedTest'),'btn-sm',()=>runSpeed(n),'gauge'),
        ir&&btn(tr('testCarriers'),'btn-sm',()=>askTest(n),'swap'),
        t.active||S.busy[n]?[btn(tr('restart'),'btn-sm',()=>unit(n,'restart'),'restart'),btn(tr('stop'),'btn-sm',()=>unit(n,'stop'),'stop')]:btn(tr('start'),'pri btn-sm',()=>unit(n,'start'),'play'),
        ib('more','More for '+n,e=>tmenu(e.currentTarget,t,true)))),
    h('div.td-kpis',null,
      h('div.td-kpi',null,h('span.td-kpi-lbl',null,tr('throughputLabel')),thr,thrSub),
      h('div.td-kpi',null,h('span.td-kpi-lbl',null,tr('latencyLabel')),lat,latSub),
      h('div.td-kpi',null,h('span.td-kpi-lbl',null,tr('connsLabel')),con,conSub),
      h('div.td-kpi',null,h('span.td-kpi-lbl',null,tr('uptime24h')),
        h('div.td-kpi-val.mono',null,upPct!=null?upPct.toFixed(1):'–',upPct!=null?h('span',null,'%'):null),
        h('div.td-kpi-sub',null,w?w.ongoing_since?tr('downFor',{d:dur(nowS()-w.ongoing_since)}):w.outages?tr('outagesCount',{n:w.outages}):tr('noOutages'):'–'))),
    liveDeckSvg(n,col),
    uptimeBarDeck(t),
    h('div.td-sub',null,inspectorPorts(t),inspectorRight(t)),
    bootView(n));
}

function deckRosterRow(t,active,onPick){
  const n=t.name,st=statusOf(t),col=colOf(n),sp=h('b.mono'),rt=h('span.mono');
  live(()=>{
    const l=S.live[n]||{};
    sp.textContent=isUp(t)?rate((l.down||0)+(l.up||0))+' MB/s':'–';
    rt.textContent=isUp(t)&&l.rtt?l.rtt.toFixed(0)+' ms':'';
  });
  const cls=active?'.active':'',tone=st[0]==='slow'?'.warn':st[0]==='down'?'.bad':'';
  const accent=st[0]==='down'?'var(--red)':st[0]==='slow'?'var(--amber)':col;
  return h('button.tr-item'+cls+tone,{type:'button',css:{'--accent':accent},'aria-current':active?'true':null,onclick:onPick},
    h('div.tr-top',null,
      h('div.tr-name-wrap',null,h('span.tr-name.ltr',null,n),h('span.tr-car.ltr',null,(t.carrier||'–').split('+')[0]+(t.reverse?'·R':''))),
      pill(t)),
    h('div.tr-route.ltr',null,(iran(t)?hereName():placeOf(t))+' → '+(iran(t)?placeOf(t):hereName())+' · '+(t.ports||[]).length+' '+tr('portsLabel')),
    h('div.tr-stats',null,sp,rt,h('span.mono',null,todayOf(n)?bytes(todayOf(n)):'–')));
}

/* ================= the list page ================= */
export function tunnelsPage(a,b){
  const t=a&&tun(a);
  if(t)return tunnelPage(t,b);
  const T=tunnels();
  if(!T.length)return[head(tr('tunnels'),'None on this server yet.'),empty()];

  const up=T.filter(isUp).length;
  const attn=T.filter(x=>matchFilter(x,'attn')).length;
  const stop=T.filter(x=>!x.active).length;
  const q=find.toLowerCase().trim();
  const filt=T.filter(x=>matchFilter(x,fltMode)&&(!q||(x.name+' '+(x.carrier||'')+' '+placeOf(x)+' '+(x.ports||[]).join(' ')).toLowerCase().includes(q)));
  if(!selName||!filt.some(x=>x.name===selName))selName=(filt[0]||T[0]).name;
  const chosen=filt.find(x=>x.name===selName)||null;

  const pills=h('div.flt-pills',{role:'group','aria-label':'Filter tunnels'},
    [['all',tr('filterAll'),T.length],['healthy',tr('filterHealthy'),T.filter(x=>matchFilter(x,'healthy')).length],['attn',tr('filterAttention'),attn],['stopped',tr('filterStopped'),stop]].map(([k,l,c])=>
      h('button.flt-pill'+(fltMode===k?'.on':''),{type:'button','aria-pressed':fltMode===k,onclick:()=>{fltMode=k;redraw(true)}},l,h('em.mono',null,String(c)))));
  const searchInp=h('input.deck-search',{type:'search',value:find,placeholder:tr('findTunnelPh'),'aria-label':tr('findTunnelPh'),oninput:e=>{find=e.target.value;redraw(true)}});
  const slow=Math.floor(Date.now()/300000);

  return[
    head(tr('tunnels'),tr('activeTunnelsSub',{up,total:T.length}),
      btn(tr('newTunnel'),'pri',()=>newTunnel(),'plus'),
      ib('more',tr('allTunnels'),e=>bulkMenu(e.currentTarget))),
    h('div.tdeck-bar',null,pills,searchInp),
    h('div.tdeck',null,
      h('aside.glass.tdeck-roster',null,
        h('div.roster-list',null,filt.length?filt.map(x=>part('dr-'+x.name,[x.name===selName,tkey(x),slow],()=>deckRosterRow(x,x.name===selName,()=>{selName=x.name;redraw(true)}))):h('p.mut.sm13.pe',null,tr('noMatchFilter'))),
        part('dr-jobs',1,()=>h('div.roster-jobs',null,
          h('div.c-head',null,h('span.c-title',null,tr('liveJobs')),btn(tr('allJobs'),'btn-sm',()=>go('jobs'))),
          jobList(()=>true,3)))),
      chosen?part('di-'+chosen.name,[tkey(chosen),slow,S.busy[chosen.name]],()=>deckInspector(chosen)):h('section.glass.tdeck-insp',null,h('p.mut.hollow',null,tr('noMatchFilter'))))];
}

export const empty=()=>{
  const kh=S.ov&&S.ov.host&&S.ov.host.role==='kharej';
  if(kh){
    return h('section.card.hero0',null,
      h('div.route0',{'aria-hidden':'true'},h('i'),h('span'),h('i')),
      h('h2',null,tr('exitEmptyTitle')),
      h('p.mut',null,tr('exitEmptySub')),
      h('div.wb',null,btn(tr('openPairingToken'),'pri',()=>go('servers'),'key')),
      h('ol.pstep',null,[
        [tr('exitStep1Title'),tr('exitStep1Desc')],
        [tr('exitStep2Title'),tr('exitStep2Desc')],
        [tr('exitStep3Title'),tr('exitStep3Desc')],
      ].map(([x,y])=>h('li',null,h('div',null,h('b',null,x),h('p.mut',null,y))))));
  }
  return h('section.card.hero0',null,
    h('div.route0',{'aria-hidden':'true'},h('i'),h('span'),h('i')),
    h('h2',null,tr('noTunnelsTitle')),
    h('p.mut',null,tr('noTunnelsSub')),
    h('div.wb',null,btn(tr('newTunnel'),'pri',()=>newTunnel(),'plus')),
    h('ol.pstep',null,[
      [tr('entryStep1Title'),tr('entryStep1Desc')],
      [tr('entryStep2Title'),tr('entryStep2Desc')],
      [tr('entryStep3Title'),tr('entryStep3Desc')],
    ].map(([x,y])=>h('li',null,h('div',null,h('b',null,x),h('p.mut',null,y))))));
};

/* ================= single tunnel detail & settings ================= */
function thead(t,tab){
  const n=t.name;
  return h('div.head',null,
    h('div.thd',null,ib('back',tr('tunnels'),()=>go('tunnels')),
      h('div',null,h('h1',null,h('span.ltr',null,n),' ',pill(t)),
        h('p',null,h('span.ltr',null,(iran(t)?hereName()+' → '+placeOf(t):placeOf(t)+' → '+hereName())+' · '+carName(t)+(isUp(t)&&t.uptime?', up '+t.uptime:''))))),
    h('div.acts',null,
      seg([['live',tr('viewLive')],['settings',tr('viewSettings')]],tab,k=>go('tunnels/'+n+(k==='settings'?'/settings':'')),'View'),
      t.active||S.busy[n]?[btn(tr('restart'),'on-bg',()=>unit(n,'restart'),'restart'),btn(tr('stop'),'on-bg',()=>unit(n,'stop'),'stop')]:btn(tr('start'),'pri',()=>unit(n,'start'),'play'),
      ib('more','More for '+n,e=>tmenu(e.currentTarget,t))));
}
function tunnelPage(t,tab){
  const n=t.name,bl=blockedOf(n),K=tkey(t),multi=legs(t)>1,slow=Math.floor(Date.now()/300000),p=(id,key,f)=>part('p-'+n+id,key,f);
  if(tab==='settings')return[p('head2',K,()=>thead(t,'settings')),p('set',1,()=>settings(t)),p('boot',1,()=>bootView(n))];
  return[p('head',[K,S.busy[n]],()=>thead(t,'live')),
    bl&&h('div.note.warn.c12.mb',null,ico('warn'),h('div',null,h('b',null,tr('portsRefused')+': '+bl),h('p',null,tr('refusedBanner',{ports:bl}))),btn(tr('allowRefused',{ports:bl}),'pri',()=>allowPorts(t))),
    h('div.grid.tpg',null,
      p('three',[isUp(t),t.carrier,placeOf(t)],()=>h('div.c12.t4',null,iran(t)&&three(t),tool({icon:'pulse',t:n,kind:'diagnose',label:tr('whySlow'),sub:tr('checksBothEnds'),desc:tr('toolWhySlowDesc'),run:()=>diagnose(t)}),!iran(t)&&[tool({icon:'gauge',label:tr('toolLimitPortTitle'),sub:tr('toolLimitPortDesc'),desc:tr('toolLimitPortDesc'),run:()=>limitPort(t)}),tool({icon:'key',label:tr('toolShowTokenTitle'),sub:tr('toolShowTokenDesc'),desc:tr('toolShowTokenDesc'),run:()=>showToken(t)})])),
      multi&&p('bond',[t.carrier,t.reverse,t.peer,isUp(t),t.paired,placeOf(t)],()=>bondFlowCard(t)),
      h('div.c8.stack',null,p('live',1,()=>h('section.card',null,liveCard([n],''))),p('ports',[t.ports,bl],()=>h('section.card',{id:'ports'},portsTable(t))),p('log',1,()=>logCard(n))),
      h('div.c4.stack',null,!multi&&p('link',[t.carrier,t.reverse,t.peer,isUp(t),t.paired,placeOf(t)],()=>linkCard(t)),p('up',[wkey(n),slow,t.active],()=>{const w=wdOf(n);return card('',[tr('uptimeStripTitle'),small(tr('last24h'))],h('span.mut',null,w?w.ongoing_since?tr('downFor',{d:dur(nowS()-w.ongoing_since)}):w.outages?tr('outagesCount',{n:w.outages}):tr('noOutages'):''),ribbonOf(n,{big:true}))}),p('jobs',1,()=>jobsCard('',n))),
      p('tools',[K],()=>card('c12',tr('openFullTools'),null,tiles(t)))),
    p('boot',1,()=>bootView(n))];
}

function portsTable(t){
  const n=t.name,ir=iran(t),box=h('div'),tot=h('span.mut'),inp=h('input.in.ltr',{dir:'ltr',placeholder:tr('addPortPh'),'aria-label':tr('addPortPh'),onkeydown:e=>{if(e.key==='Enter'){e.preventDefault();add()}}}),err=h('p.err',{role:'alert'});let all=false,key='';
  const add=async()=>{err.textContent='';const out=[],used=ir?usedPorts():new Set();for(const x of norm(inp.value).split(/[\s,]+/).filter(Boolean)){const r=readPort(x,used);if(r.err){err.textContent=r.err;return}r.ports.forEach(p=>out.push(p))}if(!out.length){inp.focus();return}const r=await savePorts(n,[...(tun(n).ports||[]),...out],out.length>1?out.length+' ports are open':'Port '+out[0]+' is open');if(r)inp.value=''};
  const draw=()=>{const cur=tun(n)||t,ps=portsOf(cur).map((p,i)=>({...p,i})),big=Math.max(1,...ps.map(p=>p.u?p.u.down+p.u.up:0));ps.sort((a,b)=>((b.u&&b.u.down+b.u.up)||0)-((a.u&&a.u.down+a.u.up)||0)||a.i-b.i);const L=all?ps:ps.slice(0,8);
    tot.replaceChildren(tr('portsOpenCount',{n:ps.length}),...(todayOf(n)?[' · ',...tr('todayAmount',{v:'\x01'}).split(/(\x01)/).map(s=>s==='\x01'?h('bdi.ltr',null,bytes(todayOf(n))):s)]:[]));
    const k=JSON.stringify([all,ps.length,L.map(p=>[p.raw,p.u&&[p.u.quota_limit,p.u.rate_limit,p.u.exceeded],blocked(p,cur)])]);if(k!==key){key=k;box.replaceChildren(h('div.pt.hd',null,h('span',null,tr('portCol')),h('span.hs',null,tr('connsLabel')),h('span.r',null,tr('nowLabel')),h('span.r.o1',null,tr('totalCol')),h('span.hs',null,tr('shareQuota')),h('span')),...L.map(p=>{const c=h('span.n.hs'),r=h('span.r.n'),o=h('span.r.n.o1'),u=p.u,x=h('div.shl');const lim=u&&(u.quota_limit>0||u.rate_limit>0);const e=h('div.pt',null,tip(h('span.m.pn.ltr',{dir:'ltr'},h('b',null,p.here),p.exit!==p.here&&h('span.dim',null,' → '+p.exit),p.udp&&h('em',null,'udp'),blocked(p,cur)&&h('em.bad',null,tr('refusedTag'))),()=>portTip({...p,u:(S.ports[n]||[]).find(q=>q.port===p.here)||p.u},cur)),c,r,o,x,h('div.ra',null,ib('gauge',tr('portMenuLimit')+' '+p.here,()=>limitPort(cur,p.here)),ib('more','More for port '+p.here,b=>menu(b.currentTarget,[['gauge',tr('portMenuLimit'),()=>limitPort(cur,p.here)],u&&u.quota_limit>0&&['restart',tr('portMenuResetQuota'),()=>resetQuota(cur,p.here)],ir&&['route',tr('portMenuMove'),()=>movePorts(cur)],['list',tr('portMenuEditAll'),()=>editPorts(cur)],null,['trash',tr('portMenuClose'),()=>removePort(cur,p),1]].filter(q=>q!==undefined)))));e.f=()=>{const v=portsOf(tun(n)||t).find(q=>q.raw===p.raw),w=v&&v.u;c.textContent=w?w.conns:'–';r.textContent=w?rate(w.rate_down)+' MB/s':'–';o.textContent=w?bytes(w.down+w.up):'–';if(!x.childElementCount){x.append(h('div.trk',null,h('i')),h('span.dim'))}const qx=w&&w.quota_limit>0,pc=qx?w.quota_used/w.quota_limit*100:w?(w.down+w.up)/big*100:0;x.firstChild.className='trk'+(qx?pc>=90?' hot':'':' g');x.firstChild.firstChild.style.width=Math.min(100,pc)+'%';const parts=[];if(qx){const qtpl=tr('quotaRatio',{used:'\x01',limit:'\x02'}).split(/(\x01|\x02)/);parts.push(...qtpl.map(s=>s==='\x01'?h('bdi.ltr',null,bytes(w.quota_used)):s==='\x02'?h('bdi.ltr',null,bytes(w.quota_limit)):s))}if(lim&&w&&w.rate_limit>0){if(parts.length)parts.push(' · ');const rtpl=tr('maxRate',{v:'\x01'}).split(/(\x01)/);parts.push(...rtpl.map(s=>s==='\x01'?h('bdi.ltr',null,mbit(w.rate_limit)):s))}x.lastChild.replaceChildren(...parts)};return e}),...(ps.length>8?[btn(all?tr('showTopPorts'):tr('showAllPorts',{n:ps.length}),'mt',()=>{all=!all;draw()})]:[]))}
    box.querySelectorAll('.pt').forEach(e=>e.f&&e.f())};draw();const tick=()=>loadPorts(n,2500).then(x=>x&&!modal()&&draw());tick();const iv=setInterval(tick,3000);onLeave(()=>clearInterval(iv));
  return[h('div.ch',null,h('h2',null,tr('portsTitle')),tot),box,h('div.add',null,inp,btn(tr('addBtn'),'',add,'plus')),err];
}

/* ================= animated bonded carriers flow visualizer ================= */
function bondFlowCard(t){
  const n=t.name,canEdit=iran(t),far=placeOf(t),hostIp=(S.ov&&S.ov.host&&S.ov.host.ip)||'';
  const stage=h('div.bf-stage',{dir:'ltr'});
  const wiresSvg=sv('svg',{class:'bf-wires','aria-hidden':'true'});
  const legsCol=h('div.bf-legs');
  const legsHdr=h('div.bf-legs-hd',null,h('span.bf-legs-title',null,h('span.ltr',null,far),t.peer?h('span.dim.mono',null,' · '+t.peer):null),h('span.bf-cnt',{dir:'auto'},''));
  const legsList=h('div.bf-legs-list');
  legsCol.append(legsHdr,legsList);

  const modeDot=h('i.bf-mdot');
  const modeLbl=h('span',null,'');
  const modeChev=canEdit?ico('chev'):null;
  const modePill=h('span.bf-mpill',null,modeDot,modeLbl,modeChev);
  const applyChip=h('span.bf-applying',{hidden:true,dir:'auto'},spin(),h('span',null,tr('bondApplying')));
  const downVal=h('b.mono',null,'0.00');
  const upVal=h('b.mono',null,'0.00');
  const sparkGradId='bfsp-'+Math.abs([...n].reduce((a,c)=>((a<<5)-a)+c.charCodeAt(0),0));
  const sparkGrad=sv('linearGradient',{id:sparkGradId,x1:0,y1:0,x2:0,y2:1},sv('stop',{offset:'0%','stop-color':'#34d399','stop-opacity':'0.34'}),sv('stop',{offset:'100%','stop-color':'#34d399','stop-opacity':'0.02'}));
  const sparkArea=sv('path',{fill:'url(#'+sparkGradId+')'});
  const sparkLine=sv('path',{fill:'none',stroke:'#34d399','stroke-width':'1.6','stroke-linecap':'round','stroke-linejoin':'round'});
  const sparkSvg=sv('svg',{viewBox:'0 0 220 44',preserveAspectRatio:'none',class:'bf-spark','aria-hidden':'true'},sv('defs',null,sparkGrad),sparkArea,sparkLine);

  const entryEl=h(canEdit?'button.bf-entry':'div.bf-entry.readonly',canEdit?{type:'button','aria-haspopup':'menu','aria-expanded':'false',onclick:()=>openModePop()}:null,
    h('div.bf-entry-top',null,h('span.bf-srv-row',null,h('i.bf-dot'+(isUp(t)?'.ok':'')),h('b.ltr',null,hereName())),modePill),
    hostIp?h('div.bf-entry-ip.mono',null,hostIp):null,
    h('div.bf-entry-spd',null,
      h('div.bf-spd-main',null,h('span.bf-arr',null,'↓'),downVal,h('span.bf-unit',null,'MB/s')),
      h('div.bf-spd-sub',null,h('span.bf-arr',null,'↑'),upVal,h('span.bf-unit',null,'MB/s'))),
    applyChip,
    sparkSvg,
    canEdit?h('span.bf-hint',null,tr('bondClickHint')):null);

  stage.append(entryEl,wiresSvg,legsCol);

  const emptyMsg=h('p.mut.pe',{hidden:true},'');
  let paths=[],liveMode='balanced',optimisticMode=null,switching=false;
  const shownPct=new Map(),targetPct=new Map(),legMap=new Map(),wireMap=new Map();
  let tweenRaf=0,syncTimers=[],openPop=null,closed=false;

  const activeMode=()=>optimisticMode||liveMode||'balanced';
  const curShares=()=>{
    if(optimisticMode)return predictShares(paths,optimisticMode);
    const mode=activeMode(),m=new Map();
    if(mode==='replicate'){paths.forEach(p=>m.set(p.name,p.alive&&!p.muted?100:0));return m}
    paths.forEach(p=>m.set(p.name,p.alive&&!p.muted?Math.max(0,Math.min(100,Math.round(Number(p.share)||0))):0));
    return m;
  };

  function paintSpark(){
    const pts=points([n],'d',120,4,mb).map(q=>q[1]);
    const peak=Math.max(0.5,...pts)*1.15;
    const W=220,H=44;
    if(pts.length<2){sparkLine.setAttribute('d','');sparkArea.setAttribute('d','');return}
    const xy=pts.map((v,i)=>[i/(pts.length-1)*W,H-4-(Math.max(0,v)/peak)*(H-10)]);
    const line=xy.map((q,i)=>(i?'L':'M')+q[0].toFixed(1)+' '+q[1].toFixed(1)).join(' ');
    sparkLine.setAttribute('d',line);
    sparkArea.setAttribute('d',line+` L${W} ${H} L0 ${H} Z`);
  }

  live(()=>{
    const l=S.live[n]||{};
    const dn=mb(l.down||0),up=mb(l.up||0);
    downVal.textContent=dn>=100?dn.toFixed(0):dn.toFixed(2);
    upVal.textContent=up>=100?up.toFixed(0):up.toFixed(2);
    const mode=activeMode();
    legMap.forEach((rec,nm)=>{
      const p=paths.find(x=>x.name===nm);if(!p||!p.alive||p.muted){rec.spdEl.textContent='–';return}
      const sh=targetPct.get(nm)??0;
      const frac=mode==='replicate'?1:sh/100;
      rec.spdEl.textContent='↓ '+rate((l.down||0)*frac)+' MB/s';
    });
    paintSpark();
  });

  function startTween(){
    cancelAnimationFrame(tweenRaf);
    const startVals=new Map();
    targetPct.forEach((v,k)=>startVals.set(k,shownPct.has(k)?shownPct.get(k):v));
    const t0=performance.now(),dur=560;
    const step=now=>{
      if(closed)return;
      const u=Math.min(1,(now-t0)/dur),ease=1-Math.pow(1-u,3);
      targetPct.forEach((end,k)=>{
        const st=startVals.get(k)??end,cur=st+(end-st)*ease;
        shownPct.set(k,cur);
        const rec=legMap.get(k);
        if(rec)rec.pctEl.textContent=Math.round(cur)+'%';
      });
      if(u<1)tweenRaf=requestAnimationFrame(step);
      else targetPct.forEach((end,k)=>shownPct.set(k,end));
    };
    tweenRaf=requestAnimationFrame(step);
  }

  let flowRaf=0,lastTs=performance.now(),syncPhase=0;
  function layoutWires(){
    if(closed||!stage.isConnected)return;
    const sr=stage.getBoundingClientRect(),er=entryEl.getBoundingClientRect();
    const W=Math.round(wiresSvg.getBoundingClientRect().width),H=Math.round(sr.height);
    if(W<16||H<40||!paths.length){wiresSvg.replaceChildren();wireMap.clear();return}
    wiresSvg.setAttribute('viewBox',`0 0 ${W} ${H}`);
    const mode=activeMode(),shares=curShares();
    const entryCenter=(er.top-sr.top)+er.height/2;
    const spread=Math.min(er.height*0.42,Math.max(0,(paths.length-1)*20));
    const maxShare=Math.max(0,...paths.map(p=>shares.get(p.name)||0));
    const activeN=paths.filter(p=>p.alive&&!p.muted).length;

    const aliveNames=new Set(paths.map(p=>p.name));
    for(const [nm,w] of wireMap)if(!aliveNames.has(nm)){w.g.remove();wireMap.delete(nm)}

    paths.forEach((p,i)=>{
      const rec=legMap.get(p.name);if(!rec)return;
      const lr=rec.el.getBoundingClientRect();
      const y0=paths.length===1?entryCenter:entryCenter-spread/2+(spread/(paths.length-1))*i;
      const y1=(lr.top-sr.top)+lr.height/2;
      const cx1=(W*0.44).toFixed(1),cx2=(W*0.56).toFixed(1);
      const d=`M 0 ${y0.toFixed(1)} C ${cx1} ${y0.toFixed(1)}, ${cx2} ${y1.toFixed(1)}, ${W} ${y1.toFixed(1)}`;
      const col=LEG_COLS[i%LEG_COLS.length];
      const sh=shares.get(p.name)||0;
      const isPrimary=p.alive&&!p.muted&&sh>0&&sh===maxShare;

      let ribW=2.5,glowW=0,op=0.4,dash='none',showPulse=false,pDash='10 24',period=34,speed=0,sync=false,strokeCol=col;
      if(!p.alive){
        strokeCol='var(--red)';op=0.45;dash='4 6';
      }else if(p.muted){
        strokeCol='var(--dim)';op=0.35;dash='4 6';
      }else if(mode==='active-backup'){
        if(sh>0){ribW=19;glowW=28;op=0.96;showPulse=true;pDash='12 22';period=34;speed=84}
        else{ribW=2.5;glowW=0;op=0.42;dash='6 6'}
      }else if(mode==='replicate'){
        ribW=14;glowW=22;op=0.94;showPulse=true;pDash='10 24';period=34;speed=60;sync=true;
      }else if(mode==='adaptive'){
        if(isPrimary&&activeN>0){ribW=Math.max(12,6+sh*0.16);glowW=26;op=0.98;showPulse=true;pDash='12 22';period=34;speed=78}
        else if(sh>0){ribW=Math.max(4,3+sh*0.13);glowW=10;op=0.72;showPulse=true;pDash='7 24';period=31;speed=26}
        else{ribW=2.5;glowW=0;op=0.4;dash='6 6'}
      }else{
        if(sh>0){ribW=Math.max(5,4+sh*0.18);glowW=ribW+8;op=0.9;showPulse=true;pDash='10 24';period=34;speed=Math.max(30,26+sh*0.8)}
        else{ribW=2.5;glowW=0;op=0.38;dash='6 6'}
      }

      let wObj=wireMap.get(p.name);
      if(!wObj){
        const glow=sv('path',{class:'bf-glow',fill:'none','stroke-linecap':'round'});
        const rib=sv('path',{class:'bf-ribbon',fill:'none','stroke-linecap':'round'});
        const pulse=sv('path',{class:'bf-pulse',fill:'none','stroke-linecap':'round'});
        const g=sv('g',null,glow,rib,pulse);
        wiresSvg.append(g);
        wObj={
          g,glow,rib,pulse,
          curRibW:ribW,targetRibW:ribW,
          curGlowW:glowW,targetGlowW:glowW,
          curOp:op,targetOp:op,
          speed,period,offset:-(i*11),sync,showPulse
        };
        wireMap.set(p.name,wObj);
        wObj.glow.style.strokeWidth=glowW+'px';
        wObj.glow.style.opacity=glowW?'0.22':'0';
        wObj.rib.style.strokeWidth=ribW+'px';
        wObj.rib.style.opacity=String(op);
      }else{
        wObj.targetRibW=ribW;
        wObj.targetGlowW=glowW;
        wObj.targetOp=op;
        wObj.speed=speed;
        wObj.period=period;
        wObj.sync=sync;
        wObj.showPulse=showPulse;
      }

      [wObj.glow,wObj.rib,wObj.pulse].forEach(el=>el.setAttribute('d',d));
      wObj.glow.setAttribute('stroke',strokeCol);
      wObj.rib.setAttribute('stroke',strokeCol);
      wObj.rib.setAttribute('stroke-dasharray',dash);
      wObj.pulse.style.display=showPulse?'':'none';
      wObj.pulse.setAttribute('stroke','#ffffff');
      wObj.pulse.setAttribute('stroke-width',Math.max(2,Math.min(4.2,ribW*0.26)).toFixed(1)+'px');
      wObj.pulse.setAttribute('stroke-dasharray',pDash);
    });
  }

  function flowLoop(now){
    if(closed)return;
    flowRaf=requestAnimationFrame(flowLoop);
    if(document.hidden||!stage.isConnected){lastTs=now;return}
    const dt=Math.min(0.05,Math.max(0,(now-lastTs)/1000));
    lastTs=now;
    const boost=1+Math.min(1.4,mb((S.live[n]||{}).down||0)/10);
    const lerpK=1-Math.exp(-8*dt);
    syncPhase-=60*boost*dt;
    if(syncPhase<-34000)syncPhase%=3400;
    wireMap.forEach(wObj=>{
      wObj.curRibW+=(wObj.targetRibW-wObj.curRibW)*lerpK;
      wObj.curGlowW+=(wObj.targetGlowW-wObj.curGlowW)*lerpK;
      wObj.curOp+=(wObj.targetOp-wObj.curOp)*lerpK;
      wObj.rib.style.strokeWidth=wObj.curRibW.toFixed(2)+'px';
      wObj.rib.style.opacity=wObj.curOp.toFixed(3);
      wObj.glow.style.strokeWidth=wObj.curGlowW.toFixed(2)+'px';
      wObj.glow.style.opacity=wObj.curGlowW>0.5?'0.22':'0';
      if(wObj.showPulse){
        if(wObj.sync){
          wObj.pulse.setAttribute('stroke-dashoffset',(syncPhase%wObj.period).toFixed(2));
        }else{
          wObj.offset-=wObj.speed*boost*dt;
          if(wObj.offset<-wObj.period*100)wObj.offset%=wObj.period;
          wObj.pulse.setAttribute('stroke-dashoffset',wObj.offset.toFixed(2));
        }
      }
    });
  }

  function renderState(){
    const mode=activeMode(),md=modeMeta(mode),shares=curShares();
    const activeN=paths.filter(p=>p.alive&&!p.muted).length;
    const maxShare=Math.max(0,...paths.map(p=>shares.get(p.name)||0));
    modeDot.style.background=md.col;
    modeLbl.textContent=tr(md.nameKey);
    modePill.style.setProperty('--mcol',md.col);
    sparkLine.setAttribute('stroke',md.col);
    sparkGrad.firstChild.setAttribute('stop-color',md.col);
    sparkGrad.lastChild.setAttribute('stop-color',md.col);
    applyChip.hidden=!switching;
    stage.dataset.mode=mode;
    legsHdr.lastChild.textContent=tr('bondLegsCount',{n:paths.length});

    if(!paths.length){
      stage.hidden=true;emptyMsg.hidden=false;emptyMsg.textContent=tr('bondNotRunning');return;
    }
    stage.hidden=false;emptyMsg.hidden=true;

    const keepNames=new Set(paths.map(p=>p.name));
    for(const [nm,rec] of legMap)if(!keepNames.has(nm)){rec.el.remove();legMap.delete(nm)}

    paths.forEach((p,i)=>{
      const col=LEG_COLS[i%LEG_COLS.length];
      const sh=shares.get(p.name)||0;
      const isPrimary=p.alive&&!p.muted&&sh>0&&sh===maxShare;
      let rec=legMap.get(p.name);
      if(!rec){
        const dot=h('i.bf-ldot');
        const dirTag=h('span.bf-dir',null,/-rev$/.test(p.name)?tr('reverseLabel'):tr('directLabel'));
        const rttEl=h('span.bf-rtt.mono');
        const moreBtn=ib('more','More for '+p.name,e=>{
          const cur=paths.find(x=>x.name===p.name)||p;
          menu(e.currentTarget,[
            [cur.muted?'play':'stop',cur.muted?tr('bondUnmuteLeg',{name:cur.name}):tr('bondMuteLeg',{name:cur.name}),()=>act(P(n)+'/mute',{body:{path:cur.name,mute:!cur.muted},quiet:true}).then(r=>{if(r){toast(cur.muted?tr('bondUnmutedToast',{name:cur.name}):tr('bondMutedToast',{name:cur.name}));setTimeout(fetchPaths,1600)}})],
            /-rev$/.test(cur.name)&&paths.length>1&&['trash',tr('bondRemoveLeg',{name:cur.name}),()=>toolOp(t,'delrev','Remove '+cur.name+' from '+n+'?','The reverse leg is taken out on both servers. Both restart, so open connections drop for a few seconds.',{carrier:cur.name}),1]
          ].filter(Boolean));
        });
        const pctEl=h('b.bf-pct.mono',null,sh+'%');
        const spdEl=h('span.bf-leg-spd.mono',null,'–');
        const lossEl=h('span.bf-loss.mono',{hidden:true});
        const badgeEl=h('span.bf-badge');
        const barFill=h('i');
        const el=h('div.bf-leg',{'data-leg':p.name,css:{'--leg-col':col}},
          h('div.bf-leg-top',null,
            h('span.bf-leg-name',null,dot,h('b.ltr',null,p.name.replace(/-rev$/,'')),dirTag),
            h('span.bf-leg-rt',null,rttEl,moreBtn)),
          h('div.bf-leg-mid',null,pctEl,h('div.bf-leg-meta',null,spdEl,lossEl),badgeEl),
          h('div.bf-bar',null,barFill));
        rec={el,dot,rttEl,pctEl,spdEl,lossEl,badgeEl,barFill};
        legMap.set(p.name,rec);
        shownPct.set(p.name,sh);
      }
      if(legsList.children[i]!==rec.el)legsList.insertBefore(rec.el,legsList.children[i]||null);
      rec.el.style.setProperty('--leg-col',col);
      rec.el.classList.toggle('muted',!!p.muted);
      rec.el.classList.toggle('down',!p.alive);
      rec.el.classList.toggle('standby',p.alive&&!p.muted&&sh===0);
      rec.el.classList.toggle('primary',isPrimary&&(mode==='adaptive'||mode==='active-backup'));
      rec.rttEl.textContent=fmtRtt(p.rtt);
      const lossV=Number(p.loss)||0;
      rec.lossEl.hidden=lossV<=0;
      rec.lossEl.textContent=lossV.toFixed(1)+'% loss';

      let bTxt=tr('bondActive'),bCls='active';
      if(!p.alive){bTxt=tr('bondDown');bCls='down'}
      else if(p.muted){bTxt=tr('bondMuted');bCls='muted'}
      else if(mode==='replicate'){bTxt=tr('bondReplicated',{n:activeN});bCls='rep'}
      else if(mode==='active-backup'){bTxt=sh>0?tr('bondPrimary'):tr('bondStandby');bCls=sh>0?'pri':'stb'}
      else if(mode==='adaptive'){bTxt=isPrimary?tr('bondPrimary'):sh>0?tr('bondActive'):tr('bondStandby');bCls=isPrimary?'pri':sh>0?'active':'stb'}
      rec.badgeEl.textContent=bTxt;
      rec.badgeEl.className='bf-badge '+bCls;
      rec.barFill.style.width=sh+'%';
      targetPct.set(p.name,sh);
    });
    startTween();
    const l=S.live[n]||{};
    legMap.forEach((rec,nm)=>{
      const p=paths.find(x=>x.name===nm);if(!p||!p.alive||p.muted){rec.spdEl.textContent='–';return}
      const sh=targetPct.get(nm)??0,frac=mode==='replicate'?1:sh/100;
      rec.spdEl.textContent='↓ '+rate((l.down||0)*frac)+' MB/s';
    });
    requestAnimationFrame(layoutWires);
  }

  function closePop(){
    if(openPop){try{openPop.hidePopover()}catch(e){}openPop.remove();openPop=null}
    entryEl.setAttribute('aria-expanded','false');
  }

  async function switchMode(m){
    closePop();
    const prevLive=liveMode;
    if(m===activeMode())return;
    optimisticMode=m;switching=true;renderState();
    const r=await act(P(n)+'/bond-mode',{body:{mode:m},quiet:true});
    if(!r){
      optimisticMode=null;liveMode=prevLive;switching=false;renderState();return;
    }
    toast(tr('bondSwitched',{mode:tr(modeMeta(m).nameKey)}));
    syncTimers.forEach(clearTimeout);
    syncTimers=[2000,4000,7000,11000].map(ms=>setTimeout(()=>{if(!closed)fetchPaths(m)},ms));
  }

  function openModePop(){
    if(!canEdit)return;
    if(openPop){closePop();return}
    const cur=activeMode();
    const pop=h('div.bf-pop.menu',{popover:'auto',role:'menu'},
      h('div.bf-pop-hd',null,tr('bondModeTitle')),
      BOND_MODES.map(md=>h('button.bf-mopt'+(md.id===cur?'.sel':''),{type:'button',role:'menuitemradio','aria-checked':md.id===cur,onclick:()=>switchMode(md.id)},
        h('i.bf-mdot',{css:{background:md.col}}),
        h('span.bf-mopt-tx',null,h('b',null,tr(md.nameKey)),h('span',null,tr(md.descKey))),
        md.id===cur?ico('check'):h('span.bf-chk-sp'))),
      h('div.bf-pop-ft',null,tr('bondModeRestartNote')));
    pop.addEventListener('toggle',e=>{if(e.newState==='closed'){if(openPop===pop)openPop=null;entryEl.setAttribute('aria-expanded','false');setTimeout(()=>pop.remove(),0)}});
    document.body.append(pop);
    openPop=pop;
    pop.showPopover();
    const r=entryEl.getBoundingClientRect(),pw=pop.offsetWidth||280,ph=pop.offsetHeight||240;
    let left=r.right+12;
    if(left+pw>innerWidth-8)left=Math.max(8,Math.min(innerWidth-pw-8,r.left));
    let top=r.top;
    if(r.right+12+pw>innerWidth-8)top=r.bottom+8;
    if(top+ph>innerHeight-8)top=Math.max(8,innerHeight-ph-8);
    pop.style.left=left+'px';
    pop.style.top=top+'px';
    entryEl.setAttribute('aria-expanded','true');
  }

  async function fetchPaths(expectMode){
    const j=await get(P(n)+'/paths');
    if(closed)return;
    if(!j){if(!paths.length){stage.hidden=true;emptyMsg.hidden=false;emptyMsg.textContent=tr('bondReadErr')}return}
    paths=j.paths||[];
    liveMode=j.mode||'balanced';
    if(optimisticMode&&liveMode===optimisticMode){optimisticMode=null;switching=false;syncTimers.forEach(clearTimeout);syncTimers=[]}
    else if(expectMode&&liveMode===expectMode){optimisticMode=null;switching=false}
    renderState();
  }

  let ro=null;
  if(typeof ResizeObserver!=='undefined'){
    ro=new ResizeObserver(()=>layoutWires());
    ro.observe(stage);
  }
  fetchPaths();
  paintSpark();
  flowRaf=requestAnimationFrame(flowLoop);
  const iv=setInterval(()=>{if(!document.hidden&&!modal())fetchPaths()},5000);
  onLeave(()=>{
    closed=true;clearInterval(iv);cancelAnimationFrame(tweenRaf);cancelAnimationFrame(flowRaf);
    syncTimers.forEach(clearTimeout);if(ro)ro.disconnect();closePop();
  });

  const savedBtn=canEdit?btn(tr('savedResultsBtn'),'',()=>askTest(n),'list'):null;
  if(savedBtn){
    savedBtn.hidden=true;
    get(P(n)+'/carriers').then(j=>{if(!closed&&j&&Array.isArray(j.rows)&&j.rows.length>0)savedBtn.hidden=false});
  }
  const addLegBtn=canEdit&&t.paired&&!t.reverse&&!SHAPES.test(t.carrier||'')?btn(tr('addLeg'),'',()=>addRev(t),'plus'):null;
  const hdrActs=(savedBtn||addLegBtn)?h('div.wb',null,savedBtn,addLegBtn):null;

  return card('c12 bf-card',[tr('bondedCarriersTitle'),small(tr('bondLegsCount',{n:legs(t)}))],
    hdrActs,
    stage,emptyMsg,kernRow(n));
}

function linkCard(t){
  const n=t.name,box=h('div.lnkb');
  const draw=async()=>{const c=h('span.n');live(()=>{const l=S.live[n]||{};c.textContent=isUp(t)?(l.rtt?l.rtt.toFixed(0)+' ms, ':'')+(l.loss||0).toFixed(1)+' % loss':tr('noLinkSub')});const top=h('div.kv',null,h('span.lgn',null,h('i.d',{css:{color:isUp(t)?colOf(n):'var(--dim)'}}),h('b.ltr',null,t.carrier||'–'),h('span.dim',null,t.reverse?tr('reverseLabel'):tr('directLabel'))),c);
    const far=placeOf(t);box.replaceChildren(top,h('div.kv',null,h('span',null,tr('directionLabel')),h('span.ltr',null,(t.reverse===iran(t)?far:hereName())+' → '+(t.reverse===iran(t)?hereName():far))));if(t.peer)box.append(h('div.kv',null,h('span',null,iran(t)?tr('exitLabel'):'Address'),h('span.m',null,t.peer)));if(!iran(t))return;
    const j=await get(P(n)+'/carriers'),rows=((j&&j.rows)||[]).map(r=>r.split('|')).filter(r=>r[0]==='ok').map(r=>({l:r[1],d:+r[2],u:+r[3],r:+r[4]})).sort((a,b)=>b.d-a.d),peak=Math.max(1,...rows.map(r=>r.d)),use=(j&&j.use)||[];
    if(rows.length)box.append(h('div.blk2',null,h('div.flr',null,h('span.fl',null,tr('otherWays')),h('span.dim',null,tr('testedAgo',{ago:ago(j.at)}))),rows.filter(r=>!use.includes(r.l)).slice(0,4).map(r=>h('div.ow',null,h('b.ltr',{title:r.l},r.l),h('div.trk',null,h('i',{css:{width:r.d/peak*100+'%'}})),h('span.n',null,r.d.toFixed(1)+' MB/s'),btn(tr('useBtn'),'',()=>useCarrier(n,[r.l])))),btn(tr('allResults'),'mt',()=>lastResults(n,j))));
    else box.append(h('div.blk2.none',null,h('p.mut',null,tr('noCarrierTest',{far})),btn(tr('testCarriers'),'',()=>askTest(n,{forceNew:true}),'swap')))};
  draw();
  return card('lnkc',tr('carrierLabel'),iran(t)&&t.paired&&!t.reverse&&!SHAPES.test(t.carrier||'')?btn(tr('addLeg'),'',()=>addRev(t),'plus'):null,box,kernRow(n));
}
function kernRow(n){const v=h('span'),why=h('p.mut'),b=h('div.blk2',null,h('div.kv',null,h('span',null,tr('linuxForwarding')),v),why);live(()=>{const l=S.live[n]||{};b.hidden=!l.kf;v.textContent=l.kf||'';why.hidden=!l.kf_why;why.textContent=l.kf_why?l.kf_why[0].toUpperCase()+l.kf_why.slice(1)+'.':''});return b}
function logCard(n){const box=h('div.log',{tabindex:0,'aria-label':'Log of '+n});let warn=false,L=[];const draw=()=>{const at=box.scrollTop+box.clientHeight>=box.scrollHeight-12,l=warn?L.filter(x=>/warn|error|fail|refus|timeout|lost|down/i.test(x)):L;box.replaceChildren(...(l.length?l.map(x=>h('div'+(/warn|error|fail|refus|timeout|lost/i.test(x)?'.w':''),null,x)):[h('div.dim',null,warn?tr('logNoWarnings'):tr('logEmpty'))]));if(at||!box.scrollTop)box.scrollTop=box.scrollHeight};
  const load=()=>get(P(n)+'/logs?n=200').then(j=>{if(j&&!getSelection().toString()){L=j.lines||[];draw()}else if(!j)box.textContent=tr('logReadErr')});load();const iv=setInterval(()=>!document.hidden&&load(),5000);onLeave(()=>clearInterval(iv));return card('logc',[tr('logsTitle'),small('200')],h('div.lrt',null,seg([['all',tr('logsAll')],['w',tr('logsWarnings')]],'all',k=>{warn=k==='w';draw()},'Lines'),ib('copy',tr('copyLog'),()=>navigator.clipboard.writeText(L.join('\n')).then(()=>toast('Copied'),()=>toastErr('The browser blocked the clipboard.')))),box)}

/* ================= settings of one tunnel ================= */
export const edits={n:0};
const labelOf=(o,v)=>{const c=o.choices.find(x=>x.value===v);return c?c.label:v+(o.custom&&o.custom.unit?' '+o.custom.unit:'')};
function checkCustom(o,v){const c=o.custom;if(c.ip)return /^\[?[0-9a-fA-F:.]+\]?$/.test(v)?'':'Enter an IPv4 or IPv6 address.';if(c.domain)return /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$/i.test(v)?'':'Enter a hostname like www.microsoft.com.';const f=Number(v);return !v||!isFinite(f)||!c.float&&!Number.isInteger(f)||f<(c.min||0)||f>c.max?'Enter '+(c.float?'a number':'a whole number')+' from '+c.min+' to '+c.max+(c.unit?' '+c.unit:'')+'.':''}
const acIs=(now,v)=>{now=(now||'').toLowerCase();return v==='off'?/none|disabled/.test(now):now.includes(v)};
function settings(t){const n=t.name,wrap=h('div.scol.ts'),bar=h('div.apply',{hidden:true}),pend={};edits.n=0;onLeave(()=>{edits.n=0});
  const load=async()=>{const j=await get(P(n)+'/settings');if(!j||!j.options)return wrap.replaceChildren(h('section.card.sc',null,h('p.mut',null,'Could not read the settings.')));for(const k in pend)delete pend[k];edits.n=0;bar.hidden=true;const O=j.options,secs=[];
    const first=[row('Start at boot','Comes back by itself after this server reboots.',toggle('Start at boot',j.boot,async v=>{const r=await act(P(n)+'/boot',{body:{on:v}});if(!r)return false;loadOverview()}))];
    if(j.presets&&j.presets.length){const cur=(j.presets.find(p=>j.ac_where==='here'&&acIs(j.ac_now,p.value))||{}).value||'';first.push(h('div.set.sm.wide',null,h('div',null,h('b',null,'Anti-censorship'),h('p',null,j.ac_where==='kharej'?'This tunnel is reverse, so it is set on the exit server.':'Hides the start of each connection from filters.')),pickOne([...(cur?[]:[['',j.ac_where==='kharej'?'Pick a preset':'Custom']]),...j.presets.map(p=>[p.value,p.label])],cur,v=>{const p=j.presets.find(x=>x.value===v);if(!p)return;act(P(n)+'/ac-preset',{body:{preset:v},title:'Anti-censorship: '+p.label,confirm:(p.hint?p.hint[0].toUpperCase()+p.hint.slice(1)+'. ':'')+(j.ac_where==='kharej'?'The exit server applies it and goes back if the tunnel does not come up.':n+' restarts with it, so open connections drop for a few seconds.'),ok:'Apply'}).then(x=>x?setTimeout(()=>wrap.isConnected&&load(),x.job?6000:1500):load())},'Anti-censorship preset')));if(j.ac_where==='here')first.push(row('What passes the filter','Tries each disguise against this route.',btn('Test it','',()=>act(P(n)+'/ac-test'),'eye')))}
    const v6=j.ipv6;if(v6){const sw=toggle('IPv6 between the servers',v6.link,async on=>{const r=await act(P(n)+'/ipv6',{body:{on},title:on?'Move '+n+' to IPv6?':'Move '+n+' back to IPv4?',confirm:!on?'Open connections drop for a few seconds.':v6.test?'Its carrier, '+carLabel(t.carrier)+', works on IPv4 only, so the other carriers are tested over IPv6 first and the best one is used. That takes a few minutes, and '+n+' keeps running.':'Open connections drop for a few seconds. If IPv6 does not connect, '+n+' goes back to IPv4 by itself.',ok:on?'Use IPv6':'Use IPv4'});
        if(r&&r.job){const off=onJobs(()=>{const q=S.jobs.find(x=>x.id===r.job);if(q&&q.state!=='running'){off();if(wrap.isConnected&&!edits.n)load()}})}return false});sw.disabled=!!v6.why;
      first.push(row('IPv6 between the servers',v6.why||v6.note||(v6.link?'On. '+n+' goes back to IPv4 by itself if IPv6 stops working.':'Connects this server to the exit server over IPv6.'),sw));
      if(v6.users)first.push(row('IPv6 for your users','Always on. They can use this address too.'+(v6.warn?' '+v6.warn:''),h('span',{css:{'max-width':'21ch','overflow-wrap':'anywhere','text-align':'right'}},v6.users)))}
    secs.push(['General',first]);
    const draw=()=>{const k=Object.keys(pend);edits.n=k.length;bar.hidden=!k.length;if(!k.length)return;const both=k.some(x=>O.find(o=>o.key===x).both_ends),only=k.length===1&&'max-mbps' in pend;bar.replaceChildren(h('span',null,h('b',null,k.length+(k.length>1?' changes':' change')),h('span.mut',null,' '+k.map(x=>{const o=O.find(q=>q.key===x);return o.label+': '+labelOf(o,pend[x])}).join(', '))),h('div.wb',null,btn('Discard','',load),btn(only?'Apply':'Apply and restart','pri',()=>act(P(n)+'/settings',{method:'PUT',body:{set:{...pend}},title:'Apply '+k.length+(k.length>1?' changes?':' change?'),confirm:only?'The new speed limit is saved on both servers when they are paired, and applies within a few seconds.':(both?'The exit server changes first; if it refuses, nothing changes here. ':'')+n+' restarts once, so open connections drop for a few seconds.',ok:only?'Apply':'Apply and restart'}).then(r=>{if(r){toast(r.note||'Applied. '+n+' restarted.');loadOverview();load()}}))))};
    [...new Set(O.map(o=>o.group))].forEach(g=>secs.push([g,O.filter(o=>o.group===g).map(o=>{const box=h('div.optc'),b=h('div');const paint=()=>{const v=o.key in pend?pend[o.key]:o.value,known=o.choices.some(c=>c.value===v),set=x=>{if(x===o.value)delete pend[o.key];else pend[o.key]=x;paint();draw()};box.classList.toggle('chg',o.key in pend);
        const custom=async()=>{let err='',val=known?'':v;for(;;){const r=await ask(o.label,{text:o.help,fields:[{k:'v',label:'Value'+(o.custom.unit?' in '+o.custom.unit:''),ph:o.custom.ip?'10.0.0.5':o.custom.domain?'www.microsoft.com':o.custom.min+' to '+o.custom.max,value:val,mode:(o.custom.ip||o.custom.domain)?null:'decimal'}],ok:'Set',err});if(!r)return paint();err=checkCustom(o,r.v);if(!err)return set(r.v);val=r.v}};
        b.replaceChildren(pickOne([...o.choices.map(c=>[c.value,c.label]),...(known?[]:[[v,labelOf(o,v)]]),...(o.custom?[['\0','Other value…']]:[])],v,x=>x==='\0'?custom():set(x),o.label))};paint();box.append(b);return h('div.set.sm.wide',null,h('div',null,h('b',null,o.label,o.both_ends&&tip(h('em.tag',null,'both ends'),()=>'Changed on both servers')),h('p',null,o.help)),box)})]));
    wrap.replaceChildren(...secs.map(([g,rs],i)=>h('section.card.sc',{css:{'--k':i}},h('div.ch',null,h('h2',null,g)),rs)))};
  load();return h('div',null,wrap,bar);
}
