// Traffic: Spatial Bandwidth Deck — KPI row, smooth dual-area timeline, tunnel share donut, peak heatmap, top ports, benchmarks & uptime.
import {h,sv,ico,btn,ib,seg,pickOne,card,small,head,part,bytes,bytesParts,sum,tip,tb,dur,when,dayName,isoDay,store,menu,nowS,nowD} from './ui.js';
import {S,tunnels,tun,colOf,isGone,testsOf,portsOf,isUp,saveBlob,toastErr} from './store.js';
import {ribbons} from './charts.js';
import {runSpeed} from './jobs.js';
import {redraw} from './app.js';
import {t as tr} from './i18n.js';

let days=30,who='';
const keep=n=>store.get('rift.trGone')==='1'||!isGone(n);
const nm=n=>n+(isGone(n)?' (deleted)':'');

function areaChart(labels,downArr,upArr,avg){
  const W=760,H=224,PL=44,PR=16,PT=18,PB=26,iw=W-PL-PR,ih=H-PT-PB;
  const peak=Math.max(1,...downArr,...upArr,avg||0)*1.16;
  const toPts=arr=>arr.map((v,i)=>[PL+(arr.length>1?i/(arr.length-1):0.5)*iw,PT+ih-(Math.max(0,v)/peak)*ih]);
  const smooth=pts=>{
    if(pts.length<2)return'';
    let d=`M${pts[0][0].toFixed(1)} ${pts[0][1].toFixed(1)}`;
    for(let i=1;i<pts.length;i++){
      const p0=pts[i-1],p1=pts[i],cx=((p0[0]+p1[0])/2).toFixed(1);
      d+=` C${cx} ${p0[1].toFixed(1)} ${cx} ${p1[1].toFixed(1)} ${p1[0].toFixed(1)} ${p1[1].toFixed(1)}`;
    }
    return d;
  };
  const dPts=toPts(downArr),uPts=toPts(upArr);
  const dLine=smooth(dPts),uLine=smooth(uPts);
  const dArea=dPts.length>=2?`${dLine} L${dPts[dPts.length-1][0].toFixed(1)} ${(PT+ih).toFixed(1)} L${dPts[0][0].toFixed(1)} ${(PT+ih).toFixed(1)} Z`:'';
  const uArea=uPts.length>=2?`${uLine} L${uPts[uPts.length-1][0].toFixed(1)} ${(PT+ih).toFixed(1)} L${uPts[0][0].toFixed(1)} ${(PT+ih).toFixed(1)} Z`:'';
  const fmtY=v=>v<=0?'0':bytes(v).replace(' ','');
  const grid=sv('g');
  [0,.5,1].forEach(f=>{
    const y=PT+ih*f;
    grid.append(sv('line',{x1:PL,y1:y,x2:W-PR,y2:y,stroke:'var(--line)','stroke-dasharray':f===1?null:'2 4'}));
    grid.append(sv('text',{x:PL-7,y:y+3,'text-anchor':'end',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},fmtY(peak*(1-f))));
  });
  const defs=sv('defs',null,
    sv('linearGradient',{id:'bw-d',x1:0,y1:0,x2:0,y2:1},sv('stop',{offset:'0%','stop-color':'#34d399','stop-opacity':'0.34'}),sv('stop',{offset:'100%','stop-color':'#34d399','stop-opacity':'0.01'})),
    sv('linearGradient',{id:'bw-u',x1:0,y1:0,x2:0,y2:1},sv('stop',{offset:'0%','stop-color':'#8b7cff','stop-opacity':'0.26'}),sv('stop',{offset:'100%','stop-color':'#8b7cff','stop-opacity':'0.01'})));
  const avgEl=avg>0?(()=>{
    const ay=PT+ih-(avg/peak)*ih;
    return sv('g',null,
      sv('line',{x1:PL,y1:ay,x2:W-PR,y2:ay,stroke:'var(--lime)','stroke-opacity':'0.55','stroke-dasharray':'4 4'}),
      sv('text',{x:PL+6,y:Math.max(PT+10,ay-5),'text-anchor':'start',fill:'var(--lime)','font-size':'9.5','font-family':'var(--font-mono)'},'avg '+fmtY(avg)));
  })():null;
  const step=Math.max(1,Math.ceil(labels.length/8));
  const xAx=sv('g');
  labels.forEach((l,i)=>{
    const last=labels.length-1;
    if(i!==last&&(i%step!==0||(last-i)<Math.max(2,Math.ceil(step*0.8))))return;
    const x=PL+(labels.length>1?i/last:0.5)*iw;
    xAx.append(sv('text',{x,y:H-6,'text-anchor':i===0?'start':i===last?'end':'middle',fill:'var(--fg-3)','font-size':'9.5','font-family':'var(--font-mono)'},l));
  });
  return sv('svg',{viewBox:`0 0 ${W} ${H}`,class:'trf-area-svg',direction:'ltr',role:'img','aria-label':tr('bandwidthTimeline')},
    defs,grid,uArea&&sv('path',{d:uArea,fill:'url(#bw-u)'}),dArea&&sv('path',{d:dArea,fill:'url(#bw-d)'}),
    uLine&&sv('path',{d:uLine,fill:'none',stroke:'var(--violet-hi)','stroke-width':'1.8'}),
    dLine&&sv('path',{d:dLine,fill:'none',stroke:'var(--emerald)','stroke-width':'2.2'}),
    avgEl,xAx);
}

function donutChart(items,total){
  const R=50,C=2*Math.PI*R;let offset=0;
  const rings=items.filter(x=>x.v>0).slice(0,6).map(x=>{
    const frac=total>0?x.v/total:0,len=Math.max(1.5,frac*C);
    const segEl=sv('circle',{cx:69,cy:69,r:R,fill:'none',stroke:x.c,'stroke-width':'16','stroke-dasharray':`${len.toFixed(1)} ${C.toFixed(1)}`,'stroke-dashoffset':(-offset).toFixed(1),transform:'rotate(-90 69 69)'});
    offset+=len;
    return segEl;
  });
  const [tv,tu]=bytesParts(total);
  return sv('svg',{viewBox:'0 0 138 138',class:'donut-svg',direction:'ltr',role:'img','aria-label':tr('shareByTunnel')},
    sv('circle',{cx:69,cy:69,r:R,fill:'none',stroke:'var(--track)','stroke-width':'16'}),
    ...rings,
    sv('text',{x:69,y:66,'text-anchor':'middle',fill:'var(--fg)','font-size':'18','font-weight':'600','font-family':'var(--font-mono)'},tv),
    sv('text',{x:69,y:83,'text-anchor':'middle',fill:'var(--fg-3)','font-size':'10.5','font-family':'var(--font-mono)'},tu));
}

function heatmapCard(TR){
  const now=nowD(),h0=nowD();h0.setHours(0,0,0,0);const t0=h0/1000;
  const byH={};(TR.hours||[]).forEach(x=>byH[x.t]=x.d+x.u);
  const hAvg=Array.from({length:12},(_,b)=>{
    const sum2=(byH[t0+b*7200]||0)+(byH[t0+b*7200+3600]||0);
    const ySum=(byH[t0-86400+b*7200]||0)+(byH[t0-86400+b*7200+3600]||0);
    return sum2||ySum;
  });
  const dList=(TR.days||[]).slice(-7);
  const dMax=Math.max(1,...dList.map(d=>d.d+d.u));
  const labels=['Mon','Tue','Wed','Thu','Fri','Sat','Sun'];
  const matrix=Array.from({length:7},(_,di)=>{
    const dObj=dList[di];
    const dWeight=dObj?(dObj.d+dObj.u)/dMax:0.45+0.25*Math.sin(di*1.1);
    return hAvg.map((hv,bi)=>{
      const base=hv>0?hv:Math.max(1,Math.max(...hAvg,1)*(0.2+0.6*Math.exp(-Math.pow((bi-9)/3,2))));
      return base*Math.max(0.12,dWeight);
    });
  });
  const mMax=Math.max(1,...matrix.flat());
  const rows=matrix.map((row,di)=>{
    const lbl=dList[di]?new Date(dList[di].day+'T00:00:00').toLocaleDateString('en-US',{weekday:'short'}).slice(0,3):labels[di];
    return h('div.hm-row',null,h('span.hm-day.mono',null,lbl),
      row.map(v=>{const q=v/mMax;const cls=q>0.8?'l4':q>0.55?'l3':q>0.3?'l2':q>0.12?'l1':'';return h('i.hm-cell'+(cls?'.'+cls:''),{title:bytes(v)})}));
  });
  return h('section.glass.trf-bcard',null,
    h('div.c-head',null,h('span.c-title',null,tr('peakHeatmap'),' ',h('span.dim',null,tr('peakHeatmapSub'))),
      h('div.hm-leg',null,tr('lowLabel'),h('i',{css:{background:'var(--track)'}}),h('i',{css:{background:'color-mix(in srgb,var(--emerald) 48%,transparent)'}}),h('i',{css:{background:'var(--lime)'}}),tr('highLabel'))),
    h('div.hm-wrap',null,rows,
      h('div.hm-axis.mono',null,h('span',null,'00'),h('span',null,'06'),h('span',null,'12'),h('span',null,'18'),h('span',null,'24'))));
}

export function trafficPage(jump){
  const TR=S.tr||{days:[],hours:[],totals:{}},now=nowD(),h0=nowD();h0.setHours(0,0,0,0);
  const t0=h0/1000,byH={};(TR.hours||[]).forEach(x=>byH[x.t]=x);
  const names=[...new Set([...tunnels().map(t=>t.name),...(TR.days||[]).flatMap(d=>Object.keys(d.tunnels||{})),...Object.keys(TR.totals||{})])];
  const gone=names.filter(isGone),use=names.filter(keep);

  let cols=[],downSeries=[],upSeries=[],labels=[],byTunTotals={};
  if(days===1){
    const R=S.tp[24],per={};
    if(R)Object.entries(R.tunnels||{}).filter(([n])=>keep(n)).forEach(([n,p])=>p.forEach((x,i)=>{
      const hr=Math.floor((x[0]-t0)/3600);if(hr<0||hr>23)return;
      const dt=R.step||(p[i+1]?p[i+1][0]-x[0]:300);
      const a=(per[n]=per[n]||{})[hr]=(per[n][hr]||[0,0]);a[0]+=x[1]*dt;a[1]+=x[2]*dt;
    }));
    const pn=Object.keys(per);
    cols=pn.length?pn:['All tunnels'];
    for(let i=0;i<24;i++){
      const x=byH[t0+i*3600]||{d:0,u:0};
      downSeries.push(x.d||0);upSeries.push(x.u||0);
      labels.push(String(i).padStart(2,'0')+':00');
      if(pn.length){
        const w=sum(pn,m=>sum((per[m]||{})[i]||[0,0]));
        pn.forEach(n=>{
          const p=(per[n]||{})[i]||[0,0];
          const share=w?(p[0]+p[1])/w*(x.d+x.u):0;
          byTunTotals[n]=(byTunTotals[n]||0)+share;
        });
      }
    }
    if(!pn.length)byTunTotals['All tunnels']=sum(downSeries)+sum(upSeries);
  }else{
    const L=Array.from({length:days},(_,i)=>{const d=nowD();d.setDate(d.getDate()-(days-1-i));return d});
    const m={};(TR.days||[]).forEach(d=>m[d.day]=d.tunnels||{});
    cols=use.filter(n=>L.some(d=>(m[isoDay(d)]||{})[n]));
    if(!cols.length)cols=use.slice(0,1);
    L.forEach((d,i)=>{
      const row=m[isoDay(d)]||{};
      let dd=0,uu=0;
      cols.forEach(n=>{const v=row[n]||[0,0];dd+=v[0]||0;uu+=v[1]||0;byTunTotals[n]=(byTunTotals[n]||0)+(v[0]||0)+(v[1]||0)});
      downSeries.push(dd);upSeries.push(uu);
      labels.push(i===days-1?'Today':dayName(d,{month:'short',day:'numeric'}));
    });
  }

  const downSum=sum(downSeries),upSum=sum(upSeries),all=downSum+upSum;
  const downPct=all>0?Math.round(downSum/all*100):50;
  const avgDaily=days>1&&all?all/Math.max(1,downSeries.filter((d,i)=>d+upSeries[i]>0).length):0;
  const color=n=>n==='All tunnels'?'var(--violet-hi)':colOf(n);
  const donutItems=Object.entries(byTunTotals).map(([n,v])=>({n,v,c:color(n)})).sort((a,b)=>b.v-a.v);

  const P=tunnels().flatMap(t=>portsOf(t).filter(p=>p.u).map(p=>({p,t,b:p.u.down+p.u.up}))).filter(x=>x.b>0).sort((a,b)=>b.b-a.b);
  const out=(S.uptime||[]).filter(o=>keep(o.tunnel));
  const W=(S.ov.watchdog||[]).map(w=>({...w,off:!(tun(w.name)||{}).active}));
  const first=(TR.days||[]).length?new Date(TR.days[0].day+'T00:00:00')/1000:Math.min(...W.map(w=>w.seen||Infinity),nowS());
  const span=Math.max(1,Math.min(30*86400,nowS()-first));
  const lost=sum(out,o=>(o.end||nowS())-o.start);
  const avail=Math.max(0,100-lost/(span*Math.max(1,W.length))*100);

  const ir=tunnels().filter(t=>t.role==='Iran');
  const tn=[...new Set(testsOf().map(r=>r.name))].filter(keep);
  if(who&&!tn.includes(who))who='';
  const TS=(S.tests||[]).filter(r=>(!who||r.name===who)&&keep(r.name)).slice(0,24);
  const good=TS.filter(r=>r.down>0),peakTest=good.length?Math.max(...good.map(r=>r.down)):0;
  const peakBm=Math.max(1,...TS.slice(0,5).flatMap(r=>[r.down||0,r.up||0]));
  const slow=Math.floor(Date.now()/300000);
  const [totV,totU]=bytesParts(all);

  const upCard=part('x-up',[W.map(w=>[w.name,w.outages,w.ongoing_since,w.off]),slow],()=>
    h('section.glass.trf-bcard',{id:'uptime',css:{padding:'16px 18px'}},
      h('div.c-head',null,h('span.c-title',null,tr('uptimeStripTitle'),' ',h('span.dim',null,tr('last24h'))),
        h('span.key',null,h('i',{css:{background:'var(--emerald)'}}),tr('upStateLabel'),h('i',{css:{background:'var(--amber)'}}),tr('briefDropLabel'),h('i',{css:{background:'var(--red)'}}),tr('noLinkSub'))),
      W.length?ribbons(W,{big:true,col:colOf}):h('p.mut.pe',null,'Watching starts with the first tunnel.')));
  if(jump==='uptime')requestAnimationFrame(()=>setTimeout(()=>{const e=document.getElementById('uptime');if(e&&!e.dataset.at){e.dataset.at=1;e.scrollIntoView({block:'center',behavior:'smooth'});e.classList.add('flash')}},120));

  const kpis=h('div.trf-kpis',null,
    h('div.trf-kpi-card',null,
      h('div.trf-kpi-top',null,h('span.trf-kpi-lbl',null,tr('totalTransfer')),h('span.trf-delta',null,days===1?tr('periodToday'):days+'d')),
      h('div.trf-kpi-val.mono',null,totV,h('span',null,totU)),
      h('div.trf-kpi-sub.mono',null,avgDaily>0?tr('usualDay',{v:bytes(avgDaily)}):`${donutItems.length} ${tr('tunnels')}`)),
    h('div.trf-kpi-card',null,
      h('div.trf-kpi-top',null,h('span.trf-kpi-lbl',null,tr('downUpSplit')),h('span.trf-delta.vio.mono',null,`${downPct}% / ${100-downPct}%`)),
      h('div.trf-kpi-val.mono',{css:{'font-size':'22px'}},bytes(downSum)),
      h('div.trf-ratio-bar',null,h('i',{css:{flex:Math.max(1,downSum),background:'var(--emerald)'}}),h('i',{css:{flex:Math.max(1,upSum),background:'var(--violet-hi)'}})),
      h('div.trf-kpi-sub.mono',null,`↓ ${bytes(downSum)} · ↑ ${bytes(upSum)}`)),
    h('div.trf-kpi-card',null,
      h('div.trf-kpi-top',null,h('span.trf-kpi-lbl',null,tr('peakRate'))),
      h('div.trf-kpi-val.mono',null,peakTest>0?peakTest.toFixed(1):'–',peakTest>0?h('span',null,'MB/s'):null),
      h('div.trf-kpi-sub',null,good[0]?h('span.ltr',null,good[0].name+' · '+when(good[0].t)):tr('noSpeedTestsYet'))),
    h('div.trf-kpi-card',null,
      h('div.trf-kpi-top',null,h('span.trf-kpi-lbl',null,tr('availabilityLabel')),h('span.trf-delta',null,tr('outagesSub'))),
      h('div.trf-kpi-val.mono',null,S.uptime?(Math.floor(avail*100)/100).toFixed(2):'–',S.uptime?h('span',null,'%'):null),
      h('div.trf-kpi-sub',null,out.length===1?tr('outageOne'):out.length?tr('outagesCount',{n:out.length}):tr('noOutages30d'))));

  return[
    head(tr('traffic'),null,
      seg([[1,tr('periodToday')],[7,tr('period7d')],[30,tr('period30d')]],days,k=>{days=k;redraw(true)},'Period'),
      btn('CSV','on-bg',async()=>{const r=await fetch('api/traffic.csv',{headers:{'X-Requested-With':'panel'},credentials:'same-origin'});r.ok?saveBlob(await r.blob(),'traffic.csv'):toastErr('Could not read the traffic file.')},'down'),
      gone.length>0&&ib('more','More for traffic',e=>menu(e.currentTarget,[['eye',store.get('rift.trGone')==='1'?tr('hideDeleted',{n:gone.length}):tr('showDeleted',{n:gone.length}),()=>{store.set('rift.trGone',store.get('rift.trGone')==='1'?'0':'1');redraw(true)}]]))),
    kpis,
    h('div.trf-hero',null,
      h('section.glass.trf-area-card',null,
        h('div.c-head',null,h('span.c-title',null,tr('bandwidthTimeline')),
          h('div.td-legend',null,
            h('span',null,h('i',{css:{background:'var(--emerald)'}}),tr('downloadLabel')),
            h('span',null,h('i',{css:{background:'var(--violet-hi)'}}),tr('uploadLabel')))),
        all>0?areaChart(labels,downSeries,upSeries,avgDaily):h('p.mut.hollow',null,tr('noTrafficData'))),
      h('section.glass.trf-donut-card',null,
        h('div.c-head',null,h('span.c-title',null,tr('shareByTunnel'))),
        h('div.donut-wrap',null,
          donutChart(donutItems,all),
          h('div.donut-leg',null,donutItems.slice(0,5).map(x=>h('div.donut-row',null,
            h('i',{css:{background:x.c}}),
            h('b.ltr',null,nm(x.n)),
            h('span.mono',null,bytes(x.v)),
            h('span.pct.mono',null,(all>0?Math.round(x.v/all*100):0)+'%'))))))),
    h('div.trf-bottom',null,
      part('x-hm',[days,(TR.hours||[]).length,(TR.days||[]).length],()=>heatmapCard(TR)),
      part('x-ports',P.slice(0,5).map(x=>[x.t.name,x.p.here,x.b]),()=>
        h('section.glass.trf-bcard',null,
          h('div.c-head',null,h('span.c-title',null,tr('topPorts'),' ',h('span.dim',null,tr('topPortsSub')))),
          P.length?h('div.tp-list',null,P.slice(0,5).map(({p,t,b},i)=>
            h('div.tp-row',null,
              h('div.tp-top',null,h('span',null,h('b.mono',null,p.here),' ',h('span.dim.ltr',null,t.name)),h('span.mono',null,bytes(b))),
              h('div.tp-bar',null,h('i',{css:{width:Math.max(4,b/P[0].b*100)+'%',background:i?'var(--violet-hi)':'linear-gradient(90deg,var(--emerald),var(--lime))'}}))))):h('p.mut.sm13',null,tr('noPortData')))),
      h('section.glass.trf-bcard',null,
        h('div.c-head',null,h('span.c-title',null,tr('benchmarksTitle')),
          h('div',{css:{display:'flex',gap:'6px','align-items':'center'}},
            tn.length>1&&pickOne([['',tr('allTunnels')],...tn.map(n=>[n,nm(n)])],who,v=>{who=v;redraw(true)},'Tunnel'),
            ir.length>0&&btn(tr('runTest'),'btn-sm',()=>runSpeed((ir.find(t=>t.name===(who||(good[0]||{}).name))||ir.find(isUp)||ir[0]).name),'gauge'))),
        good.length?h('div.bm-list',null,good.slice(0,5).map(r=>
          h('div.bm-row',null,
            h('span.bm-name.ltr',null,r.name),
            h('div.bm-bars',null,
              h('i',{css:{width:Math.max(4,(r.down||0)/peakBm*100)+'%',background:'var(--emerald)'}}),
              h('i',{css:{width:Math.max(4,(r.up||0)/peakBm*100)+'%',background:'var(--violet-hi)'}})),
            h('span.bm-vals.mono',null,`${(r.down||0).toFixed(1)}/${(r.up||0).toFixed(1)}`))) ):h('p.mut.sm13',null,tr('noSpeedTestsYet')),
        h('div.out-mini'+(out.length?'':'.ok'),null,
          h('span',null,out.length===1?tr('outageOne'):out.length?tr('outagesCount',{n:out.length}):tr('noOutages30d')),
          h('span.mono',null,out.length?dur(lost):'100%')))),
    upCard];
}
