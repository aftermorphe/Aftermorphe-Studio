/* Aftermorphe's own visit counter: no cookies, no third parties. It sends the
   page, where the visit came from, and how long the page stayed open. */
(function(){
 try{
  if(navigator.doNotTrack==='1'||localStorage.getItem('am-staff'))return;
  var ls=localStorage,ss=sessionStorage,now=new Date();
  var day=now.getFullYear()+'-'+(now.getMonth()+1)+'-'+now.getDate();
  var q=new URLSearchParams(location.search);
  var isNew=!ls.getItem('am-v1');if(isNew)ls.setItem('am-v1',String(+now));
  var visitor=ls.getItem('am-vd')!==day;if(visitor)ls.setItem('am-vd',day);
  var n=+(ss.getItem('am-sn')||0)+1;ss.setItem('am-sn',String(n));
  var ref=document.referrer||'';
  try{if(ref&&new URL(ref).host===location.host)ref=''}catch(_){}
  var send=function(o){var b=JSON.stringify(o);
   if(navigator.sendBeacon&&navigator.sendBeacon('/api/public/hit',new Blob([b],{type:'application/json'})))return;
   fetch('/api/public/hit',{method:'POST',headers:{'Content-Type':'application/json'},body:b,keepalive:true}).catch(function(){})};
  send({k:'view',p:location.pathname,r:n===1?ref:'',us:q.get('utm_source')||'',um:q.get('utm_medium')||'',uc:q.get('utm_campaign')||'',v:visitor,n:isNew,s:n===1,s2:n===2});
  var shown=Date.now(),open=0,sent=false;
  document.addEventListener('visibilitychange',function(){
   if(document.visibilityState==='hidden'){open+=Date.now()-shown;flush()}else shown=Date.now()});
  addEventListener('pagehide',function(){if(document.visibilityState!=='hidden')open+=Date.now()-shown;flush()});
  function flush(){if(sent)return;var s=Math.round(open/1000);if(s>0){sent=true;send({k:'time',sec:s})}}
 }catch(_){}
})();
